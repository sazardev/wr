package main

// Regression tests for pure paths that the main suites reach only lightly:
// the long-query regexp search, the non-braille scrollbar/progress variants,
// the chroma token colors, HTTP status explanations, the full-customization
// config round-trip, and every panel fitting a small terminal. Each of these
// was found under-covered by `go tool cover -func` (0% functions).

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/charmbracelet/x/ansi"
)

// ---- invalid UTF-8 must not leak out of extraction (found by fuzzing) ----

func TestSanitizeReplacesInvalidUTF8(t *testing.T) {
	for _, s := range []string{"\xd0", "a\xffb", "\xc3\x28", "ok\x80\x80end"} {
		out := sanitize(s)
		if !utf8.ValidString(out) {
			t.Errorf("sanitize(%q) = %q, still not valid UTF-8", s, out)
		}
		if again := sanitize(out); again != out {
			t.Errorf("sanitize(%q) is not idempotent: %q -> %q", s, out, again)
		}
	}
	if got := sanitize("a\xffb"); got != "a�b" {
		t.Errorf("an invalid byte must become U+FFFD, got %q", got)
	}
	// a genuine U+FFFD (3 bytes) is valid text and stays as it is
	if got := sanitize("a�b"); got != "a�b" {
		t.Errorf("a real U+FFFD must be kept, got %q", got)
	}
}

func TestToMarkdownInvalidUTF8Input(t *testing.T) {
	md, err := toMarkdown([]byte("\xd0"), "https://t.test/x")
	if err == nil && !utf8.ValidString(md) {
		t.Fatalf("extraction leaked invalid UTF-8: %q", md)
	}
}

// The parsed-history cache must see every rewrite (append, atomic replace,
// clear) — it is keyed by the file identity, so a stale entry is a bug a
// user would read as "my history is not saving".
func TestHistoryCacheSeesEveryWrite(t *testing.T) {
	isolateAll(t)
	at := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	if err := writeHistory([]Visit{{URL: "https://a.test/1", Title: "one", At: at}}); err != nil {
		t.Fatal(err)
	}
	if got := readHistory(); len(got) != 1 || got[0].Title != "one" {
		t.Fatalf("first read: %+v", got)
	}
	if got := readHistory(); len(got) != 1 { // cached read, identical answer
		t.Fatalf("cached read: %+v", got)
	}
	// an append through historyAdd is visible at once
	if err := historyAdd("https://a.test/2", "two", 1000); err != nil {
		t.Fatal(err)
	}
	if got := historyList(); len(got) != 2 || got[0].URL != "https://a.test/2" {
		t.Fatalf("after append: %+v", got)
	}
	// a same-size atomic rewrite (new inode + mtime) invalidates too
	if err := writeHistory([]Visit{{URL: "https://a.test/1", Title: "ONE", At: at}}); err != nil {
		t.Fatal(err)
	}
	if got := readHistory(); len(got) != 1 || got[0].Title != "ONE" {
		t.Fatalf("after same-size rewrite: %+v", got)
	}
	// mutating a returned slice must not corrupt the cache
	got := readHistory()
	got[0].Title = "hacked"
	if again := readHistory(); again[0].Title != "ONE" {
		t.Fatalf("caller mutation leaked into the cache: %+v", again)
	}
	if err := historyClear(); err != nil {
		t.Fatal(err)
	}
	if got := readHistory(); len(got) != 0 {
		t.Fatalf("after clear: %+v", got)
	}
}

// ---- in-page search: the >64-rune regexp path ----

func TestFindMatchesLongQueryUsesRegexpPath(t *testing.T) {
	long := strings.Repeat("ab", 40) // 80 runes: past the literal window
	plain := []string{long + " tail " + long, strings.ToUpper(long)}
	if got := findMatches(plain, long); len(got) != 3 { // lowercase query folds
		t.Fatalf("long lowercase query: %d matches, want 3: %v", len(got), got)
	}
	if got := findMatches(plain, strings.ToUpper(long)); len(got) != 1 || got[0].line != 1 {
		t.Fatalf("long uppercase query is case-sensitive: %v", got)
	}
	if got := findMatches(plain, long+"x"); got != nil {
		t.Fatalf("long query with no occurrence: %v", got)
	}
}

func TestCompileQueryRules(t *testing.T) {
	if compileQuery("") != nil {
		t.Error("empty query must compile to nil")
	}
	if !compileQuery("hello").MatchString("say HELLO") { // smart-case folds
		t.Error("lowercase query must match case-insensitively")
	}
	if compileQuery("Hello").MatchString("say hello") { // uppercase: exact
		t.Error("uppercase query must be case-sensitive")
	}
	if !compileQuery("a.b+c").MatchString("a.b+c") || compileQuery("a.b+c").MatchString("axb+c") {
		t.Error("the query is a literal, never a pattern")
	}
}

// Typing must give exactly the full-scan answers (the incremental path
// rescans only the lines the prefix matched), including deleting back,
// switching smart-case with an uppercase append, and overlapping matches.
func TestIncrementalSearchMatchesFullScan(t *testing.T) {
	m := newTestModel(t, 100, 40)
	queries := []string{
		"s", "se", "sec", "sect", "section", "section ", "section 4", "section 4x",
		"section 4", "section 42", "Section 4", "MARKER", "marker", "marker1", "marker12", "marker1", "",
		"s", "se",
	}
	for _, q := range queries {
		m.query = q
		m.refreshMatches()
		want := findMatches(m.doc.Plain, q)
		if q == "" {
			want = nil
		}
		if !reflect.DeepEqual(m.matches, want) {
			t.Fatalf("query %q: incremental %v != full scan %v", q, m.matches, want)
		}
	}

	// overlapping occurrences only visible to the longer query
	cfg := defaultConfig()
	cfg.Animations = false
	m.doc = renderDoc("aaaa bbbb aaaa\nxyz aaaa\n", 100, cfg)
	m.scanQuery, m.scanDoc, m.scanLines = "", nil, nil
	for _, q := range []string{"aa", "aaa", "aaaa", "aaa", "aa", "aab"} {
		m.query = q
		m.refreshMatches()
		if want := findMatches(m.doc.Plain, q); !reflect.DeepEqual(m.matches, want) {
			t.Fatalf("custom doc query %q: %v != %v", q, m.matches, want)
		}
	}
}

// ---- non-braille chrome (braille = false) ----

func thumbRange(t *testing.T, cells []string) (first, count int) {
	t.Helper()
	first, count = -1, 0
	for i, c := range cells {
		if strings.Contains(ansi.Strip(c), "┃") {
			if first < 0 {
				first = i
			}
			count++
		}
	}
	return first, count
}

func TestPlainScrollbarInvariants(t *testing.T) {
	if plainScrollbar(0, 100, 10, 0) != nil || plainScrollbar(10, 10, 10, 0) != nil || plainScrollbar(10, 5, 10, 0) != nil {
		t.Fatal("an empty or fully-visible page needs no scrollbar")
	}
	// thumb = h*view/total (min 1), sliding from the top row to the last row
	for _, c := range []struct{ h, total, view int }{{10, 100, 10}, {20, 1000, 50}, {5, 6, 5}, {1, 100, 1}} {
		wantThumb := max(1, c.h*c.view/c.total)
		for _, top := range []float64{0, float64(c.total-c.view) / 2, float64(c.total - c.view)} {
			cells := plainScrollbar(c.h, c.total, c.view, top)
			if len(cells) != c.h {
				t.Fatalf("%+v top=%v: %d cells, want %d", c, top, len(cells), c.h)
			}
			first, n := thumbRange(t, cells)
			if n != wantThumb {
				t.Errorf("%+v top=%v: thumb is %d cells, want %d", c, top, n, wantThumb)
			}
			if first < 0 || first+wantThumb > c.h {
				t.Errorf("%+v top=%v: thumb out of range at %d", c, top, first)
			}
		}
		if first, _ := thumbRange(t, plainScrollbar(c.h, c.total, c.view, 0)); first != 0 {
			t.Errorf("%+v: at the top the thumb must start at row 0, starts at %d", c, first)
		}
		last := plainScrollbar(c.h, c.total, c.view, float64(c.total-c.view))
		if first, n := thumbRange(t, last); first+n != c.h {
			t.Errorf("%+v: at the bottom the thumb must end at the last row, ends at %d", c, first+n)
		}
	}
}

func TestPlainBarClampsPercent(t *testing.T) {
	for _, c := range []struct {
		cells int
		pct   float64
		want  int // filled cells
	}{{10, -5, 0}, {10, 0, 0}, {10, 50, 5}, {10, 100, 10}, {10, 250, 10}, {0, 50, 0}, {3, 33, 0}} {
		bar := plainBar(c.cells, c.pct)
		if strings.Count(bar, "█") != c.want {
			t.Errorf("plainBar(%d, %v): %d filled, want %d (%q)", c.cells, c.pct, strings.Count(bar, "█"), c.want, ansi.Strip(bar))
		}
		if got := ansi.StringWidth(bar); got != c.cells {
			t.Errorf("plainBar(%d, %v) is %d cells wide, want %d", c.cells, c.pct, got, c.cells)
		}
	}
}

// ---- syntax colors: every chroma category the renderer maps ----

func TestSgrForTokenTypes(t *testing.T) {
	for _, c := range []struct {
		tok  chroma.TokenType
		want string
	}{
		{chroma.Comment, "90"},
		{chroma.KeywordType, "96"},
		{chroma.KeywordConstant, "95"},
		{chroma.LiteralNumber, "95"},
		{chroma.LiteralNumberFloat, "95"},
		{chroma.Keyword, "94"},
		{chroma.KeywordNamespace, "94"},
		{chroma.OperatorWord, "94"},
		{chroma.LiteralStringEscape, "93"},
		{chroma.LiteralStringInterpol, "93"},
		{chroma.LiteralString, "33"},
		{chroma.LiteralStringDouble, "33"},
		{chroma.NameFunction, "32"},
		{chroma.NameFunctionMagic, "32"},
		{chroma.NameAttribute, "32"},
		{chroma.NameClass, "96"},
		{chroma.NameBuiltin, "96"},
		{chroma.NameNamespace, "96"},
		{chroma.NameConstant, "95"},
		{chroma.NameDecorator, "94"},
		{chroma.NameTag, "94"},
		{chroma.GenericInserted, "32"},
		{chroma.GenericDeleted, "91"},
		{chroma.Error, "91"},
		{chroma.GenericHeading, "1"},
		{chroma.GenericStrong, "1"},
		{chroma.GenericPrompt, "90"},
		{chroma.GenericOutput, "90"},
		{chroma.Text, ""},
		{chroma.Name, ""},
		{chroma.Operator, ""},
		{chroma.Punctuation, ""},
	} {
		if got := sgrFor(c.tok); got != c.want {
			t.Errorf("sgrFor(%v) = %q, want %q", c.tok, got, c.want)
		}
	}
}

// ---- HTTP failures explained in plain words ----

func TestStatusHintByCode(t *testing.T) {
	for _, c := range []struct {
		code int
		want string // substring that must appear; "" means no hint
	}{
		{401, "login"}, {403, "blocks"}, {404, "does not exist"}, {410, "does not exist"},
		{429, "too many requests"}, {451, "legal"}, {500, "failing"}, {503, "failing"},
		{200, ""}, {301, ""}, {418, ""},
	} {
		got := statusHint(c.code)
		if c.want == "" {
			if got != "" {
				t.Errorf("statusHint(%d) = %q, want none", c.code, got)
			}
		} else if !strings.Contains(got, c.want) {
			t.Errorf("statusHint(%d) = %q, want it to mention %q", c.code, got, c.want)
		}
	}
}

// ---- maximum customization: a fully-changed config survives save -> load ----

func TestConfigFullCustomizationRoundTrip(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	want := Config{
		Width: 80, Center: false, Spacing: 2, HeadingRules: false, CodeFrame: false,
		GuessCodeLang: false, Links: "inline", Braille: false, Accent: "violet",
		Scrollbar: false, Footer: false, FooterRule: false, FooterHints: false,
		FooterProgress: "percent", FooterChips: false,
		Mouse: false, CopyOnSelect: false, WheelLines: 7,
		Animations: false, AnimScroll: false, AnimReveal: false, AnimPanels: false,
		AnimLoading: false, AnimNotices: false, ScrollSpeed: "fast",
		SearchEngine: "https://search.example/?q=%s", Homepage: "https://t.test/home",
		RenderJS: false, UpdateCheck: false, WhatsNew: true, History: false, HistoryLimit: 2500, PrecacheLinks: 12,
		Cache: false, CacheDays: 90, BackgroundRefresh: false,
		Keys: map[string][]string{"down": {"ctrl+n"}, "menu": {"F1", "?"}},
	}
	if err := saveConfig(want); err != nil {
		t.Fatal(err)
	}
	got, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round-trip changed the config:\n got %+v\nwant %+v", got, want)
	}
	// and every accent name must resolve to a real palette entry (a name
	// without one silently falls back to blue in setAccent)
	if len(accents) != len(accentNames) {
		t.Errorf("%d palette entries for %d names", len(accents), len(accentNames))
	}
	for _, name := range accentNames {
		if _, ok := accents[name]; !ok {
			t.Errorf("accent %q has no palette entry", name)
		}
	}
}

// ---- UI: every panel fits a small terminal, not just menu/index ----

func TestAllPanelsFitSmallTerminals(t *testing.T) {
	for _, sz := range [][2]int{{40, 10}, {30, 8}, {50, 12}, {24, 6}} {
		m := newTestModel(t, sz[0], sz[1])
		for _, key := range []string{",", "v", "'", "m"} { // settings, history, bookmarks, menu
			press(m, key)
			ls := lines(m)
			if len(ls) != sz[1] {
				t.Errorf("%dx%d key %q: %d lines", sz[0], sz[1], key, len(ls))
			}
			for i, l := range ls {
				if ansi.StringWidth(l) > sz[0] {
					t.Errorf("%dx%d key %q: line %d overflows (%d): %q", sz[0], sz[1], key, i, ansi.StringWidth(l), ansi.Strip(l))
				}
			}
			press(m, "esc")
		}
	}
}

// ---- page notes ----

func TestNoteStoreRoundTripAndLists(t *testing.T) {
	isolateAll(t)
	url := "https://a.test/page"
	if err := noteSet(url, "remember this"); err != nil {
		t.Fatal(err)
	}
	if got := noteGet(url); got != "remember this" {
		t.Fatalf("noteGet = %q", got)
	}
	at := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	_ = writeHistory([]Visit{{URL: url, Title: "Page", At: at}})
	_ = writeBookmarks([]Visit{{URL: url, Title: "Page", At: at}})
	if got := historyList(); len(got) != 1 || got[0].Note != "remember this" {
		t.Fatalf("history note: %+v", got)
	}
	if got := bookmarkList(); len(got) != 1 || got[0].Note != "remember this" {
		t.Fatalf("bookmark note: %+v", got)
	}
	cfgDef := defaultConfig()
	if md := startPageMD(&cfgDef, bookmarkList(), nil); !strings.Contains(md, "✎ remember this") {
		t.Fatalf("start page hides the note:\n%v", md)
	}
	// an empty note removes it everywhere
	if err := noteSet(url, ""); err != nil {
		t.Fatal(err)
	}
	if noteGet(url) != "" || historyList()[0].Note != "" {
		t.Fatal("an emptied note must be gone")
	}
	// read-only MCP sessions may not write notes
	mcpReadOnly = true
	defer func() { mcpReadOnly = false }()
	if err := noteSet(url, "nope"); err == nil {
		t.Error("noteSet in read-only mode must fail")
	}
}

func TestNotePromptFlow(t *testing.T) {
	isolateAll(t)
	m := newTestModel(t, 100, 40)
	press(m, "a")
	if m.mode != modePrompt || m.promptKind != promptNote {
		t.Fatalf("a must open the note prompt, mode=%v kind=%v", m.mode, m.promptKind)
	}
	typeText(m, "my note")
	press(m, "enter")
	if m.mode != modeRead || noteGet(m.src) != "my note" || !m.hasNote {
		t.Fatalf("after save: mode=%v note=%q hasNote=%v", m.mode, noteGet(m.src), m.hasNote)
	}
	if !strings.Contains(lastRow(m), "note") {
		t.Errorf("the footer must chip the note: %q", lastRow(m))
	}
	// reopening prefills; esc cancels without changes
	press(m, "a")
	if m.promptText != "my note" {
		t.Errorf("prompt not prefilled: %q", m.promptText)
	}
	press(m, "esc")
	if m.mode != modeRead || noteGet(m.src) != "my note" {
		t.Error("esc must cancel the edit")
	}
	// deleting every character and confirming removes the note
	press(m, "a")
	for range len([]rune(m.promptText)) {
		press(m, "backspace")
	}
	press(m, "enter")
	if noteGet(m.src) != "" || m.hasNote {
		t.Errorf("emptied note must be removed (note=%q hasNote=%v)", noteGet(m.src), m.hasNote)
	}
}

// ---- custom search URL from Settings ----

func TestCustomSearchURLPrompt(t *testing.T) {
	resetGlobals(t)
	m := newTestModel(t, 100, 40)
	m.mode, m.sel = modeSettings, optionIndex(t, m, "Custom search URL…")
	press(m, "enter")
	if m.mode != modePrompt || m.promptKind != promptSearchEngine {
		t.Fatalf("enter must open the search-URL prompt, mode=%v", m.mode)
	}
	// invalid: no %s — the prompt stays open
	m.promptText = "https://example.com/search?q="
	press(m, "enter")
	if m.mode != modePrompt {
		t.Fatal("an URL without the query placeholder must be rejected in the prompt")
	}
	m.promptText = "https://ejemplo.test/buscar?q=%s"
	press(m, "enter")
	if m.cfg.SearchEngine != m.promptText || m.mode != modeSettings {
		t.Fatalf("after save: engine=%q mode=%v", m.cfg.SearchEngine, m.mode)
	}
	saved, err := loadConfig()
	if err != nil || saved.SearchEngine != "https://ejemplo.test/buscar?q=%s" {
		t.Fatalf("custom URL must persist: %+v err=%v", saved.SearchEngine, err)
	}
	if target, search := normalizeInput("hola mundo", saved.SearchEngine); !search || target != "https://ejemplo.test/buscar?q=hola+mundo" {
		t.Errorf("custom engine routing: %q %v", target, search)
	}
	press(m, "esc")
}

// ---- panel ordering ----

func TestSortVisitsModes(t *testing.T) {
	vs := []Visit{
		{URL: "https://b.test/2", Title: "banana", At: time.Unix(200, 0)},
		{URL: "https://a.test/1", Title: "Apple", At: time.Unix(100, 0)},
		{URL: "https://c.test/3", Title: "cherry", At: time.Unix(300, 0)},
	}
	titles := func(in []Visit) string {
		var ss []string
		for _, v := range in {
			ss = append(ss, v.Title)
		}
		return strings.Join(ss, ",")
	}
	if got := titles(sortVisits(vs, 0)); got != "banana,Apple,cherry" {
		t.Errorf("recent keeps order: %s", got)
	}
	if got := titles(sortVisits(vs, 1)); got != "Apple,banana,cherry" {
		t.Errorf("title A-Z: %s", got)
	}
	if got := titles(sortVisits(vs, 2)); got != "Apple,banana,cherry" { // a.test < b.test < c.test
		t.Errorf("address A-Z: %s", got)
	}
	if got := titles(sortVisits(vs, 3)); got != "cherry,Apple,banana" {
		t.Errorf("oldest reverses: %s", got)
	}
	if titles(vs) != "banana,Apple,cherry" {
		t.Error("sorting must not mutate the input")
	}
}

func TestListSortKeyCyclesAndNoteEdit(t *testing.T) {
	m := newTestModel(t, 100, 40) // isolates the dirs: write state after this
	at := time.Unix(100, 0)
	_ = writeBookmarks([]Visit{
		{URL: "https://b.test/2", Title: "banana", At: at},
		{URL: "https://a.test/1", Title: "Apple", At: at.Add(time.Hour)},
	})
	_ = noteSet("https://a.test/1", "the apple page")
	press(m, "'") // bookmarks panel
	if m.mode != modeList {
		t.Fatalf("bookmarks panel did not open (mode %v)", m.mode)
	}
	rows := m.listRows() // newest first: Apple (later At) then banana
	if len(rows) != 2 || !strings.Contains(rows[0].label, "Apple") {
		t.Fatalf("rows: %+v", rows)
	}
	if !strings.Contains(rows[0].hint, "✎ the apple page") {
		t.Errorf("the note must show in the row hint: %+v", rows[0])
	}
	// ctrl+s cycles to title A-Z
	m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if m.listSort != 1 || m.list.sort != 1 {
		t.Fatalf("ctrl+s did not cycle: %d/%d", m.listSort, m.list.sort)
	}
	// ctrl+a opens the note prompt for the selected entry
	m.Update(tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	if m.mode != modePrompt || m.promptFor != m.list.view()[0].URL {
		t.Fatalf("ctrl+a prompt: mode=%v for=%q", m.mode, m.promptFor)
	}
	press(m, "esc")
	if m.mode != modeList {
		t.Errorf("esc must return to the panel, mode=%v", m.mode)
	}
	press(m, "esc")
}

// ---- precache ----

func TestVisibleLinkURLs(t *testing.T) {
	doc := &Doc{
		URLs: []string{"https://a.test/1", "https://a.test/2", "file:///etc/passwd", "https://a.test/3#frag"},
		Links: []LinkSpan{
			{Line: 0, ID: 0}, {Line: 1, ID: 1}, {Line: 2, ID: 0}, // dup of 0
			{Line: 2, ID: 2}, {Line: 9, ID: 3}, // below the fold
		},
	}
	got := visibleLinkURLs(doc, 0, 3)
	want := []string{"https://a.test/1", "https://a.test/2"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("visibleLinkURLs = %v, want %v", got, want)
	}
	if visibleLinkURLs(doc, 0, 0) != nil || visibleLinkURLs(nil, 0, 5) != nil {
		t.Error("empty viewport or doc must give nil")
	}
}

func TestPrecacheFetchesVisibleLinks(t *testing.T) {
	isolateAll(t)
	old := cacheOn
	cacheOn = true
	t.Cleanup(func() { cacheOn = old })

	hits := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits[r.URL.Path]++
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, "<html><head><title>P%s</title></head><body><article><h1>Page %s</h1><p>%s</p></article></body></html>",
			r.URL.Path, r.URL.Path, strings.Repeat("plenty of ordinary words to read. ", 30))
	}))
	defer srv.Close()

	cfg := defaultConfig()
	cfg.Animations = false
	m := newModel(srv.URL+"/a", cfg, false, nil)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	md := "# A\n\n[to b](" + srv.URL + "/b) and [to c](" + srv.URL + "/c)\n\n" +
		strings.Repeat("filler to read. ", 40)
	_, cmd := m.Update(loadedMsg{src: srv.URL + "/a", md: md})
	settle(m, cmd)
	if _, _, ok := cacheGet(srv.URL + "/b"); !ok {
		t.Error("/b was not precached")
	}
	if _, _, ok := cacheGet(srv.URL + "/c"); !ok {
		t.Error("/c was not precached")
	}
	if hits["/b"] != 1 || hits["/c"] != 1 {
		t.Errorf("hits /b=%d /c=%d, want 1 each", hits["/b"], hits["/c"])
	}
	if m.precacheBusy {
		t.Error("precache must clear its busy flag when done")
	}

	// with the setting off, nothing is fetched
	hits = map[string]int{}
	cfg.PrecacheLinks = 0
	m2 := newModel(srv.URL+"/a", cfg, false, nil)
	m2.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	_, cmd2 := m2.Update(loadedMsg{src: srv.URL + "/a", md: md})
	settle(m2, cmd2)
	if hits["/b"] != 0 {
		t.Errorf("precache off still fetched /b %d times", hits["/b"])
	}
}
