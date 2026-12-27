package modcheck

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func lookup(t *testing.T, r Report, name string) Module {
	t.Helper()
	for _, m := range r.Modules {
		if m.Name == name {
			return m
		}
	}
	t.Fatalf("missing %s", name)
	return Module{}
}

func TestGoBoundaries(t *testing.T) {
	files := map[string][]byte{
		"internal/a/first.go": []byte(`package a
import _ "github.com/s4na/shifter/internal/b"
func One(){
 Two()
}
func Unrelated(){
 Two:=1
 _=Two
}
`),
		"internal/a/next.go": []byte(`package a
import _ "github.com/s4na/shifter/internal/b"
func Two(){}
`),
		"internal/b/b.go": []byte(`package b
import _ "github.com/s4na/shifter/internal/a"
type Item struct{}
func (i Item) Read(){}
`),
		"internal/b/source.go.txt": []byte("template\n"),
		"internal/b/b_test.go":     []byte("not Go"),
		"demo/sample.go":           []byte("not Go"),
	}
	r, err := Inspect(files)
	if err != nil {
		t.Fatal(err)
	}
	a := lookup(t, r, "internal/a")
	b := lookup(t, r, "internal/b")
	if len(r.Files) != 4 || len(r.Modules) != 2 || len(r.Cycles) != 2 || len(a.Imports) != 1 || len(b.ImportedBy) != 1 || !slices.Equal(a.Sources, []string{"internal/a/first.go", "internal/a/next.go"}) || a.Groups != 2 || a.Definitions != 3 || b.Groups != 1 || a.Lines != 12 || r.Files["internal/b/source.go.txt"] != 1 {
		t.Fatalf("unexpected boundaries: %+v", r)
	}
	if r.Functions["internal/a/first.go:internal/a.One"] != 3 {
		t.Fatal(r.Functions)
	}
	again, err := Inspect(files)
	if err != nil || !reflect.DeepEqual(r, again) {
		t.Fatal("report changed", again, err)
	}
}

func TestRubyBoundaries(t *testing.T) {
	t.Setenv("RUBYOPT", "--invalid-startup-hook")
	r, err := Inspect(map[string][]byte{
		"internal/sample.rb": []byte(`raise "do not run"
class Result
  def read
    @entry = Entry.new
  end
  def value = @entry
  def second = value
  def separate = 42
end
`),
		"internal/entry.rb": []byte(`class Entry
  def build = Result.new
end
`),
	})
	if err != nil {
		t.Fatal(err)
	}
	m := lookup(t, r, "internal/sample.rb:Result")
	if !slices.Equal(m.Sources, []string{"internal/sample.rb"}) || m.Groups != 2 || m.Definitions != 4 || len(m.Imports) != 1 || len(r.Cycles) != 2 || r.Functions[m.Name+"#read"] != 3 {
		t.Fatal(r)
	}
}

func TestParseFailures(t *testing.T) {
	for _, path := range []string{"main.go", "internal/x.rb", "demo/test.go"} {
		if _, err := Inspect(map[string][]byte{path: []byte("def (")}); err == nil {
			t.Error(path)
		}
	}
}

func TestRejectsOnlyNewOrWorseExcess(t *testing.T) {
	before := Report{Modules: []Module{{Name: "root", Imports: []string{"a", "b"}}}, Files: map[string]int{"a": 540, "b": 540, "c": 555}, Functions: map[string]int{"f": 110}, Cycles: []string{"a -> b"}}
	after := Report{Modules: []Module{{Name: "root", Imports: []string{"a", "b", "c"}}}, Files: map[string]int{"a": 540, "b": 539, "c": 556, "d": 500}, Functions: map[string]int{"f": 111, "g": 101}, Cycles: []string{"a -> b", "b -> c"}}
	l := DefaultLimits()
	l.Imports = 1
	if got := l.Check(before, before); len(got) != 0 {
		t.Error(got)
	}
	issues := l.Check(before, after)
	if len(issues) != 5 || !slices.IsSorted(issues) {
		t.Fatal(issues)
	}
	for _, want := range []string{"c: file", "f: function", "g: function", "b -> c", "root: direct"} {
		if !strings.Contains(strings.Join(issues, "\n"), want) {
			t.Error(issues)
		}
	}
}

func TestRubyInheritanceCanCloseACycle(t *testing.T) {
	files := map[string][]byte{
		"internal/types/base.rb":     []byte("class Base\n def child = Child.new\nend\n"),
		"internal/types/child.rb":    []byte("class Child < Base; end\n"),
		"internal/other/isolated.rb": []byte("class Other < Base; end\n"),
	}
	r, err := Inspect(files)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Cycles) != 2 || len(lookup(t, r, "internal/other/isolated.rb:Other").Imports) != 0 {
		t.Fatal(r)
	}
}

func TestRubyReceiverGroups(t *testing.T) {
	for _, c := range []struct {
		body   string
		groups int
	}{
		{"def self.first = second; def self.second = 42", 1},
		{"def first = (@x ||= 1); def second = @x", 1},
		{"def first = (@x &&= 1); def second = @x", 1},
		{"def first = (@x += 1); def second = @x", 1},
		{"def first; @x, @y = pair; end; def second = @x", 1},
		{"class << self; def first = second; end; def self.second = 42", 1},
		{"class << self; def first = @x; end; def second = @x", 2},
		{"def self.first = self.second; def second = 42", 2},
		{"def self.first = @value; def second = @value", 2},
		{"def first = self.second; def second = 42; def self.second = 42", 2},
	} {
		r, err := Inspect(map[string][]byte{"internal/sample.rb": []byte("class Sample; " + c.body + "; end")})
		if err != nil {
			t.Fatal(err)
		}
		if got := lookup(t, r, "internal/sample.rb:Sample").Groups; got != c.groups {
			t.Errorf("%s: got %d, want %d", c.body, got, c.groups)
		}
	}
}
