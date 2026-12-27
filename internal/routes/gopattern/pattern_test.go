package gopattern

import "testing"

func TestParse(t *testing.T) {
	for input, want := range map[string]Pattern{
		"GET /{$}":                         {"GET", "/"},
		"GET /":                            {},
		"/notes":                           {},
		"GET /notes/:number":               {},
		"POST /events/*rest":               {},
		"PATCH\t  /notes/{volume}/{entry}": {"PATCH", "/notes/:volume/:entry"},
		"GET /notes/{volume}/{file...}":    {"GET", "/notes/:volume/*file"},
	} {
		if got := Parse(input); got != want {
			t.Errorf("Parse(%q) = %+v, want %+v", input, got, want)
		}
	}
}

func TestMayShadow(t *testing.T) {
	for _, pair := range []struct {
		earlier, later string
		warn           bool
	}{
		{"GET /notes/{id}", "GET /notes/new", true},
		{"GET /notes/new", "GET /notes/{id}", false},
		{"GET /notes/{id}", "GET /notes/{other}", true},
		{"GET /notes/{id}", "HEAD /notes/{id}", true},
		{"HEAD /notes/{id}", "GET /notes/{id}", false},
		{"GET /notes/{id}", "POST /notes/new", false},
		{"GET /notes/{id}", "GET /notes/{id}/edit", false},
		{"GET /notes/{file...}", "GET /notes/blue/file", true},
		{"GET /notes/blue/file", "GET /notes/{file...}", false},
		{"GET /notes/{id}/edit", "GET /notes/new/{page}", true},
		{"GET /notes/blue", "GET /notes/green", false},
		{"GET /{$}", "GET /{id}", false},
	} {
		if got := Parse(pair.earlier).MayShadow(Parse(pair.later)); got != pair.warn {
			t.Errorf("%q before %q: MayShadow = %t, want %t", pair.earlier, pair.later, got, pair.warn)
		}
	}
}
