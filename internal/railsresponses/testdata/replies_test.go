package responses

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"testing"
)

func read(t *testing.T, name string, result any) {
	t.Helper()
	in, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(in, result); err != nil {
		t.Fatal(err)
	}
}

func TestReplies(t *testing.T) {
	var report struct {
		Responses []struct{ Key, Action string }
	}
	read(t, "responses.json", &report)
	keys := map[string]string{}
	for _, item := range report.Responses {
		keys[item.Action] = item.Key
	}
	var rows [][]any
	read(t, "expected.json", &rows)
	if len(rows) != 36 {
		t.Fatal(len(rows))
	}
	formats := map[string]string{"text/html": "html", "application/json": "json", "text/plain": "text"}
	for _, row := range rows {
		action, method, media := row[0].(string), row[1].(string), row[2].(string)
		h, err := Handler(keys[action], Options{HeadFormat: formats[media], Origin: "http://127.0.0.1"})
		if err != nil {
			t.Fatal(action, err)
		}
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, "http://other.example.org/", nil)
		r.Header.Set("Accept", media)
		h.ServeHTTP(w, r)
		if float64(w.Code) != row[3] || w.Header().Get("Content-Type") != row[4] ||
			w.Header().Get("Location") != row[5] || w.Body.String() != row[6] {
			t.Errorf("Rails %v, Go %d %v %q", row, w.Code, w.Header(), w.Body.String())
		}
	}
	for _, key := range []string{"missing", keys["move"], keys["deny"]} {
		if _, err := Handler(key, Options{}); err == nil {
			t.Fatal("accepted missing context", key)
		}
	}
	for _, origin := range []string{"//other.example.org", "https://user@example.org", "https://example.org/app"} {
		if _, err := Handler(keys["move"], Options{Origin: origin}); err == nil {
			t.Fatal("accepted invalid origin", origin)
		}
	}
}
