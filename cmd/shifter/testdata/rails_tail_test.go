package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"testing"

	"example.invalid/translated/parts/flows"
)

func TestCalls(t *testing.T) {
	data, err := os.ReadFile("expected.json")
	var rows []struct {
		Action, Verb, Role, Open, Type, Body string
		Events                               []string
		Status                               int
	}
	if err != nil || json.Unmarshal(data, &rows) != nil || len(rows) != 24 {
		t.Fatal(err, string(data))
	}
	for _, want := range rows {
		var events []string
		record := func(name string) flows.Hook {
			return func(*http.Request, flows.State) flows.Outcome {
				events = append(events, name)
				return flows.Outcome{Choice: "continue"}
			}
		}
		hooks := flows.Hooks{
			Around: func(r *http.Request, s flows.State, next func() http.HandlerFunc) http.HandlerFunc {
				events = append(events, "gate")
				if r.Header.Get("X-Role") == "guest" {
					return func(w http.ResponseWriter, _ *http.Request) {
						w.Header().Set("Content-Type", "text/html")
						w.WriteHeader(403)
					}
				}
				s["sample"] = []int{7}
				send := next()
				// The wrapper can reuse hook-owned memory before send runs.
				if data, ok := s["data"].([]byte); ok {
					data[0] = '!'
				}
				return send
			},
			Steps:      map[string]flows.Hook{},
			WithBodies: map[string]flows.BodyHook{},
		}
		if want.Action == "preview" {
			hooks.Steps["controller.rb:4:5"] = record("preview")
			hooks.Steps["controller.rb:5:37"] = func(r *http.Request, _ flows.State) flows.Outcome {
				return flows.Outcome{Choice: strconv.FormatBool(r.Header.Get("X-Open") == "yes")}
			}
			hooks.Steps["controller.rb:11:5"] = record("summary")
			hooks.WithBodies["controller.rb:12:5"] = func(_ *http.Request, s flows.State, in flows.Inputs) ([]byte, error) {
				if _, ok := in.BoolArgument(); ok {
					t.Fatal("unexpected argument")
				}
				data, err := json.Marshal(s["sample"])
				s["data"] = data
				return data, err
			}
		} else {
			hooks.Steps["controller.rb:16:5"] = record("paint")
			hooks.WithBodies["controller.rb:17:5"] = func(_ *http.Request, _ flows.State, in flows.Inputs) ([]byte, error) {
				bright, ok := in.BoolArgument()
				if !ok {
					t.Fatal("missing argument")
				}
				return json.Marshal(map[string]bool{"bright": bright})
			}
		}
		route := flows.Binding{"GET", "/" + want.Action, "badges#" + want.Action}
		r := httptest.NewRequest(want.Verb, "/"+want.Action, nil)
		r.Header.Set("X-Role", want.Role)
		r.Header.Set("X-Open", want.Open)
		check := func(status int, body, media string, order []string) {
			t.Helper()
			events = nil
			w := httptest.NewRecorder()
			flows.Bind(route, hooks).ServeHTTP(w, r)
			if w.Code != status || w.Body.String() != body || w.Header().Get("Content-Type") != media || !slices.Equal(events, order) {
				t.Fatal(w.Code, w.Body, w.Header(), events, want)
			}
		}
		check(want.Status, want.Body, want.Type, want.Events)
		delete(hooks.Steps, "controller.rb:11:5")
		delete(hooks.Steps, "controller.rb:16:5")
		check(501, "", "", nil)
	}
}
