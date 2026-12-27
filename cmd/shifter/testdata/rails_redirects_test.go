package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"example.invalid/translated/parts/flows"
)

type plan struct {
	Bindings []flows.Binding
	Hooks    []struct{ Kind, Key string }
}

func read(t *testing.T, path string, dest any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, dest); err != nil {
		t.Fatal(err)
	}
}

func TestRedirects(t *testing.T) {
	var report struct {
		Parts map[string]struct {
			Report struct{ Flows []plan }
		}
	}
	read(t, "shifter-project.json", &report)
	plans := map[string]plan{}
	for _, p := range report.Parts["flows"].Report.Flows {
		plans[p.Bindings[0][1]] = p
	}
	var rows []struct {
		Action, Method, Media, Location, Content, Body string
		Status                                         int
	}
	read(t, "expected.json", &rows)
	if len(rows) != 24 || len(plans) != 4 {
		t.Fatal(len(rows), len(plans))
	}
	for _, row := range rows {
		path := "/go/" + row.Action
		p := plans[path]
		var segmentKey string
		before := 0
		segment := map[string]string{"code": "alpha_2-9", "identifier": "35"}[row.Action]
		hooks := flows.Hooks{
			Around: func(_ *http.Request, s flows.State, next func() http.HandlerFunc) http.HandlerFunc {
				before++
				s["value"] = segment
				return next()
			},
			Steps: map[string]flows.Hook{},
		}
		for _, h := range p.Hooks {
			switch h.Kind {
			case "origin":
				hooks.Steps[h.Key] = func(*http.Request, flows.State) flows.Outcome {
					return flows.Outcome{Choice: "http://127.0.0.1"}
				}
			case "segment":
				segmentKey = h.Key
			}
		}
		probe := func() *httptest.ResponseRecorder {
			w := httptest.NewRecorder()
			req := httptest.NewRequest(row.Method, path+"?a=1", nil)
			req.Header.Set("Accept", row.Media)
			flows.Bind(p.Bindings[0], hooks).ServeHTTP(w, req)
			return w
		}
		if segment != "" {
			if segmentKey == "" || probe().Code != 501 || before != 0 {
				t.Fatal("a missing segment hook ran the callback")
			}
			hooks.Steps[segmentKey] = func(_ *http.Request, s flows.State) flows.Outcome {
				return flows.Outcome{Choice: s["value"].(string)}
			}
		}
		w := probe()
		if w.Code != row.Status || w.Header().Get("Location") != row.Location || w.Header().Get("Content-Type") != row.Content ||
			w.Body.String() != row.Body || row.Location == "" {
			t.Fatalf("Rails %+v, Go %d %v %q", row, w.Code, w.Header(), w.Body.String())
		}
		if segmentKey != "" {
			for _, invalid := range []string{"", ".", "..", "a/b", "%2f", "x?y", "a#b", "x\r\n", "//example.invalid"} {
				segment = invalid
				if bounced := probe(); bounced.Code != 501 || bounced.Header().Get("Location") != "" {
					t.Fatal("invalid redirect segment", invalid)
				}
			}
		}
	}
}
