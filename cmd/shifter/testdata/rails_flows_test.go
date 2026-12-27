package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"

	"example.invalid/translated/parts/flows"
)

type sample struct {
	Path, Role, Format, Media, Location, Body string
	Status                                    int
	Events                                    []string
}

func readFile(t *testing.T, name string, output any) {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, output); err != nil {
		t.Fatal(err)
	}
}

func hookKeys(t *testing.T) map[string]string {
	var project struct {
		Parts struct {
			Flows struct {
				Converted int
				Report    struct {
					Flows []struct {
						Hooks    []struct{ Kind, Key string }
						Bindings []flows.Binding
					}
				}
			}
		}
	}
	readFile(t, "shifter-project.json", &project)
	part := project.Parts.Flows
	if part.Converted != 1 || len(part.Report.Flows) != 1 || len(part.Report.Flows[0].Bindings) != 2 {
		t.Fatal(part)
	}
	keys := map[string]string{}
	for _, h := range part.Report.Flows[0].Hooks {
		keys[h.Kind] = h.Key
	}
	return keys
}

func TestCallbacks(t *testing.T) {
	keys := hookKeys(t)
	var rows []sample
	readFile(t, "expected.json", &rows)
	if len(rows) != 18 {
		t.Fatal(len(rows))
	}
	server, err := Handler(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range rows {
		var events []string
		key := flows.Binding{"GET", tc.Path, "samples#show"}
		req := httptest.NewRequest("GET", tc.Path, nil)
		probe := func(h http.Handler) *httptest.ResponseRecorder {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			return w
		}
		hooks := flows.Hooks{
			Around: func(r *http.Request, s flows.State, next func() http.HandlerFunc) http.HandlerFunc {
				if len(s) != 0 {
					t.Fatal("state leaked between requests")
				}
				events = append(events, "around")
				if tc.Role == "anonymous" {
					return func(w http.ResponseWriter, _ *http.Request) {
						// The fixture's before_action sends HTML even for JSON requests.
						w.Header().Set("Content-Type", "text/html")
						w.WriteHeader(401)
					}
				}
				return next()
			},
			Steps: map[string]flows.Hook{
				keys["predicate"]: func(*http.Request, flows.State) flows.Outcome {
					events = append(events, "predicate")
					if tc.Role == "member" {
						return flows.Outcome{Choice: "true"}
					}
					return flows.Outcome{Choice: "false"}
				},
				keys["run"]: func(_ *http.Request, s flows.State) flows.Outcome {
					events = append(events, "run")
					s["marked"] = true
					return flows.Outcome{Choice: "continue"}
				},
				keys["format"]: func(_ *http.Request, s flows.State) flows.Outcome {
					if s["marked"] != true {
						t.Fatal("action skipped the write")
					}
					return flows.Outcome{Choice: tc.Format}
				},
				keys["head_format"]: func(*http.Request, flows.State) flows.Outcome { return flows.Outcome{Choice: tc.Format} },
			},
		}
		if probe(server).Code != 501 || probe(flows.Bind(key, hooks)).Code != 501 || len(events) != 0 {
			t.Fatal("an omitted redirect origin must block every path before callbacks")
		}
		hooks.Steps[keys["origin"]] = func(*http.Request, flows.State) flows.Outcome { return flows.Outcome{Choice: "http://127.0.0.1"} }
		h := flows.Bind(key, hooks)
		for range 2 {
			events = nil
			w := probe(h)
			if w.Code != tc.Status || w.Header().Get("Content-Type") != tc.Media || w.Header().Get("Location") != tc.Location ||
				w.Body.String() != tc.Body || !slices.Equal(events, tc.Events) {
				t.Fatalf("Rails %+v, Go %d %v %q %v", tc, w.Code, w.Header(), w.Body.String(), events)
			}
		}
		hooks.Around = nil
		if probe(flows.Bind(key, hooks)).Code != 501 {
			t.Fatal("missing wrapper")
		}
	}
}
