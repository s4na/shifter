package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strconv"
	"testing"

	"example.invalid/translated/parts/flows"
)

const missing, busy = "controller.rb:8:3", "controller.rb:11:3"

func TestRescue(t *testing.T) {
	data, err := os.ReadFile("expected.json")
	var rows []struct {
		Code, Role, Type, Body string
		Status                 int
		Events                 []string
	}
	if err != nil || json.Unmarshal(data, &rows) != nil || len(rows) != 10 {
		t.Fatal(err, string(data))
	}
	var events []string
	hooks := flows.Hooks{
		Around: func(r *http.Request, _ flows.State, next func() http.HandlerFunc) http.HandlerFunc {
			events = append(events, "authorize")
			if r.Header.Get("X-Role") != "member" {
				return func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "text/html")
					w.WriteHeader(403)
				}
			}
			return next()
		},
		Steps: map[string]flows.Hook{
			"controller.rb:4:8": func(r *http.Request, _ flows.State) flows.Outcome {
				events = append(events, "check")
				return flows.Outcome{Choice: strconv.FormatBool(r.PathValue("code") != "skip")}
			},
			"controller.rb:9:5": func(_ *http.Request, state flows.State) flows.Outcome {
				if state["problem"] == "again" {
					return flows.Outcome{Rescue: busy}
				}
				events = append(events, "notice "+state["problem"].(string))
				return flows.Outcome{Choice: "continue"}
			},
		},
		WithInputs: map[string]flows.InputHook{
			"controller.rb:5:7": func(_ *http.Request, s flows.State, in flows.Inputs) flows.Outcome {
				code, ok := in.PathValue("controller.rb:5:14")
				if !ok {
					t.Fatal("missing path value")
				}
				events = append(events, code)
				switch code {
				case "missing", "deleted", "again":
					s["problem"] = code
					return flows.Outcome{Rescue: missing}
				case "busy":
					return flows.Outcome{Rescue: busy}
				case "unknown":
					return flows.Outcome{Rescue: "other.rb:4:3"}
				case "mixed":
					return flows.Outcome{Rescue: busy, Choice: "continue"}
				case "stop":
					return flows.Outcome{Rescue: busy, Stop: func(http.ResponseWriter, *http.Request) {}}
				}
				return flows.Outcome{Choice: "continue"}
			},
		},
	}
	invoke := func(code, role string) *httptest.ResponseRecorder {
		events = nil
		key := flows.Binding{"GET", "/notes/:code", "notes#show"}
		h := flows.Bind(key, hooks)
		r := httptest.NewRequest("GET", "/notes/"+code, nil)
		r.SetPathValue("code", code)
		r.Header.Set("X-Role", role)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, want := range rows {
		w := invoke(want.Code, want.Role)
		if w.Code != want.Status || w.Body.String() != want.Body || !reflect.DeepEqual(events, want.Events) {
			t.Fatal(w.Code, w.Body, events, want)
		}
		if w.Header().Get("Content-Type") != want.Type {
			t.Fatal(w.Header(), want.Type)
		}
	}
	for _, name := range []string{"unknown", "mixed", "stop", "again"} {
		if w := invoke(name, "member"); w.Code != 501 {
			t.Fatal(name, w.Code, w.Body)
		}
	}
	delete(hooks.Steps, "controller.rb:9:5")
	if w := invoke("found", "member"); w.Code != 501 || len(events) != 0 {
		t.Fatal("missing rescue hook ran", w.Code, events)
	}
}
