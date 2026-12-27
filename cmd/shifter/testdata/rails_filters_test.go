package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"

	"example.invalid/translated/parts/flows"
	"example.invalid/translated/parts/params"
)

const (
	first   = "controller.rb:5:5"
	second  = "controller.rb:6:5"
	checked = "controller.rb:5:10"
	tag     = "controller.rb:6:10"
)

func status(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
}

func TestFilters(t *testing.T) {
	var cases []struct {
		Role, Body string
		Status     int
		Events     []any
	}
	raw, err := os.ReadFile("expected.json")
	if err != nil || json.Unmarshal(raw, &cases) != nil || len(cases) != 8 {
		t.Fatal(err, string(raw))
	}
	binding := flows.Binding{"POST", "/notes", "notes#create"}
	for _, tc := range cases {
		var events []any
		apply := func(site, other string) flows.InputHook {
			return func(_ *http.Request, s flows.State, in flows.Inputs) flows.Outcome {
				body := s["body"].([]byte)
				if _, err := in.Filter(other, body); !errors.Is(err, params.ErrUnknown) {
					t.Fatal("filter from another operation was accepted", err)
				}
				if _, err := in.Filter(site, []byte("{")); !errors.Is(err, params.ErrInvalidJSON) {
					t.Fatal("invalid JSON was accepted", err)
				}
				value, err := in.Filter(site, body)
				if errors.Is(err, params.ErrMissing) {
					return flows.Outcome{Stop: status(400)}
				}
				if err != nil {
					t.Fatal(err)
				}
				events = append(events, value)
				return flows.Outcome{Choice: "continue"}
			}
		}
		hooks := flows.Hooks{
			Around: func(_ *http.Request, s flows.State, next func() http.HandlerFunc) http.HandlerFunc {
				events = append(events, "check")
				if tc.Role != "editor" {
					return status(403)
				}
				s["body"] = []byte(tc.Body)
				return next()
			},
			WithInputs: map[string]flows.InputHook{first: apply(checked, tag), second: apply(tag, checked)},
		}
		invoke := func() int {
			w := httptest.NewRecorder()
			flows.Bind(binding, hooks).ServeHTTP(w, httptest.NewRequest("POST", "/notes", nil))
			return w.Code
		}
		if code := invoke(); code != tc.Status || !reflect.DeepEqual(events, tc.Events) {
			t.Fatalf("got %d %v, want %+v", code, events, tc)
		}
		events = nil
		hooks.Steps = map[string]flows.Hook{first: func(*http.Request, flows.State) flows.Outcome {
			return flows.Outcome{Choice: "continue"}
		}}
		if invoke() != 501 || len(events) > 0 {
			t.Fatal("duplicate binding ran")
		}
		hooks.Steps = nil
		hooks.WithInputs["unknown"] = apply(checked, tag)
		if invoke() != 501 || len(events) > 0 {
			t.Fatal("extra binding ran")
		}
		delete(hooks.WithInputs, "unknown")
		delete(hooks.WithInputs, second)
		if invoke() != 501 || len(events) > 0 {
			t.Fatal("missing binding ran")
		}
	}
}
