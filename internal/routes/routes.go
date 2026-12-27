// Package routes reads application route declarations without loading applications.
package routes

import (
	"regexp"
	"strings"
)

// Default keeps the Ruby value type for a return trip. Go path parameters
// expose the string representation of both strings and symbols.
type Default struct {
	Value  string `json:"value"`
	Symbol bool   `json:"symbol,omitempty"`
}

// Keep path semantics with the registration across round trips. Older
// manifests omit the field and must regenerate exactly their original code.
const (
	railsFormat   = "rails"
	railsNoFormat = "rails-no-format"
	goSegment     = "go"
)

// Route identifies a dispatch target, not a translation of its implementation.
// Path uses :name for one segment, *name for a trailing catch-all.
type Route struct {
	Method    string             `json:"method"`
	Path      string             `json:"path"`
	Target    string             `json:"target"`
	Action    string             `json:"action,omitempty"`
	File      string             `json:"file"`
	Line      int                `json:"line"`
	Defaults  map[string]Default `json:"defaults,omitempty"`
	PathStyle string             `json:"path_style,omitempty"`
	Extension string             `json:"extension,omitempty"`
}

type Issue struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

type Report struct {
	Routes []Route `json:"routes"`
	Issues []Issue `json:"issues"`
}

var (
	extensionName = regexp.MustCompile("^[A-Za-z0-9_]+$")
	defaultName   = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_]*$")
	verb          = regexp.MustCompile("^(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)$")
	literal       = regexp.MustCompile("^[a-zA-Z0-9_.~-]+$")
	prefix        = regexp.MustCompile("^[a-zA-Z0-9_~@-]+$")
	variable      = regexp.MustCompile("^[:*][a-zA-Z_][a-zA-Z0-9_]*$")
)

// Check the common grammar before handing paths to a second router. In
// particular, a literal in Go must not become a Rails optional segment.
func portable(r Route) bool {
	if !verb.MatchString(r.Method) || !strings.HasPrefix(r.Path, "/") || r.Target == "" {
		return false
	}
	if r.Extension != "" && (r.PathStyle != railsFormat || !extensionName.MatchString(r.Extension)) {
		return false
	}
	switch r.PathStyle {
	case "", railsFormat, railsNoFormat, goSegment:
	default:
		return false
	}
	if r.Path == "/" {
		return r.PathStyle != railsFormat
	}
	rails := r.PathStyle == railsFormat || r.PathStyle == railsNoFormat
	seen := map[string]bool{"format": r.PathStyle == railsFormat, "controller": rails, "action": rails}
	parts := strings.Split(r.Path[1:], "/")
	for i, part := range parts {
		if literal.MatchString(part) && part != "." && part != ".." {
			continue
		}
		if p, key, found := strings.Cut(part, ":"); found && p != "" && rails && prefix.MatchString(p) {
			part = ":" + key
		}
		if !variable.MatchString(part) || part[0] == '*' && i != len(parts)-1 || seen[part[1:]] {
			return false
		}
		seen[part[1:]] = true
	}
	return true
}
