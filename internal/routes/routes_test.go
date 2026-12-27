package routes

import "testing"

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
