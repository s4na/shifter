package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"example.invalid/translated/parts/flows"
)

const show, text, checked = "controller.rb:4:5", "controller.rb:7:5", "controller.rb:10:5"

func TestBodies(t *testing.T) {
	data, err := os.ReadFile("expected.json")
	var rows []struct {
		Action, Verb, Role, Path, Type, Body, Data string
		Status                                     int
	}
	if err != nil || json.Unmarshal(data, &rows) != nil || len(rows) != 26 {
		t.Fatal(err, string(data))
	}
	for _, want := range rows {
		key, site := show, "controller.rb:4:24"
		if want.Action == "text" {
			key, site = text, "controller.rb:7:19"
		} else if want.Action == "checked" {
			key, site = checked, "controller.rb:10:18"
		}
		called := false
		hooks := flows.Hooks{
			Around: func(r *http.Request, _ flows.State, next func() http.HandlerFunc) http.HandlerFunc {
				if r.Header.Get("X-Role") != "member" {
					return func(w http.ResponseWriter, _ *http.Request) {
						w.Header().Set("Content-Type", "text/html")
						w.WriteHeader(403)
					}
				}
				return next()
			},
			WithBodies: map[string]flows.BodyHook{
				key: func(r *http.Request, _ flows.State, in flows.Inputs) ([]byte, error) {
					called = true
					if key == checked {
						data, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, 256))
						if err != nil {
							return nil, err
						}
						value, err := in.Filter(site, data)
						if err != nil {
							return nil, err
						}
						return json.Marshal(value)
					}
					id, ok := in.PathValue(site)
					if !ok {
						t.Fatal("missing path value")
					}
					if key == text {
						return []byte(id), nil
					}
					return json.Marshal(map[string]string{"id": id})
				},
			},
		}
		route := flows.Binding{"GET", "/" + want.Action + "/:id", "notes#" + want.Action}
		r := httptest.NewRequest(want.Verb, want.Path, strings.NewReader(want.Data))
		r.Header.Set("X-Role", want.Role)
		if key == checked {
			route = flows.Binding{"POST", "/checked", "notes#checked"}
			r.Header.Set("Content-Type", "application/json")
		} else {
			r.SetPathValue("id", strings.TrimPrefix(r.URL.Path, "/"+want.Action+"/"))
		}
		w := httptest.NewRecorder()
		flows.Bind(route, hooks).ServeHTTP(w, r)
		if w.Code != want.Status || w.Body.String() != want.Body || w.Header().Get("Content-Type") != want.Type ||
			called != (want.Role == "member") {
			t.Fatal(w.Code, w.Body, w.Header(), called, want)
		}
	}
}

func TestBodyFailures(t *testing.T) {
	route := flows.Binding{"GET", "/show/:id", "notes#show"}
	var entered bool
	var body []byte
	var err error
	supply := func(*http.Request, flows.State, flows.Inputs) ([]byte, error) { return body, err }
	hooks := flows.Hooks{
		Around: func(_ *http.Request, _ flows.State, next func() http.HandlerFunc) http.HandlerFunc {
			entered = true
			return next()
		},
		WithBodies: map[string]flows.BodyHook{},
	}
	check := func(started bool) {
		t.Helper()
		entered = false
		w := httptest.NewRecorder()
		flows.Bind(route, hooks).ServeHTTP(w, httptest.NewRequest("GET", "/show/7", nil))
		if w.Code != 501 || w.Body.Len() != 0 || entered != started {
			t.Fatal(w.Code, w.Body, entered)
		}
	}
	check(false)
	hooks.WithBodies[show] = nil
	check(false)
	hooks.WithBodies[show] = supply
	hooks.WithBodies[text] = supply
	check(false)
	delete(hooks.WithBodies, text)
	hooks.Steps = map[string]flows.Hook{show: nil}
	check(false)
	hooks.Steps = nil
	hooks.WithInputs = map[string]flows.InputHook{show: nil}
	check(false)
	hooks.WithInputs = nil
	for _, body = range [][]byte{nil, []byte(""), []byte("invalid"), {'"', 255, '"'}} {
		check(true)
	}
	body, err = []byte("{}"), errors.New("serialization failed")
	check(true)
	route = flows.Binding{"GET", "/text/:id", "notes#text"}
	hooks.WithBodies = map[string]flows.BodyHook{text: supply}
	body, err = []byte{255}, nil
	check(true)
	body = []byte("")
	w := httptest.NewRecorder()
	flows.Bind(route, hooks).ServeHTTP(w, httptest.NewRequest("GET", "/text/7", nil))
	if w.Code != 201 || w.Body.Len() != 0 {
		t.Fatal("empty text failed", w.Code)
	}
}
