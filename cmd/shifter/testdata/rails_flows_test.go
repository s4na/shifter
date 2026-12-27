package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"example.invalid/translated/parts/flows"
	"example.invalid/translated/shifted"
)

type sample struct {
	URL, Method, Accept, Kind, Input          string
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
	if part.Converted != 1 || len(part.Report.Flows) != 1 || len(part.Report.Flows[0].Bindings) != 4 {
		t.Fatal(part)
	}
	keys := map[string]string{}
	for _, h := range part.Report.Flows[0].Hooks {
		keys[h.Kind] = h.Key
	}
	return keys
}

func (tc sample) probe(h http.Handler) *httptest.ResponseRecorder {
	req := httptest.NewRequest(tc.Method, tc.URL, nil)
	if tc.Input != "" {
		req = httptest.NewRequest(tc.Method, tc.URL, strings.NewReader(tc.Input))
		req.Header.Set("Content-Type", tc.Kind)
	}
	if tc.Accept != "" {
		req.Header.Set("Accept", tc.Accept)
	}
	req.Host = "untrusted.invalid"
	req.Header.Set("X-Forwarded-Host", "untrusted.invalid")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestCallbacks(t *testing.T) {
	keys := hookKeys(t)
	var rows []sample
	readFile(t, "expected.json", &rows)
	if len(rows) != 32 {
		t.Fatal(len(rows))
	}
	server, err := Handler(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range rows {
		var events []string
		key := flows.Binding{tc.Method, tc.Path, "samples#show"}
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
		if tc.probe(server).Code != 501 || tc.probe(flows.Bind(key, hooks)).Code != 501 || len(events) != 0 {
			t.Fatal("an omitted redirect origin must block every path before callbacks")
		}
		hooks.Steps[keys["origin"]] = func(*http.Request, flows.State) flows.Outcome { return flows.Outcome{Choice: "http://127.0.0.1"} }
		manual := flows.Bind(key, hooks)
		hooks.StandardFormats = true
		hooks.RedirectOrigin = "http://127.0.0.1"
		automatic := []string{"origin", "format", "head_format"}
		for _, kind := range automatic {
			delete(hooks.Steps, keys[kind])
		}
		for _, kind := range automatic {
			hooks.Steps[keys[kind]] = nil
			if tc.probe(flows.Bind(key, hooks)).Code != 501 || len(events) != 0 {
				t.Fatal("duplicate " + kind)
			}
			delete(hooks.Steps, keys[kind])
		}
		for _, origin := range []string{"", "https://example.invalid/path", "https://name@example.invalid", "http://example.invalid:70000"} {
			bad := hooks
			bad.RedirectOrigin = origin
			if tc.probe(flows.Bind(key, bad)).Code != 501 || len(events) != 0 {
				t.Fatal("unsafe or missing origin")
			}
		}
		generated, err := shifted.Bind(func(route shifted.Route) (http.Handler, error) {
			return flows.Bind(flows.Binding{route.Method, route.Path, "samples#show"}, hooks), nil
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range []http.Handler{manual, generated, manual, generated} {
			events = nil
			w := tc.probe(h)
			if w.Code != tc.Status || w.Header().Get("Content-Type") != tc.Media || w.Header().Get("Location") != tc.Location ||
				w.Body.String() != tc.Body || !slices.Equal(events, tc.Events) {
				t.Fatalf("Rails %+v, Go %d %v %q %v", tc, w.Code, w.Header(), w.Body.String(), events)
			}
		}
		if tc.Role == "member" && tc.Method == "GET" && tc.Accept == "*/*" {
			tc.Accept = "application/json;q=0"
			events = nil
			if tc.probe(generated).Code != 501 || !slices.Equal(events, []string{"around"}) {
				t.Fatal("unsupported negotiation must stop after authorization and before action effects")
			}
		}
		hooks.Around = nil
		if tc.probe(flows.Bind(key, hooks)).Code != 501 {
			t.Fatal("missing wrapper")
		}
	}
}
