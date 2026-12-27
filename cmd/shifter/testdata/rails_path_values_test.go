package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	"example.invalid/translated/parts/flows"
	"example.invalid/translated/parts/params"
	"example.invalid/translated/shifted"
)

func TestInputPrecedence(t *testing.T) {
	const id, note = "controller.rb:4:10", "controller.rb:4:23"
	raw, err := os.ReadFile("expected.json")
	var rows []struct {
		Path, Body string
		Events     []any
		Status     int
	}
	if err != nil || json.Unmarshal(raw, &rows) != nil || len(rows) != 12 {
		t.Fatal(err, string(raw))
	}
	for _, row := range rows {
		var events []any
		h := flows.Hooks{
			Around: func(_ *http.Request, _ flows.State, next func() http.HandlerFunc) http.HandlerFunc {
				return next()
			},
			WithInputs: map[string]flows.InputHook{
				"controller.rb:4:5": func(_ *http.Request, _ flows.State, in flows.Inputs) flows.Outcome {
					if _, ok := in.PathValue(note); ok {
						t.Fatal("read a filter site as a path")
					}
					if _, err := in.Filter(id, []byte(row.Body)); !errors.Is(err, params.ErrUnknown) {
						t.Fatal("applied a path site as a filter", err)
					}
					key, ok := in.PathValue(id)
					if !ok {
						return flows.Outcome{Stop: func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(400) }}
					}
					filtered, err := in.Filter(note, []byte(row.Body))
					if err != nil {
						t.Fatal(err)
					}
					events = append(events, key, filtered)
					return flows.Outcome{Choice: "continue"}
				},
			},
		}
		handler, err := shifted.Bind(func(r shifted.Route) (http.Handler, error) {
			return flows.Bind(flows.Binding{r.Method, r.Path, strings.TrimPrefix(r.Target, "manual:")}, h), nil
		})
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("POST", row.Path, nil))
		if w.Code != row.Status || !reflect.DeepEqual(events, row.Events) {
			t.Fatalf("got %d %v want %+v", w.Code, events, row)
		}
		// Bypassing the router must not fall back to a query or JSON value.
		w = httptest.NewRecorder()
		fn := flows.Bind(flows.Binding{"POST", "/notes/:id", "notes#create"}, h)
		fn(w, httptest.NewRequest("POST", row.Path, strings.NewReader(row.Body)))
		if w.Code != 400 {
			t.Fatal("accepted an unset path value", w.Code)
		}
	}
}
