package modcheck

import (
	"reflect"
	"testing"
)

func TestFocus(t *testing.T) {
	r := Report{Modules: []Module{
		{Name: "source", Imports: []string{"client"}},
		{Name: "client", Imports: []string{"core"}},
		{Name: "core", Sources: []string{"first.go", "second.go"}, Imports: []string{"left", "right", "unknown"}},
		{Name: "left", Imports: []string{"data"}},
		{Name: "right", Imports: []string{"data"}},
		{Name: "data", Imports: []string{"left"}},
		{Name: "other"},
	}, Files: map[string]int{"first.go": 30, "second.go": 25, "other.go": 90}}
	f, err := r.Focus("core")
	if err != nil || !reflect.DeepEqual(f.Dependents, []string{"client", "source"}) ||
		!reflect.DeepEqual(f.Dependencies, []string{"data", "left", "right"}) ||
		!reflect.DeepEqual(f.Files, map[string]int{"first.go": 30, "second.go": 25}) {
		t.Fatal(f, err)
	}
	f, err = r.Focus("data")
	if err != nil || len(f.Dependents) != 5 || !reflect.DeepEqual(f.Dependencies, []string{"left"}) {
		t.Fatal(f, err)
	}
	if _, err := r.Focus("unknown"); err == nil {
		t.Fatal("expected unknown module error")
	}
}

func TestModuleLineLimitAcrossFiles(t *testing.T) {
	makeReport := func(n int) Report { return Report{Modules: []Module{{Name: "pkg", Lines: n}}} }
	check := DefaultLimits().Check
	for _, pair := range [][2]int{{700, 800}, {800, 801}, {804, 804}, {804, 803}, {804, 805}} {
		failures := check(makeReport(pair[0]), makeReport(pair[1]))
		if (len(failures) > 0) != (pair[1] > 800 && pair[1] > pair[0]) {
			t.Fatal(pair, failures)
		}
	}
}
