package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Persistent browsing state, kept in the user's state directory
// (~/.local/state/wr): the visit history (append-only JSON lines) and the
// bookmarks (a small JSON file). Directory 0700, files 0600.

type Visit struct {
	URL   string
	Title string
	At    time.Time
	// Note is the page's note, attached when a list is read (it lives in
	// notes.json, not in the history/bookmarks files). Not persisted here.
	Note string `json:"-"`
}

type visitJSON struct {
	U string `json:"u"`
	T string `json:"t,omitempty"`
	A int64  `json:"a"`
}

func (v Visit) json() visitJSON  { return visitJSON{v.URL, v.Title, v.At.Unix()} }
func (j visitJSON) visit() Visit { return Visit{URL: j.U, Title: j.T, At: time.Unix(j.A, 0)} }

func stateDir() (string, error) {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "wr"), nil
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(h, ".local", "state", "wr"), nil
}

func statePath(name string) (string, error) {
	d, err := stateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, name), nil
}

func ensureStateDir() error {
	d, err := stateDir()
	if err != nil {
		return err
	}
	return os.MkdirAll(d, 0o700)
}

// writeAtomic replaces path without ever leaving it half-written. The parent
// directory must already exist.
func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		os.Remove(tmp.Name())
		return werr
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

// ---- history ----

// The history file is append-only and read whole for every panel, every
// address-bar suggestion and every recorded visit: parsing thousands of
// JSON lines each time cost ~8 ms with 5,000 entries. The parsed entries
// are cached and keyed by the file's identity (size, mtime and inode —
// writeAtomic renames, so the inode changes on every rewrite), which makes
// any write anywhere invalidate the cache on its own. Callers get a copy:
// several of them mutate the slice they are given.
type histKey struct {
	size     int64
	modNano  int64
	ino, dev uint64
}

var (
	histCacheMu  sync.Mutex
	histCacheKey histKey
	histCacheVs  []Visit
	histCacheOK  bool
)

func histKeyOf(fi os.FileInfo) histKey {
	k := histKey{size: fi.Size(), modNano: fi.ModTime().UnixNano()}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		k.ino, k.dev = uint64(st.Ino), uint64(st.Dev)
	}
	return k
}

// readHistoryShared returns the cached entries themselves: read-only
// callers (the history panel) skip the per-call copy. Never mutate the
// result; readHistory is the copying variant for the mutating callers.
func readHistoryShared() []Visit {
	path, err := statePath("history.jsonl")
	if err != nil {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	key := histKeyOf(info)
	histCacheMu.Lock()
	if histCacheOK && histCacheKey == key {
		vs := histCacheVs
		histCacheMu.Unlock()
		return vs
	}
	histCacheMu.Unlock()

	vs := readHistoryFile(path)
	if info2, err := os.Stat(path); err == nil && histKeyOf(info2) == key {
		histCacheMu.Lock()
		histCacheVs, histCacheKey, histCacheOK = vs, key, true
		histCacheMu.Unlock()
		return histCacheVs
	}
	return vs
}

func readHistory() []Visit {
	return append([]Visit(nil), readHistoryShared()...)
}

func readHistoryFile(path string) []Visit {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []Visit
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		var j visitJSON
		if json.Unmarshal(sc.Bytes(), &j) == nil && j.U != "" {
			out = append(out, j.visit())
		}
	}
	return out
}

func writeHistory(vs []Visit) error {
	if mcpReadOnly {
		return errReadOnly
	}
	path, err := statePath("history.jsonl")
	if err != nil {
		return err
	}
	if err := ensureStateDir(); err != nil {
		return err
	}
	var b strings.Builder
	for _, v := range vs {
		line, _ := json.Marshal(v.json())
		b.Write(line)
		b.WriteByte('\n')
	}
	return writeAtomic(path, []byte(b.String()))
}

// historyAdd records a visit. Visiting the same page again right away only
// refreshes its title; the file is trimmed to `limit` entries when it grows.
func historyAdd(url, title string, limit int) error {
	if mcpReadOnly {
		return nil // keep the session out of the user's history
	}
	vs := readHistory()
	if n := len(vs); n > 0 && vs[n-1].URL == url {
		if title != "" && vs[n-1].Title != title {
			vs[n-1].Title = title
			return writeHistory(vs)
		}
		return nil
	}
	v := Visit{URL: url, Title: title, At: time.Now()}
	if len(vs)+1 > limit*2 {
		vs = append(vs, v)
		return writeHistory(vs[len(vs)-limit:])
	}
	if err := ensureStateDir(); err != nil {
		return err
	}
	path, err := statePath("history.jsonl")
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	line, _ := json.Marshal(v.json())
	_, err = f.Write(append(line, '\n'))
	return err
}

// historyList is the history, most recent first, one entry per page.
func historyList() []Visit {
	vs := readHistoryShared() // read-only here: no copy needed
	seen := make(map[string]bool, len(vs))
	var out []Visit
	for i := len(vs) - 1; i >= 0; i-- {
		if !seen[vs[i].URL] {
			seen[vs[i].URL] = true
			out = append(out, vs[i])
		}
	}
	return attachNotes(out)
}

// attachNotes fills in each visit's Note from notes.json (one small read
// for a whole list).
func attachNotes(vs []Visit) []Visit {
	notes := notesMap()
	if len(notes) == 0 {
		return vs
	}
	for i := range vs {
		vs[i].Note = notes[vs[i].URL]
	}
	return vs
}

func historyDelete(url string) error {
	vs := readHistory()
	kept := vs[:0]
	for _, v := range vs {
		if v.URL != url {
			kept = append(kept, v)
		}
	}
	return writeHistory(kept)
}

func historyClear() error {
	if mcpReadOnly {
		return errReadOnly
	}
	path, err := statePath("history.jsonl")
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// ---- bookmarks ----

func readBookmarks() []Visit {
	path, err := statePath("bookmarks.json")
	if err != nil {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var js []visitJSON
	if json.Unmarshal(data, &js) != nil {
		return nil
	}
	out := make([]Visit, 0, len(js))
	for _, j := range js {
		if j.U != "" {
			out = append(out, j.visit())
		}
	}
	return out
}

func writeBookmarks(vs []Visit) error {
	if mcpReadOnly {
		return errReadOnly
	}
	path, err := statePath("bookmarks.json")
	if err != nil {
		return err
	}
	if err := ensureStateDir(); err != nil {
		return err
	}
	js := make([]visitJSON, len(vs))
	for i, v := range vs {
		js[i] = v.json()
	}
	data, _ := json.MarshalIndent(js, "", "  ")
	return writeAtomic(path, data)
}

// bookmarkList is newest first.
func bookmarkList() []Visit {
	vs := readBookmarks()
	for i, j := 0, len(vs)-1; i < j; i, j = i+1, j-1 {
		vs[i], vs[j] = vs[j], vs[i]
	}
	return attachNotes(vs)
}

func isBookmarked(url string) bool {
	for _, v := range readBookmarks() {
		if v.URL == url {
			return true
		}
	}
	return false
}

// bookmarkToggle adds the page, or removes it if it was already bookmarked.
func bookmarkToggle(url, title string) (added bool, err error) {
	vs := readBookmarks()
	for i, v := range vs {
		if v.URL == url {
			return false, writeBookmarks(append(vs[:i:i], vs[i+1:]...))
		}
	}
	return true, writeBookmarks(append(vs, Visit{URL: url, Title: title, At: time.Now()}))
}

func bookmarkDelete(url string) error {
	vs := readBookmarks()
	kept := vs[:0]
	for _, v := range vs {
		if v.URL != url {
			kept = append(kept, v)
		}
	}
	return writeBookmarks(kept)
}

// ---- page notes ----
//
// One free-text note per page, kept in notes.json (url -> {text, when}).
// Notes are not visit state: they outlive history trimming and attach to
// whatever list shows the page. An empty note deletes the entry.

type noteEntry struct {
	Text string `json:"t"`
	At   int64  `json:"a"`
}

func readNotes() map[string]noteEntry {
	path, err := statePath("notes.json")
	if err != nil {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var m map[string]noteEntry
	if json.Unmarshal(data, &m) != nil {
		return nil
	}
	return m
}

// notesMap is url -> note text, for attaching to a whole list at once.
func notesMap() map[string]string {
	raw := readNotes()
	if len(raw) == 0 {
		return nil
	}
	out := make(map[string]string, len(raw))
	for url, e := range raw {
		if e.Text != "" {
			out[url] = e.Text
		}
	}
	return out
}

// noteGet returns the note of one page ("" when it has none).
func noteGet(url string) string {
	if url == "" {
		return ""
	}
	return readNotes()[url].Text
}

// noteSet saves (or, with empty text, removes) a page's note.
func noteSet(url, text string) error {
	if mcpReadOnly {
		return errReadOnly
	}
	if url == "" {
		return nil
	}
	notes := readNotes()
	if notes == nil {
		notes = map[string]noteEntry{}
	}
	if text == "" {
		delete(notes, url)
	} else {
		notes[url] = noteEntry{Text: text, At: time.Now().Unix()}
	}
	if err := ensureStateDir(); err != nil {
		return err
	}
	path, err := statePath("notes.json")
	if err != nil {
		return err
	}
	data, _ := json.MarshalIndent(notes, "", "  ")
	return writeAtomic(path, data)
}

// humanAge is a short "how long ago" for lists.
func humanAge(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}
