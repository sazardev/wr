package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func isolate(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", d)
	return filepath.Join(d, "wr")
}

func TestCacheRoundTrip(t *testing.T) {
	isolate(t)
	if _, _, ok := cacheGet("https://a.test/x"); ok {
		t.Fatal("hit on an empty cache")
	}
	if err := cachePut("https://a.test/x", "# Hello\n\nbody\n"); err != nil {
		t.Fatal(err)
	}
	md, saved, ok := cacheGet("https://a.test/x")
	if !ok || md != "# Hello\n\nbody\n" {
		t.Fatalf("ok=%v md=%q", ok, md)
	}
	if time.Since(saved) > time.Minute {
		t.Fatalf("wrong date: %v", saved)
	}
}

func TestCacheDeleteAndStats(t *testing.T) {
	isolate(t)
	_ = cachePut("https://a.test/1", "one")
	_ = cachePut("https://a.test/2", "two two")
	if n, size := cacheStats(); n != 2 || size <= 0 {
		t.Fatalf("stats: n=%d size=%d", n, size)
	}
	if err := cacheDelete("https://a.test/1"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := cacheGet("https://a.test/1"); ok {
		t.Fatal("the deleted entry is still there")
	}
	if _, _, ok := cacheGet("https://a.test/2"); !ok {
		t.Fatal("deleted the wrong entry")
	}
	if err := cacheDelete("https://a.test/no-existe"); err != nil {
		t.Fatalf("deleting something missing is not an error: %v", err)
	}
	if got := humanSize(2048); got != "2 KB" {
		t.Fatalf("humanSize: %q", got)
	}
}

func TestCacheRejectsMismatchedOrTamperedEntries(t *testing.T) {
	dir := isolate(t)
	_ = cachePut("https://a.test/x", "ok")
	path := cachePath(dir, "https://a.test/x")

	// the entry claims to be for another URL (collision or tampered file)
	data, _ := os.ReadFile(path)
	_ = os.WriteFile(path, []byte(strings.Replace(string(data), "https://a.test/x", "https://evil.test/y", 1)), 0o600)
	if _, _, ok := cacheGet("https://a.test/x"); ok {
		t.Fatal("accepted an entry for another URL")
	}
	// garbage header
	_ = os.WriteFile(path, []byte("garbage without a header"), 0o600)
	if _, _, ok := cacheGet("https://a.test/x"); ok {
		t.Fatal("accepted an entry without a header")
	}
}

func TestCachePermissionsAndPrune(t *testing.T) {
	dir := isolate(t)
	_ = cachePut("https://a.test/x", "ok")
	if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o700 {
		t.Errorf("dir perms %v", fi.Mode().Perm())
	}
	if fi, _ := os.Stat(cachePath(dir, "https://a.test/x")); fi.Mode().Perm() != 0o600 {
		t.Errorf("file perms %v", fi.Mode().Perm())
	}

	old := filepath.Join(dir, "old.md")
	tmp := filepath.Join(dir, "tmp-orphan")
	fresh := filepath.Join(dir, "tmp-recent")
	for _, f := range []string{old, tmp, fresh} {
		_ = os.WriteFile(f, []byte("x"), 0o600)
	}
	_ = os.Chtimes(old, time.Now().Add(-31*24*time.Hour), time.Now().Add(-31*24*time.Hour))
	_ = os.Chtimes(tmp, time.Now().Add(-2*time.Hour), time.Now().Add(-2*time.Hour))
	pruneCache(dir)
	if _, err := os.Stat(old); err == nil {
		t.Error("did not delete the entry older than 30 days")
	}
	if _, err := os.Stat(tmp); err == nil {
		t.Error("did not delete the orphaned temp file")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Error("deleted a recent temp file (it may be in use)")
	}
}

func TestCacheClear(t *testing.T) {
	dir := isolate(t)
	_ = cachePut("https://a.test/x", "ok")
	if err := cacheClear(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("the directory still exists")
	}
}

func TestSanitizeStripsEscapes(t *testing.T) {
	if got := sanitize("a\x1b[31mb\x07c\td\n"); got != "a[31mbc\td\n" {
		t.Fatalf("got %q", got)
	}
}

func TestSanitizeKeepsUTF8AndStripsC1Controls(t *testing.T) {
	in := "niño, acción — \u00a0 fine \u0085 \u009f done"
	got := sanitize(in)
	if !strings.Contains(got, "niño, acción — \u00a0 fine") || !strings.Contains(got, "done") {
		t.Errorf("valid UTF-8 was damaged: %q", got)
	}
	if strings.ContainsAny(got, "\u0085\u009f") {
		t.Errorf("C1 controls survived: %q", got)
	}
	if got := sanitize("clean page"); got != "clean page" {
		t.Errorf("the fast path changed a clean page: %q", got)
	}
}

func TestCacheStoresCompressedWithValidators(t *testing.T) {
	dir := isolate(t)
	md := "# Title\n\n" + strings.Repeat("a paragraph of ordinary prose, repeated. ", 400)
	val := validators{etag: `"v42"`, lastModified: "Wed, 09 Dec 2026 00:00:00 GMT"}
	if err := cachePutV("https://a.test/big", md, val); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(cachePath(dir, "https://a.test/big"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() > int64(len(md))/3 {
		t.Errorf("entry is %d bytes for %d of Markdown: compression is not working", fi.Size(), len(md))
	}
	got, _, gotVal, ok := cacheGetFull("https://a.test/big")
	if !ok || got != md || gotVal != val {
		t.Fatalf("round trip: ok=%v val=%+v equal=%v", ok, gotVal, got == md)
	}
	// the validators come from the header alone (no decompression)
	if v := cacheValidators("https://a.test/big"); v != val {
		t.Errorf("header-only validators: %+v, want %+v", v, val)
	}
	// a corrupt gzip body is a miss, not a half page
	path := cachePath(dir, "https://a.test/big")
	data, _ := os.ReadFile(path)
	head, _, _ := strings.Cut(string(data), "\n")
	_ = os.WriteFile(path, []byte(head+"\nnot gzip at all"), 0o600)
	if _, _, ok := cacheGet("https://a.test/big"); ok {
		t.Error("a corrupt compressed entry must be a cache miss")
	}
	// and a URL with a space still parses (the URL is the rest of the line)
	if err := cachePutV("https://a.test/with space", "x", val); err != nil {
		t.Fatal(err)
	}
	if _, _, v, ok := cacheGetFull("https://a.test/with space"); !ok || v != val {
		t.Errorf("URL with space: ok=%v val=%+v", ok, v)
	}
}

func TestCacheReadsLegacyPlainEntries(t *testing.T) {
	dir := isolate(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := cachePath(dir, "https://a.test/old")
	legacy := "wr-cache 2 1700000000 https://a.test/old\n# Old\n\nplain body\n"
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	md, saved, val, ok := cacheGetFull("https://a.test/old")
	if !ok || md != "# Old\n\nplain body\n" || !val.none() {
		t.Fatalf("legacy entry: ok=%v md=%q val=%+v", ok, md, val)
	}
	if saved.Unix() != 1700000000 {
		t.Errorf("saved = %v", saved)
	}
	if v := cacheValidators("https://a.test/old"); !v.none() {
		t.Errorf("a v2 entry has no validators, got %+v", v)
	}
}

func TestCacheInfoIsMemoizedAndInvalidated(t *testing.T) {
	isolate(t)
	m := &model{cfg: defaultConfig()}
	m.now = time.Now()
	if n, _ := m.cacheInfo(); n != 0 {
		t.Fatalf("empty cache reports %d pages", n)
	}
	_ = cachePut("https://a.test/x", "body")
	if n, _ := m.cacheInfo(); n != 0 {
		t.Error("a redraw inside the time-to-live must not rescan the directory")
	}
	m.forgetCacheInfo()
	if n, _ := m.cacheInfo(); n != 1 {
		t.Errorf("after invalidation: %d pages", n)
	}
}
