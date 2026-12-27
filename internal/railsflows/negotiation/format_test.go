package negotiation

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestQueryAndHeaderBoundaries(t *testing.T) {
	for _, tc := range []struct {
		query  string
		accept []string
		want   string
	}{
		{"", nil, "html"},
		{"", []string{"*/*"}, "*/*"},
		{"", []string{"text/vnd.turbo-stream.html"}, "turbo_stream"},
		{"", []string{"application/x-yaml"}, "yaml"},
		{"?format=text", []string{"application/json"}, "text"},
		{"?format=json&format=text", nil, ""},
		{"?format%5B%5D=json", nil, ""},
		{"?format=", nil, ""},
		{"?format=raw", nil, ""},
		{"?format=%FF", nil, ""},
		{"", []string{"text/html", "application/json"}, ""},
		{"", []string{"text/html,application/json"}, "html,json"},
		{"", []string{"text/vnd.turbo-stream.html, text/html, application/xhtml+xml"}, "turbo_stream,html,html"},
		{"", []string{"application/json, */*;q=0.8"}, "html"},
		{"", []string{"application/json,application/xml"}, ""},
		{"", []string{"application/json;q=0"}, ""},
	} {
		r := httptest.NewRequest("GET", "/"+tc.query, nil)
		r.Header["Accept"] = tc.accept
		if got := strings.Join(Select(r), ","); got != tc.want {
			t.Errorf("query %q Accept %v got %q", tc.query, tc.accept, got)
		}
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-Requested-With", "XMLHttpRequest")
	if Select(r) != nil {
		t.Fatal("guessed XHR default")
	}
	r.SetPathValue("format", "html")
	if strings.Join(Select(r), ",") != "html" {
		t.Fatal("lost route default")
	}
}

func TestUncapturedExtensionUsesEscapedPath(t *testing.T) {
	for _, tc := range []struct{ path, accept, want string }{
		{"sample.json", "", "json"},
		{"sample%2Ejson", "", "html"},
		{"sample.json", "application/json, */*;q=0.3", "json"},
		{"sample.json", "text/plain", "text"},
		{"sample.json", "*/*", "*/*"},
		{"sample.json?format=html", "text/plain", "html"},
		{"sample.json/next", "", "html"},
		{"sample.txt", "", "text"},
		{"sample.xml", "", ""},
	} {
		r := httptest.NewRequest("GET", "/bundle/"+tc.path, nil)
		if tc.accept != "" {
			r.Header.Set("Accept", tc.accept)
		}
		if got := strings.Join(Select(r), ","); got != tc.want {
			t.Errorf("%s Accept %q got %q, want %q", tc.path, tc.accept, got, tc.want)
		}
	}
}

type trackedBody struct {
	io.Reader
	closed bool
}

func (b *trackedBody) Close() error { b.closed = true; return nil }

func TestFormatReadsBoundedBodyAndReplaysBytes(t *testing.T) {
	for _, tc := range []struct {
		kind, raw, want string
	}{
		{"application/json; charset=UTF-8", `{"format":"json","code":1}`, "json"},
		{"application/json", `{"record":{"format":"json"}}`, "html"},
		{"application/json", `{"format":"json","for\u006dat":"text"}`, ""},
		{"application/json", `{"format":["json"]}`, ""},
		{"application/json", `{"format":null}`, ""},
		{"application/json", `{"format":"json"}{} `, ""},
		{"application/json", strings.Repeat(" ", (1<<20)+1) + "{}", ""},
		{"application/x-www-form-urlencoded", "format=json&item[id]=5", "json"},
		{"application/x-www-form-urlencoded", "format=json&format=text", ""},
		{"application/x-www-form-urlencoded", "format[]=json", ""},
		{"multipart/form-data", "format=json", ""},
	} {
		body := &trackedBody{Reader: strings.NewReader(tc.raw)}
		r := httptest.NewRequest(http.MethodPost, "/", body)
		r.Header.Set("Content-Type", tc.kind)
		if got := strings.Join(Select(r), ","); got != tc.want {
			t.Fatalf("type %q got %q want %q", tc.kind, got, tc.want)
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil || string(raw) != tc.raw || body.closed {
			t.Fatal("body changed or closed")
		}
		if err := r.Body.Close(); err != nil || !body.closed {
			t.Fatal("lost original close")
		}
	}
}
