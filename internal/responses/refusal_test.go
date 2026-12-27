package responses

import (
	"strings"
	"testing"
)

func TestOnlyARefusalMayUseTheWriterBeforeSuccess(t *testing.T) {
	const src = `package web
import "net/http"
func headerValue(w http.ResponseWriter) string {w.WriteHeader(409);return "yes"}
func allow(w http.ResponseWriter,r *http.Request) bool {CHECK}
func install(m *http.ServeMux){
 m.HandleFunc("GET /draft",func(w http.ResponseWriter,r *http.Request){
  BEFORE
  if !allow(w,r) {return}
  w.WriteHeader(204)
 })
}`
	const guarded = `if r.Header.Get("X-Preview")!="yes"{http.Error(w,"hidden",403);return false};return true`
	for _, tc := range []struct {
		name, check, before string
		eligible            bool
	}{
		{"conditional refusal", guarded, "", true},
		{"final refusal", `if r.Method=="GET"{return true}; w.WriteHeader(401);return false`, "", true},
		{"loop success", `for _,x:=range r.Header.Values("Accept"){if x=="text/plain"{return true}};w.WriteHeader(406);return false`, "", true},
		{"previous write", guarded, `w.WriteHeader(202)`, false},
		{"previous helper", guarded, `configure(w)`, false},
		{"header value", guarded, `w.Header().Set("X-Test",headerValue(w))`, false},
		{"cookie value", guarded, `http.SetCookie(w,&http.Cookie{Name:"test",Value:headerValue(w)})`, false},
		{"both paths", `w.WriteHeader(201);if r.Method=="GET"{return true}; w.WriteHeader(401);return false`, "", false},
		{"success write", `w.WriteHeader(401);return true`, "", false},
		{"shadowed false", `false:=true;w.WriteHeader(401);return false`, "", false},
		{"writer alias", `copy:=w;copy.WriteHeader(400);return true`, "", false},
		{"nested function", `_ = func()bool{w.WriteHeader(400);return false}();return true`, "", false},
		{"conditional return", `w.WriteHeader(400);if r.Method=="POST"{return false};return true`, "", false},
		{"deferred reply", `defer w.WriteHeader(401);return true`, "", false},
		{"named return", `defer func(){ok=true}();w.WriteHeader(401);return false`, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code := strings.NewReplacer("BEFORE", tc.before, "CHECK", tc.check).Replace(src)
			if tc.name == "named return" {
				code = strings.Replace(code, ") bool {", ") (ok bool) {", 1)
			}
			report, err := Go(fixture(t, code))
			if err != nil || len(report.Issues) == 0 {
				t.Fatal(err, report)
			}
			if tc.eligible {
				if len(report.Responses) != 1 || report.Responses[0].Status != 204 {
					t.Fatal(report)
				}
				if _, err := Generate(report, false); err == nil {
					t.Fatal("refusal still needs a hook")
				}
			} else if len(report.Responses) != 0 {
				t.Fatal(report)
			}
		})
	}
}

func TestAnEarlyReturnDoesNotClearExistingHeaders(t *testing.T) {
	root := fixture(t, `package web
import "net/http"
func check(w http.ResponseWriter,r *http.Request)bool{
 if r.Method=="POST"{w.WriteHeader(405);return false}
 return true
}
func install(m *http.ServeMux){
 m.HandleFunc("GET /draft",func(w http.ResponseWriter,r *http.Request){
  w.Header().Set("X-Preview","yes")
  w.Header().Set("Content-Type","text/csv")
  if !check(w,r){return}
  w.Write([]byte("a,b"))
 })
}`)
	r, err := Go(root)
	if err != nil || len(r.Responses) != 1 || r.Responses[0].ContentType != "text/csv" {
		t.Fatal(err, r)
	}
	found := false
	for _, issue := range r.Issues {
		if issue.Line == r.Responses[0].Line {
			found = true
		}
	}
	if !found {
		t.Fatal("missing diagnostic for manual header")
	}
}
