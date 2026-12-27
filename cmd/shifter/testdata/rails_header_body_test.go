package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"

	"example.invalid/translated/parts/flows"
)

var tone = flows.Binding{"GET", "/tone", "lights#tone"}

const field, finish = "X-Palette-Revision", "controller.rb:7:5"

func toneHooks(events *[]string) flows.Hooks {
	return flows.Hooks{
		Around: func(r *http.Request, s flows.State, next func() http.HandlerFunc) http.HandlerFunc {
			*events = append(*events, "gate")
			if r.Header.Get("X-Role") == "guest" {
				return func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "text/html")
					w.WriteHeader(403)
				}
			}
			send := next()
			// Reusing the buffer here must not change the validated response.
			if data, ok := s["data"].([]byte); ok {
				data[0] = '!'
			}
			return send
		},
		Steps: map[string]flows.Hook{
			"controller.rb:4:5": func(r *http.Request, s flows.State) flows.Outcome {
				*events = append(*events, "palette")
				s["color"], s["version"] = "red", "v5"
				if r.Header.Get("X-Phase") == "sun" {
					s["color"], s["version"] = "blue", "v3"
				}
				return flows.Outcome{Choice: "continue"}
			},
			"controller.rb:5:5": func(_ *http.Request, s flows.State) flows.Outcome {
				*events = append(*events, s["color"].(string))
				return flows.Outcome{Choice: "continue"}
			},
		},
		WithHeaderBodies: map[string]flows.HeaderBodyHook{
			finish: func(_ *http.Request, s flows.State, _ flows.Inputs) (flows.HeaderBody, error) {
				data, err := json.Marshal(map[string]any{"color": s["color"]})
				s["data"] = data
				return flows.HeaderBody{Name: field, Value: s["version"].(string), Body: data}, err
			},
		},
	}
}

func TestTone(t *testing.T) {
	data, err := os.ReadFile("expected.json")
	var rows []struct {
		Phase, Verb, Role, Type, Revision, Body string
		Events                                  []string
		Status                                  int
	}
	if err != nil || json.Unmarshal(data, &rows) != nil || len(rows) != 8 {
		t.Fatal(err, string(data))
	}
	var events []string
	send := flows.Bind(tone, toneHooks(&events))
	for _, want := range rows {
		events = nil
		r := httptest.NewRequest(want.Verb, "/tone", nil)
		r.Header.Set("X-Role", want.Role)
		r.Header.Set("X-Phase", want.Phase)
		w := httptest.NewRecorder()
		send(w, r)
		if w.Code != want.Status || w.Body.String() != want.Body || w.Header().Get("Content-Type") != want.Type ||
			w.Header().Get(field) != want.Revision || !slices.Equal(events, want.Events) {
			t.Fatal(w.Code, w.Body, w.Header(), events, want)
		}
	}
}

func TestHeaderFailures(t *testing.T) {
	var events []string
	h := toneHooks(&events)
	reject := func(started bool) {
		t.Helper()
		events = nil
		w := httptest.NewRecorder()
		flows.Bind(tone, h).ServeHTTP(w, httptest.NewRequest("GET", "/tone", nil))
		if w.Code != 501 || len(w.Header()) != 0 || w.Body.Len() != 0 || (len(events) != 0) != started {
			t.Fatal(w.Code, w.Body, w.Header(), events)
		}
	}
	h.Steps[finish] = h.Steps["controller.rb:4:5"]
	reject(false)
	delete(h.WithHeaderBodies, finish)
	reject(false)
	delete(h.Steps, finish)
	h.WithBodies = map[string]flows.BodyHook{finish: func(*http.Request, flows.State, flows.Inputs) ([]byte, error) {
		return []byte("{}"), nil
	}}
	reject(false)
	h.WithBodies = nil
	reject(false)
	var value flows.HeaderBody
	var err error
	h.WithHeaderBodies[finish] = func(*http.Request, flows.State, flows.Inputs) (flows.HeaderBody, error) { return value, err }
	value = flows.HeaderBody{Name: field, Body: []byte("{}")}
	for _, value.Value = range []string{"", " lead", "end ", "\r\n", "a\tb", "é", "a\x7f"} {
		reject(true)
	}
	value.Name, value.Value = "X-Unchecked", "v2"
	reject(true)
	value.Name, value.Body = field, []byte("{")
	reject(true)
	value.Body, err = []byte("{}"), errors.New("cannot render")
	reject(true)
}
