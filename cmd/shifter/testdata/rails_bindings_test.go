package main

import (
	"net/http/httptest"
	"testing"
)

func TestLinkedActions(t *testing.T) {
	h, err := Handler(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, path, role string
		status, checks     int
		value              string
	}{
		{"GET", "/cards/alpha", "", 403, 1, ""},
		{"GET", "/cards/a%20b?slug=other", "yes", 204, 1, "a b"},
		{"HEAD", "/cards/42", "yes", 204, 1, "42"},
		{"POST", "/cards/42", "yes", 501, 0, ""},
		{"GET", "/alias/42", "yes", 501, 0, ""},
		{"GET", "/missing/42", "yes", 501, 0, ""},
		{"GET", "/wrong/42", "yes", 501, 0, ""},
		{"GET", "/both/42", "yes", 501, 0, ""},
		{"GET", "/twice/42", "yes", 501, 0, ""},
	} {
		checked, observed = 0, ""
		w := httptest.NewRecorder()
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r.Header.Set("X-Test-Member", tc.role)
		h.ServeHTTP(w, r)
		if w.Code != tc.status || checked != tc.checks || observed != tc.value {
			t.Fatal(tc, w.Code, checked, observed)
		}
	}
}
