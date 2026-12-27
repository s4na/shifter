package routes

import "testing"

func TestNumericParametersMustBeWholeAndUnique(t *testing.T) {
	r := Route{Method: "GET", Target: "show", Path: "/:band/:id/*tail", PathStyle: RailsFormat}
	for _, keys := range [][]string{{}, {"id", "id"}, {"format"}, {"tail"}, {"stale"}, {"band", "absent"}} {
		r.Digits = keys
		if r.Portable() {
			t.Errorf("accepted %v", keys)
		}
	}
	r.Digits = []string{"id", "band"}
	if !r.Portable() {
		t.Fatal(r)
	}
	r.PathStyle = GoSegment
	if r.Portable() {
		t.Fatal("accepted a Rails constraint on a Go wildcard")
	}
}

func TestPortablePathReservesOnlyApplicableRailsKeys(t *testing.T) {
	for _, tc := range []struct {
		style, path, ext string
		want             bool
	}{
		{RailsFormat, "/:format", "", false},
		{RailsNoFormat, "/:format", "", true},
		{RailsNoFormat, "/:action", "", false},
		{GoSegment, "/:action", "", true},
		{RailsFormat, "/~:id/:id", "", false},
		{RailsFormat, "/~:id/*rest", "json", true},
		{RailsNoFormat, "/~:id/*rest", "json", false},
		{GoSegment, "/~:id/*rest", "", false},
		{"", "/:id", "", true},
	} {
		r := Route{Method: "GET", Target: "show", Path: tc.path, PathStyle: tc.style, Extension: tc.ext}
		if r.Portable() != tc.want {
			t.Errorf("%+v: want portable %t", r, tc.want)
		}
	}
}
