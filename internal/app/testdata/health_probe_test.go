// This test runs inside the generated module, after round-trip inspection.
package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"testing"
	"testing/synctest"
)

func TestHealth(t *testing.T) {
	h, err := Handler(nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("requests.json")
	if err != nil {
		t.Fatal(err)
	}
	var inputs [][3]string
	if err := json.Unmarshal(data, &inputs); err != nil {
		t.Fatal(err)
	}
	var replies []map[string]any
	synctest.Test(t, func(t *testing.T) {
		for _, in := range inputs {
			r := httptest.NewRequest(in[0], in[1], nil)
			if in[2] != "" {
				r.Header.Set("Accept", in[2])
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			replies = append(replies, map[string]any{
				"location": w.Header().Get("Location"), "status": w.Code, "media": w.Header().Get("Content-Type"),
				"vary": w.Header().Get("Vary"), "body": w.Body.String(),
			})
		}
	})
	out, err := json.Marshal(replies)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("replies.json", out, 0600); err != nil {
		t.Fatal(err)
	}
}
