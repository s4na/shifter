package modcheck

import (
	"slices"
	"strings"
	"testing"
)

func TestEmbeddedSourcesBelongToTheReaderOnce(t *testing.T) {
	report, err := Inspect(map[string][]byte{
		"internal/a/entry.go":      []byte("package a\nimport _ \"embed\"\n//go:embed *.rb entry.go f.go.txt\nvar program string\nvar example = \"//go:embed unused.rb.txt\"\n"),
		"internal/a/more.go":       []byte("package a\nvar (\n//go:embed \"a b.rb\" `f.go.txt`\n code string\n)\n"),
		"internal/a/f.go.txt":      []byte("line one\nline two\n"),
		"internal/a/a b.rb":        []byte("class Example;end\n"),
		"internal/a/unused.rb.txt": []byte("unused\n"),
		"internal/a2/a.rb":         []byte("x\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	m, err := report.Focus("internal/a")
	if err != nil || m.Lines != 10 || m.WithEmbedded != 13 || len(m.Files) != 4 || !slices.Equal(m.Embedded, []string{"internal/a/a b.rb", "internal/a/f.go.txt"}) {
		t.Fatal(m, err)
	}
	if m.Files["internal/a/f.go.txt"] != 2 || len(m.Imports) != 0 {
		t.Fatal(m)
	}
}

func TestEmbeddedDirectoryAndAll(t *testing.T) {
	for _, tc := range []struct {
		pattern string
		want    int
	}{
		{"data", 1}, {"all:data", 3}, {"data/*", 3}, {"data/*.rb.txt", 2}, {"data/b", 0},
	} {
		r, err := Inspect(map[string][]byte{
			"main.go":                          []byte("package main\n//go:embed " + tc.pattern + "\nvar asset string\n"),
			"data.rb.txt":                      []byte("stray\n"),
			"internal/source.go":               []byte("package source\n"),
			"internal/data/regular.rb.txt":     []byte("one\n"),
			"internal/data/_child.rb.txt":      []byte("two\n"),
			"internal/data/.dir/nested.rb.txt": []byte("three\n"),
			"internal/entry.go":                []byte("package source\n//go:embed " + tc.pattern + "\nvar entry string\n"),
		})
		if err != nil {
			t.Fatal(err)
		}
		m := lookup(t, r, "internal")
		if len(m.Embedded) != tc.want || m.WithEmbedded != m.Lines+tc.want || len(lookup(t, r, ".").Embedded) != 0 {
			t.Fatal(tc, m)
		}
	}
}

func TestEmbeddedLimitUsesBothRevisions(t *testing.T) {
	measure := func(pattern string, n int) Report {
		t.Helper()
		r, err := Inspect(map[string][]byte{
			"main.go":       []byte("package main\n//go:embed " + pattern + "\nvar asset string\n"),
			"first.rb.txt":  []byte(strings.Repeat("a\n", n)),
			"second.rb.txt": []byte(strings.Repeat("b\n", 400)),
		})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	l := DefaultLimits()
	before := measure("*.rb.txt", 397)
	after := measure("*.rb.txt", 398)
	if issues := l.Check(before, after); len(issues) != 1 || !strings.Contains(issues[0], "801 (base 800, limit 800)") {
		t.Fatal(issues)
	}
	if len(l.Check(after, after))+len(l.Check(after, before)) != 0 {
		t.Fatal("unchanged or smaller sources failed")
	}
	if len(l.Check(measure("first.rb.txt", 398), after)) != 1 {
		t.Fatal("newly embedded file did not count")
	}
}

func TestBadEmbedPattern(t *testing.T) {
	for _, pattern := range []string{"../other.rb", "[", "\"missing", "\"first\"second"} {
		if _, err := Inspect(map[string][]byte{"main.go": []byte("package main\n//go:embed " + pattern + "\nvar asset string\n")}); err == nil {
			t.Error(pattern)
		}
	}
}
