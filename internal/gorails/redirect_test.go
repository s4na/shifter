package gorails

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const redirectHandlers = `package example
import "net/http"
func routes() http.Handler {
 m := http.NewServeMux()
 m.HandleFunc("GET /sheets/{name}/move", move)
 m.HandleFunc("POST /sheets/{name}/move", move)
 return m
}
func move(w http.ResponseWriter, r *http.Request) {
 w.Header().Set("Location", "/before")
 w.Header().Set("X-Ink", "green")
 if r.Header.Get("X-Type") != "" {
  w.Header().Set("Content-Type", r.Header.Get("X-Type"))
 }
 if r.Header.Get("X-Type") == "text/plain" { w.WriteHeader(202) }
 code := http.StatusFound
 mode := r.Header.Get("X-Mode")
 if mode == "301" { code = http.StatusMovedPermanently }
 if mode == "303" { code = http.StatusSeeOther }
 if mode == "307" { code = http.StatusTemporaryRedirect }
 if mode == "308" { code = http.StatusPermanentRedirect }
 if mode == "200" { code = http.StatusOK }
 http.Redirect(w, r, r.Header.Get("X-Target"), code)
}`

const redirectRack = `
client = Rack::MockRequest.new(Rails.application)
replies = JSON.parse(STDIN.read).map do |tc|
  method, path, target, code, type = tc.fetch_values("Method", "Path", "Target", "Code", "Type")
  res = client.request(method, path, "HTTP_HOST" => "localhost", "HTTP_X_TARGET" => target,
                       "HTTP_X_MODE" => code.to_s, "HTTP_X_TYPE" => type)
  {code: res.status, location: res["Location"], type: res["Content-Type"], ink: res["X-Ink"],
   body: res.body.dup.force_encoding("UTF-8")}
end
puts JSON.generate(replies)
`

func TestHTTPRedirect(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "routes.go"), []byte(redirectHandlers), 0600); err != nil {
		t.Fatal(err)
	}
	const path = "/sheets/a%2Fb/move"
	type request struct {
		Method, Path, Target string
		Code                 int
		Type                 string
	}
	cases := []request{
		{"GET", path, "next?name=雪&x=<\"'>#end", 302, ""},
		{"HEAD", path, "../ink//./new/", 307, ""},
		{"POST", path, "/one/../two/?n=1&x=2#tail", 303, ""},
		{"GET", path, "../../../../blue/%2F/#end", 301, ""},
		{"GET", path, "?a=one/../two#end", 303, ""},
		{"GET", path, "#anchor", 307, ""},
		{"GET", path, "https://example.test:8443/a/../b?q=1&b=2", 308, ""},
		{"GET", path, "http://example.test", 302, "application/json"},
		{"GET", path, "", 302, ""},
		{"GET", path, "/late", 302, "text/plain"},
	}
	// The generated application must reject unsupported destinations and
	// status codes without returning a partially populated redirect.
	valid := len(cases)
	for _, target := range []string{"//example.test", "https://user@example.test", "https://example.test:65536/", "file:/note", "/bad%2", "/bad\r\nName:yes", "/bad\\path"} {
		cases = append(cases, request{"GET", path, target, 302, ""})
	}
	cases = append(cases, request{"GET", path, "/wrong", 200, ""})
	input, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "ruby", "-rrack/mock", "-r./config/environment", "-e", redirectRack)
	cmd.Dir, cmd.Stdin = generatedAPI(t, root), bytes.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("Rails: %v\n%s", err, &stderr)
	}
	type reply struct {
		Code                      int
		Location, Type, Ink, Body string
	}
	var got []reply
	if err := json.Unmarshal(out, &got); err != nil || len(got) != len(cases) {
		t.Fatalf("replies: %v\n%s", err, out)
	}
	for i, tc := range cases {
		want := reply{Code: 500}
		if i < valid {
			r := httptest.NewRequest(tc.Method, tc.Path, nil)
			w := httptest.NewRecorder()
			w.Header().Set("Location", "/before")
			w.Header().Set("X-Ink", "green")
			if tc.Type != "" {
				w.Header().Set("Content-Type", tc.Type)
			}
			if tc.Type == "text/plain" {
				w.WriteHeader(202)
			}
			http.Redirect(w, r, tc.Target, tc.Code)
			h := w.Result().Header
			want = reply{w.Code, h.Get("Location"), h.Get("Content-Type"), h.Get("X-Ink"), w.Body.String()}
		}
		if i < valid && got[i].Body != want.Body {
			t.Errorf("redirect case %d: body differs from net/http", i)
			t.Logf("got %q, want %q", got[i].Body, want.Body)
		} else if got[i] != want {
			t.Errorf("redirect case %d: got %+v, want %+v", i, got[i], want)
		}
	}
}
