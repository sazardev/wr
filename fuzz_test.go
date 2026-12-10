package main

// Fuzz targets for the untrusted-input paths: page HTML (extraction), the
// Markdown derived from it (rendering), in-page search over arbitrary text
// and queries, the sanitizer that guards the terminal, and the command line.
//
// The seed corpus runs as part of the normal suite (`go test ./...`), so a
// regression found by fuzzing stays fixed once it lands here. To fuzz for
// real:
//
//	go test -run '^$' -fuzz FuzzToMarkdown -fuzztime 1m
//	go test -run '^$' -fuzz FuzzRenderDoc -fuzztime 1m

import (
	"reflect"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// FuzzToMarkdown: arbitrary bytes in, Markdown out. Extraction must never
// panic and must never hand the renderer a string that is not valid UTF-8 or
// carries terminal control characters (other than tab/newline).
func FuzzToMarkdown(f *testing.F) {
	f.Add([]byte(`<html><head><title>T</title></head><body><article><h1>Hi</h1><p>one <a href="/x">link</a></p><pre><code class="language-go">x := 1</code></pre></article></body></html>`))
	f.Add([]byte(""))
	f.Add([]byte("\x00\xff\xfe<html><body><p>broken\x1b[31mred</p>"))
	f.Add([]byte(`<script>alert(1)</script><noscript>fallback</noscript><p>text</p>`))
	f.Add([]byte("<p>" + strings.Repeat("word ", 500) + "</p>"))
	f.Fuzz(func(t *testing.T, page []byte) {
		md, err := toMarkdown(page, "https://t.test/x")
		if err != nil {
			return // a parse failure is acceptable; a panic is not
		}
		if !utf8.ValidString(md) {
			t.Fatalf("invalid UTF-8 out: %q", md[:min(len(md), 80)])
		}
		for _, r := range md {
			if r != '\t' && r != '\n' && (r < 0x20 || (r >= 0x7f && r <= 0x9f)) {
				t.Fatalf("control rune %U survived extraction: %q", r, md[:min(len(md), 80)])
			}
		}
	})
}

// FuzzRenderDoc: arbitrary Markdown at arbitrary (clamped) widths. The
// invariants are structural: the parallel slices stay parallel, the plain
// text carries no escapes, and every recorded position points inside the
// document it describes.
func FuzzRenderDoc(f *testing.F) {
	f.Add("# Title\n\nSome *text* with a [link](https://t.test/x) and `code`.\n\n- a\n- b\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n```go\nx := 1\n```\n", 80)
	f.Add("", 80)
	f.Add("no trailing newline", 20)
	f.Add(strings.Repeat("longword", 200), 40)
	f.Add("# H\n\n1. one\n2. two\n\n> quote\n\n---\n", 100)
	f.Fuzz(func(t *testing.T, md string, width int) {
		w := 20 + ((width%380)+380)%380 // the configured range, 20..399
		cfg := defaultConfig()
		cfg.Animations = false
		doc := renderDoc(md, w, cfg)
		if len(doc.Plain) != len(doc.Lines) || len(doc.Meta) != len(doc.Lines) {
			t.Fatalf("parallel slices diverged: %d lines, %d plain, %d meta",
				len(doc.Lines), len(doc.Plain), len(doc.Meta))
		}
		for i, p := range doc.Plain {
			if strings.ContainsRune(p, 0x1b) {
				t.Fatalf("escape survived into Plain line %d: %q", i, p)
			}
		}
		for _, h := range doc.Heads {
			if h.Line < 0 || h.Line >= max(len(doc.Lines), 1) {
				t.Fatalf("heading at line %d of %d", h.Line, len(doc.Lines))
			}
		}
		for _, sp := range doc.Links {
			if sp.Line < 0 || sp.Line >= len(doc.Lines) {
				t.Fatalf("link span line %d of %d", sp.Line, len(doc.Lines))
			}
			if sp.From < 0 || sp.To < sp.From {
				t.Fatalf("link span [%d,%d)", sp.From, sp.To)
			}
			if n := utf8.RuneCountInString(doc.Plain[sp.Line]); sp.To > n {
				t.Fatalf("link span [%d,%d) past rune count %d of %q", sp.From, sp.To, n, doc.Plain[sp.Line])
			}
			if sp.ID < 0 || sp.ID >= len(doc.URLs) {
				t.Fatalf("link id %d with %d urls", sp.ID, len(doc.URLs))
			}
		}
	})
}

// FuzzFindMatches: every match must be a real, in-bounds, non-overlapping
// occurrence — under the same smart-case rule the renderer relies on.
func FuzzFindMatches(f *testing.F) {
	f.Add("hello world hello", "hello")
	f.Add("Hello HELLO hello", "Hello")
	f.Add("αβγδ αβγδ", "γδ")
	f.Add("", "")
	f.Add("aaaa", "aa")
	f.Fuzz(func(t *testing.T, text, query string) {
		plain := strings.Split(text, "\n")
		got := findMatches(plain, query)
		if query == "" {
			if got != nil {
				t.Fatalf("empty query gave %v", got)
			}
			return
		}
		fold := strings.IndexFunc(query, unicode.IsUpper) < 0
		qr := []rune(query)
		prevLine, prevEnd := -1, 0
		for _, m := range got {
			if m.line < 0 || m.line >= len(plain) {
				t.Fatalf("match line %d of %d", m.line, len(plain))
			}
			lr := []rune(plain[m.line])
			if m.sp[0] < 0 || m.sp[1] > len(lr) || m.sp[1]-m.sp[0] != len(qr) {
				t.Fatalf("match %v is not a %d-rune occurrence", m.sp, len(qr))
			}
			if m.line == prevLine && m.sp[0] < prevEnd {
				t.Fatalf("overlapping matches %v after %d", m.sp, prevEnd)
			}
			prevLine, prevEnd = m.line, m.sp[1]
			seg := lr[m.sp[0]:m.sp[1]]
			ok := true
			for i := range seg {
				a, b := seg[i], qr[i]
				if fold {
					a, b = unicode.ToLower(a), unicode.ToLower(b)
				}
				if a != b {
					ok = false
				}
			}
			if !ok {
				t.Fatalf("match %q under smart-case(fold=%v) != query %q", string(seg), fold, query)
			}
		}
	})
}

// FuzzSanitize: the terminal guard. Output must be free of control runes
// and stable (sanitizing twice changes nothing).
func FuzzSanitize(f *testing.F) {
	f.Add("plain text")
	f.Add("with\x1b[31mescapes\x07and\x00controls")
	f.Add("tabs\tand\nnewlines\nstay")
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		out := sanitize(s)
		if !utf8.ValidString(out) {
			t.Fatalf("sanitize(%q) left invalid UTF-8: %q", s, out)
		}
		for _, r := range out {
			if r != '\t' && r != '\n' && (r < 0x20 || (r >= 0x7f && r <= 0x9f)) {
				t.Fatalf("control rune %U survived sanitize(%q)", r, s)
			}
		}
		if again := sanitize(out); again != out {
			t.Fatalf("sanitize is not idempotent: %q -> %q -> %q", s, out, again)
		}
	})
}

// FuzzParseArgs: any command line parses without a panic and deterministically.
func FuzzParseArgs(f *testing.F) {
	f.Add("--md example.com")
	f.Add("-h")
	f.Add("")
	f.Add("-L --fresh some words here")
	f.Add("--unknown")
	f.Fuzz(func(t *testing.T, line string) {
		args := strings.Fields(line)
		o1, err1 := parseArgs(args)
		o2, err2 := parseArgs(args)
		if (err1 == nil) != (err2 == nil) {
			t.Fatalf("parseArgs(%q) is not deterministic: %v vs %v", args, err1, err2)
		}
		if err1 == nil && !reflect.DeepEqual(o1, o2) {
			t.Fatalf("parseArgs(%q) differs between runs: %+v vs %+v", args, o1, o2)
		}
	})
}
