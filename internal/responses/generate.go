package responses

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

//go:embed responses.rb.txt
var ruby []byte

func valid(r Response) bool {
	if !fs.ValidPath(r.File) || strings.ContainsAny(r.File, "/\\:") || !strings.HasSuffix(r.File, ".go") ||
		strings.IndexFunc(r.File, unicode.IsControl) >= 0 || r.Line <= 0 || r.Column <= 0 || r.Key != key(r) || !utf8.ValidString(r.Value) {
		return false
	}
	if r.ContentType != "" {
		if r.Status == 204 || r.Status == 304 || !utf8.ValidString(r.ContentType) || strings.IndexFunc(r.ContentType, unicode.IsControl) >= 0 {
			return false
		}
		if _, _, err := mime.ParseMediaType(r.ContentType); err != nil {
			return false
		}
	}
	if r.JSONObject != nil {
		if !r.JSONObject.Valid() || r.Value != "" {
			return false
		}
		switch r.Kind {
		case "json_object":
			return r.Status >= 200 && r.Status <= 599 && r.Status != 204 && r.Status != 205 && r.Status != 304
		case "json_body":
			return r.Status == 0 && r.ContentType == ""
		}
		return false
	}
	switch r.Kind {
	case "status":
		return r.Status >= 200 && r.Status <= 599 && r.Value == ""
	case "text":
		return r.Status >= 200 && r.Status <= 599 && r.Status != 204 && r.Status != 205 && r.Status != 304
	case "not_found":
		return r.Status == 404 && r.Value == ""
	case "error":
		return r.Status >= 400 && r.Status <= 599
	case "redirect":
		switch r.Status {
		case 301, 302, 303, 307, 308:
		default:
			return false
		}
		u, err := url.ParseRequestURI(r.Value)
		return err == nil && !u.IsAbs() && u.Host == "" && strings.HasPrefix(r.Value, "/") && !strings.HasPrefix(u.Path, "//") &&
			!strings.ContainsAny(u.Path, "\\") && strings.IndexFunc(u.Path, unicode.IsControl) < 0
	}
	return false
}

// Generate builds a library of explicitly selected responses. The output
// never registers a route or makes decisions about the current request.
func Generate(report Report, partial bool) (map[string][]byte, error) {
	if len(report.Responses) == 0 {
		return nil, fmt.Errorf("変換できる応答がありません")
	}
	if len(report.Issues) != 0 && !partial {
		return nil, fmt.Errorf("未対応の箇所が %d 件あります。出力先を省略して内容を確認してください", len(report.Issues))
	}
	data := map[string]map[string]any{}
	for _, r := range report.Responses {
		if !valid(r) || data[r.Key] != nil {
			return nil, fmt.Errorf("応答の内容または宣言位置が不正です")
		}
		byMethod := map[string]any{}
		if r.JSONObject != nil {
			byMethod["OBJECT"] = r.JSONObject.Chunks()
		}
		if r.Kind != "json_body" {
			for _, method := range []string{"GET", "HEAD", "POST"} {
				byMethod[method] = render(r, method)
			}
		} else if !partial {
			return nil, fmt.Errorf("JSON の本文だけを生成するには --partial が必要です")
		}
		data[r.Key] = byMethod
	}
	payload, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	manifest, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return nil, err
	}
	return map[string][]byte{
		"responses.json": append(manifest, '\n'),
		"responses.rb":   bytes.Replace(ruby, []byte("RESPONSE_DATA"), payload, 1),
	}, nil
}

// Ask the standard library to format trusted primitives using only the
// validated arguments. No input application, request or server is needed.
// Absolute local paths keep redirects independent of the incoming URL.
func render(r Response, method string) []any {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, "/", nil)
	if r.ContentType != "" {
		w.Header().Set("Content-Type", r.ContentType)
	}
	switch r.Kind {
	case "json_object":
		if r.ContentType == "" {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		}
		w.WriteHeader(r.Status)
	case "text":
		if r.ContentType == "" && r.Value != "" {
			w.Header().Set("Content-Type", http.DetectContentType([]byte(r.Value)))
		}
		w.WriteHeader(r.Status)
		w.Write([]byte(r.Value))
	case "status":
		w.WriteHeader(r.Status)
	case "error":
		http.Error(w, r.Value, r.Status)
	case "not_found":
		http.NotFound(w, req)
	case "redirect":
		http.Redirect(w, req, r.Value, r.Status)
	}
	headers := map[string]string{}
	for name, values := range w.Header() {
		headers[strings.ToLower(name)] = values[0]
	}
	body := []string{}
	if method != "HEAD" && w.Body.Len() > 0 {
		body = append(body, w.Body.String())
	}
	return []any{w.Code, headers, body}
}
