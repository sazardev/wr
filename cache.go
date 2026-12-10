package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// On-disk cache of the extracted Markdown, per URL. It lets a page you already
// read open instantly; while you read it is refreshed in the background for
// next time. It lives in the user cache directory (~/.cache/wr on Linux), with
// permissions 0700/0600.

const (
	// cacheVersion namespaces the file names (it is hashed into cachePath);
	// bumping it orphans every entry at once.
	cacheVersion = 2
	// cacheEntryVersion is the on-disk entry format:
	//   v2: "wr-cache 2 <secs> <src>\n<markdown>"
	//   v3: "wr-cache 3 <secs> <etag64|-> <lastmod64|-> <src>\n<gzip(markdown)>"
	// v3 stores the Markdown compressed (the cache of thousands of pages is
	// mostly size) and keeps the validators of the response it came from, so
	// a refresh can ask the server "changed?" instead of downloading again.
	cacheEntryVersion = 3
	cacheTmpAge       = time.Hour
)

// validators are the HTTP cache validators of the response a page came from:
// revalidating with them turns an unchanged page into a bodyless 304.
type validators struct {
	etag         string
	lastModified string
}

func (v validators) none() bool { return v.etag == "" && v.lastModified == "" }

var b64 = base64.RawURLEncoding

func b64Val(s string) string {
	if s == "" {
		return "-"
	}
	return b64.EncodeToString([]byte(s))
}

func unb64Val(s string) (string, bool) {
	if s == "-" {
		return "", true
	}
	b, err := b64.DecodeString(s)
	return string(b), err == nil
}

// cacheMaxAge and cacheOn are set from the configuration.
var (
	cacheMaxAge = 30 * 24 * time.Hour
	cacheOn     = true
)

func isHTTP(src string) bool {
	return strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://")
}

func cacheDir() (string, error) {
	d, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "wr"), nil
}

func cachePath(dir, src string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d|%s", cacheVersion, src)))
	return filepath.Join(dir, hex.EncodeToString(sum[:16])+".md")
}

// parseCacheHeader reads one entry header line. version is the entry format
// (2 or 3); the URL is the remainder of the line, so it may contain spaces.
func parseCacheHeader(header, src string) (secs int64, val validators, version int, ok bool) {
	if !strings.HasPrefix(header, "wr-cache ") {
		return 0, validators{}, 0, false
	}
	rest := header[len("wr-cache "):]
	vstr, rest, found := strings.Cut(rest, " ")
	if !found {
		return 0, validators{}, 0, false
	}
	version, err := strconv.Atoi(vstr)
	if err != nil {
		return 0, validators{}, 0, false
	}
	sstr, rest, found := strings.Cut(rest, " ")
	if !found {
		return 0, validators{}, 0, false
	}
	if secs, err = strconv.ParseInt(sstr, 10, 64); err != nil {
		return 0, validators{}, 0, false
	}
	switch version {
	case 2:
		if rest != src {
			return 0, validators{}, 0, false
		}
		return secs, validators{}, 2, true
	case cacheEntryVersion:
		etag64, rest, found := strings.Cut(rest, " ")
		if !found {
			return 0, validators{}, 0, false
		}
		lm64, url, found := strings.Cut(rest, " ")
		if !found || url != src {
			return 0, validators{}, 0, false
		}
		etag, ok1 := unb64Val(etag64)
		lm, ok2 := unb64Val(lm64)
		if !ok1 || !ok2 {
			return 0, validators{}, 0, false
		}
		return secs, validators{etag: etag, lastModified: lm}, 3, true
	}
	return 0, validators{}, 0, false
}

// gzip writers/readers and buffers are pooled: flate allocates its window
// and hash tables per writer, which would dominate the cost of storing a
// page if every put built a fresh one.
var (
	gzWriterPool = sync.Pool{New: func() any {
		w, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
		return w
	}}
	gzReaderPool = sync.Pool{New: func() any { return (*gzip.Reader)(nil) }}
	gzBufPool    = sync.Pool{New: func() any { return new(bytes.Buffer) }}
)

func gunzip(s string) (string, error) {
	r := gzReaderPool.Get().(*gzip.Reader)
	if r == nil {
		var err error
		r, err = gzip.NewReader(strings.NewReader(s))
		if err != nil {
			return "", err
		}
	} else if err := r.Reset(strings.NewReader(s)); err != nil {
		return "", err
	}
	defer func() {
		r.Close()
		gzReaderPool.Put(r)
	}()
	b, err := io.ReadAll(r)
	return string(b), err
}

// cacheGet returns the stored Markdown and when it was stored.
func cacheGet(src string) (md string, saved time.Time, ok bool) {
	md, saved, _, ok = cacheGetFull(src)
	return md, saved, ok
}

// cacheGetFull is cacheGet plus the validators the entry was stored with.
func cacheGetFull(src string) (md string, saved time.Time, val validators, ok bool) {
	dir, err := cacheDir()
	if err != nil {
		return "", time.Time{}, validators{}, false
	}
	data, err := os.ReadFile(cachePath(dir, src))
	if err != nil {
		return "", time.Time{}, validators{}, false
	}
	header, body, found := strings.Cut(string(data), "\n")
	if !found {
		return "", time.Time{}, validators{}, false
	}
	secs, val, version, ok := parseCacheHeader(header, src)
	if !ok {
		return "", time.Time{}, validators{}, false // old format or key collision
	}
	if version == cacheEntryVersion {
		md, err := gunzip(body)
		if err != nil {
			return "", time.Time{}, validators{}, false // corrupt entry: a miss
		}
		return md, time.Unix(secs, 0), val, true
	}
	return body, time.Unix(secs, 0), val, true
}

// cacheTouch renews an entry's age: a 304 revalidation proved the copy
// current, so the prune-by-age must not delete it for a file time that
// keeps receding.
func cacheTouch(src string) {
	dir, err := cacheDir()
	if err != nil {
		return
	}
	now := time.Now()
	_ = os.Chtimes(cachePath(dir, src), now, now)
}

// cacheValidators returns only the entry's HTTP validators, reading just the
// header line: the conditional-refresh path must not decompress the page
// just to ask the server whether it changed.
func cacheValidators(src string) validators {
	dir, err := cacheDir()
	if err != nil {
		return validators{}
	}
	f, err := os.Open(cachePath(dir, src))
	if err != nil {
		return validators{}
	}
	defer f.Close()
	line, err := bufio.NewReader(f).ReadString('\n')
	if err != nil && line == "" {
		return validators{}
	}
	_, val, version, ok := parseCacheHeader(strings.TrimSuffix(line, "\n"), src)
	if !ok || version != cacheEntryVersion {
		return validators{}
	}
	return val
}

// cachePut writes atomically (temp file + rename), so an interrupted refresh
// never leaves a half-written entry.
func cachePut(src, md string) error { return cachePutV(src, md, validators{}) }

// cachePutV is cachePut plus the validators of the response md came from.
// The body is stored gzip-compressed at BestSpeed: decompression stays in
// the tens of microseconds, and a cache of thousands of pages shrinks by
// roughly two thirds.
func cachePutV(src, md string, val validators) error {
	if mcpReadOnly {
		return nil // a read-only agent must not write page data to disk
	}
	dir, err := cacheDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	buf := gzBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	buf.Grow(min(len(md), 1<<20))
	gw := gzWriterPool.Get().(*gzip.Writer)
	gw.Reset(buf)
	_, werr := gw.Write([]byte(md))
	if cerr := gw.Close(); werr == nil {
		werr = cerr
	}
	gzWriterPool.Put(gw)
	if werr != nil {
		gzBufPool.Put(buf)
		return werr
	}
	header := fmt.Sprintf("wr-cache %d %d %s %s %s\n",
		cacheEntryVersion, time.Now().Unix(), b64Val(val.etag), b64Val(val.lastModified), src)
	data := append([]byte(header), buf.Bytes()...)
	gzBufPool.Put(buf)
	if err := writeAtomic(cachePath(dir, src), data); err != nil {
		return err
	}
	maybePruneCache(dir)
	return nil
}

// Pruning walks the whole cache directory. Doing that after every saved page
// would put a directory scan in the middle of loading; once an hour is enough
// to keep the disk bounded, and the age check is by file time, not by count.
var (
	pruneMu   sync.Mutex
	lastPrune time.Time
)

func maybePruneCache(dir string) {
	pruneMu.Lock()
	defer pruneMu.Unlock()
	if time.Since(lastPrune) < time.Hour {
		return
	}
	lastPrune = time.Now()
	pruneCache(dir)
}

// pruneCache deletes entries older than cacheMaxAge and orphaned temp files.
func pruneCache(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	now := time.Now()
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		age := now.Sub(info.ModTime())
		tmp := strings.HasPrefix(e.Name(), "tmp-") || strings.HasPrefix(e.Name(), ".tmp-")
		if age > cacheMaxAge || (tmp && age > cacheTmpAge) {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

func cacheClear() error {
	if mcpReadOnly {
		return errReadOnly
	}
	dir, err := cacheDir()
	if err != nil {
		return err
	}
	pruneMu.Lock()
	lastPrune = time.Time{}
	pruneMu.Unlock()
	return os.RemoveAll(dir)
}

// cacheDelete removes the entry for one URL.
func cacheDelete(src string) error {
	if mcpReadOnly {
		return errReadOnly
	}
	dir, err := cacheDir()
	if err != nil {
		return err
	}
	err = os.Remove(cachePath(dir, src))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// cacheStats counts stored pages and their size in bytes.
func cacheStats() (pages int, bytes int64) {
	dir, err := cacheDir()
	if err != nil {
		return 0, 0
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "tmp-") || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
			pages++
			bytes += info.Size()
		}
	}
	return pages, bytes
}

func humanSize(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.0f KB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
}
