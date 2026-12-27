package main

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"

	"example.invalid/translated/parts/flows"
	"example.invalid/translated/parts/responses"
)

const success, retry = "controller.rb:5:7", "controller.rb:7:7"

func TestFlash(t *testing.T) {
	data, err := os.ReadFile("expected.json")
	var rows []struct {
		Role, Verb, OK, Location, Type, Body string
		Status                               int
		Message                              map[string]string
	}
	if err != nil || json.Unmarshal(data, &rows) != nil || len(rows) != 8 {
		t.Fatal(err, string(data))
	}
	// One isolated session per test request. Production storage belongs
	// to the application and must also expire consumed messages.
	var stored map[string]string
	var entered bool
	var failure error
	save := func(_ *http.Request, s flows.State, value responses.Flash) error {
		if s["authorized"] != true || stored != nil {
			t.Fatal("saved too early or twice")
		}
		if failure != nil {
			return failure
		}
		stored = map[string]string{value.Kind: value.Message}
		return nil
	}
	host := "http://127.0.0.1"
	origin := func(*http.Request, flows.State) flows.Outcome { return flows.Outcome{Choice: host} }
	hooks := flows.Hooks{
		Around: func(r *http.Request, s flows.State, next func() http.HandlerFunc) http.HandlerFunc {
			entered = true
			if r.Header.Get("X-Role") != "member" {
				return func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "text/html")
					w.WriteHeader(403)
				}
			}
			s["authorized"] = true
			return next()
		},
		Steps: map[string]flows.Hook{
			"controller.rb:4:8": func(r *http.Request, _ flows.State) flows.Outcome {
				return flows.Outcome{Choice: strconv.FormatBool(r.URL.Query().Get("ok") == "yes")}
			},
			"controller.rb:7:34": func(*http.Request, flows.State) flows.Outcome {
				return flows.Outcome{Choice: "A7"}
			},
			success: origin,
			retry:   origin,
		},
		WithFlash: map[string]flows.FlashHook{success + ":flash": save, retry + ":flash": save},
	}
	invoke := func(role, verb, ok string) *httptest.ResponseRecorder {
		entered, stored = false, nil
		req := httptest.NewRequest(verb, "/save?ok="+ok, nil)
		req.Header.Set("X-Role", role)
		w := httptest.NewRecorder()
		flows.Bind(flows.Binding{"GET", "/save", "notes#save"}, hooks).ServeHTTP(w, req)
		return w
	}
	for _, want := range rows {
		w := invoke(want.Role, want.Verb, want.OK)
		if w.Code != want.Status || w.Body.String() != want.Body || w.Header().Get("Location") != want.Location ||
			w.Header().Get("Content-Type") != want.Type || !maps.Equal(stored, want.Message) {
			t.Fatal(w.Code, w.Header(), w.Body, stored, want)
		}
	}
	reject := func(started bool) {
		t.Helper()
		w := invoke("member", "GET", "yes")
		if w.Code != 501 || w.Header().Get("Location") != "" || entered != started || stored != nil {
			t.Fatal(w.Code, w.Header(), entered, stored)
		}
	}
	if _, err := responses.Handler(success, responses.Options{Origin: host}); err == nil {
		t.Fatal("created a redirect without saving its message")
	}
	failure = errors.New("store failed")
	reject(true)
	failure = nil
	host = "invalid"
	reject(true)
	host = "http://127.0.0.1"
	hooks.WithFlash["wrong"] = save
	reject(false)
	delete(hooks.WithFlash, "wrong")
	hooks.Steps[success+":flash"] = origin
	reject(false)
	delete(hooks.Steps, success+":flash")
	delete(hooks.WithFlash, retry+":flash")
	reject(false)
}
