// Package negotiation selects a Rails request format before an action runs.
// Review any MIME registrations, overrides and middleware before enabling it.
package negotiation

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Select returns the preferences in order, "*/*" for the first declared
// branch, or nil for a request that needs custom handling. The original
// router supplies the extension or default. The action still owns the body.
func Select(r *http.Request) []string {
	if name := r.PathValue("format"); name != "" {
		return supported(name)
	}
	query, ok := formFormat(r.URL.RawQuery)
	if !ok {
		return nil
	}
	if query != "" {
		return supported(query)
	}
	name, ok := bodyFormat(r)
	if !ok {
		return nil
	}
	if name != "" {
		return supported(name)
	}
	if len(r.Header.Values("Accept")) > 1 || len(r.Header.Values("X-Requested-With")) != 0 {
		return nil
	}
	return preferences(r.Header.Get("Accept"), r.URL.EscapedPath())
}

func supported(value string) []string {
	switch value {
	case "txt":
		return []string{"text"}
	case "yml":
		return []string{"yaml"}
	case "html", "json", "text", "turbo_stream", "yaml":
		return []string{value}
	}
	return nil
}

var trailingExtension = regexp.MustCompile(`\.(\w+)$`)

// Rails can infer the format from the original path even if a route
// deliberately captures the suffix as part of a wildcard.
func pathDefault(path string) []string {
	if match := trailingExtension.FindStringSubmatch(path); match != nil {
		return supported(match[1])
	}
	return []string{"html"}
}

func preferences(accept, path string) []string {
	if strings.TrimSpace(accept) == "" {
		return pathDefault(path)
	}
	if accept == "*/*" {
		return []string{"*/*"}
	}
	// Rails ignores a browser list with a comma next to the wildcard
	// for non-XHR requests, even when JSON appears first.
	parts := strings.Split(accept, ",")
	for i, part := range parts {
		media := strings.TrimSpace(part)
		if len(parts) > 1 && (media == "*/*" || (i > 0 && strings.HasPrefix(media, "*/*;"))) {
			return pathDefault(path)
		}
	}
	names := make([]string, 0, len(parts))
	for _, part := range parts {
		var name string
		switch strings.TrimSpace(part) {
		case "text/html", "application/xhtml+xml":
			name = "html"
		case "application/json":
			name = "json"
		case "text/plain":
			name = "text"
		case "text/vnd.turbo-stream.html":
			name = "turbo_stream"
		case "application/x-yaml", "text/yaml":
			name = "yaml"
		default:
			return nil
		}
		names = append(names, name)
	}
	return names
}

func formFormat(raw string) (string, bool) {
	values, err := url.ParseQuery(raw)
	if err != nil {
		return "", false
	}
	for key := range values {
		if strings.HasPrefix(key, "format[") || strings.HasPrefix(key, "[") {
			return "", false
		}
	}
	v, exists := values["format"]
	if !exists {
		return "", true
	}
	if len(v) != 1 || v[0] == "" {
		return "", false
	}
	return v[0], true
}

type replay struct {
	io.Reader
	io.Closer
}

// Read at most 1 MiB and one sentinel byte. Keep both the buffered prefix
// and unread suffix, and pass Close through to the original reader.
func bodyFormat(r *http.Request) (string, bool) {
	if r.Form != nil || r.PostForm != nil {
		return "", false
	}
	if r.Body == nil || r.Body == http.NoBody {
		return "", r.ContentLength == 0 && len(r.TransferEncoding) == 0
	}
	const limit = 1 << 20
	if r.ContentLength > limit || len(r.Header.Values("Content-Type")) != 1 || len(r.Header.Values("Content-Encoding")) != 0 {
		return "", false
	}
	media, opts, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || (media != "application/json" && media != "application/x-www-form-urlencoded") {
		return "", false
	}
	for key, value := range opts {
		if key != "charset" || !strings.EqualFold(value, "utf-8") {
			return "", false
		}
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	r.Body = replay{io.MultiReader(bytes.NewReader(raw), r.Body), r.Body}
	if err != nil || len(raw) > limit || (r.ContentLength >= 0 && int64(len(raw)) != r.ContentLength) || !utf8.Valid(raw) {
		return "", false
	}
	if media == "application/x-www-form-urlencoded" {
		return formFormat(string(raw))
	}
	return jsonFormat(raw)
}

func jsonFormat(raw []byte) (string, bool) {
	if !json.Valid(raw) {
		return "", false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if start, err := dec.Token(); err != nil || start != json.Delim('{') {
		return "", false
	}
	var name string
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return "", false
		}
		var value json.RawMessage
		if dec.Decode(&value) != nil {
			return "", false
		}
		if key == "format" {
			if name != "" || json.Unmarshal(value, &name) != nil || name == "" {
				return "", false
			}
		}
	}
	return name, true
}
