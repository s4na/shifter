package render

import "testing"

func TestBodyChecksHeaderOrCall(t *testing.T) {
	header := &Header{Source: "header", Name: "X-Display"}
	call := &Call{Source: "call", Target: "helper"}
	for _, tc := range []struct {
		header *Header
		call   *Call
		valid  bool
	}{
		{header, nil, true},
		{nil, call, true},
		{nil, nil, true},
		{header, call, false},
		{nil, &Call{Target: "helper"}, false},
		{nil, &Call{Source: "call"}, false},
		{&Header{Name: "X-Display"}, nil, false},
		{&Header{Source: "header", Name: "Content-Type"}, nil, false},
		{&Header{Source: "header", Name: "X-Raw\n"}, nil, false},
		{&Header{Source: "header", Name: "x-Tag-2"}, nil, true},
	} {
		b := Body{Kind: "json", Source: "body", Status: 200, Header: tc.header, Call: tc.call}
		if b.Valid() != tc.valid {
			t.Fatal(tc.header, tc.call, tc.valid)
		}
	}
}
