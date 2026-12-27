// Package routes defines the shared route contract and portable path grammar.
package routes

import (
	"fmt"
	"io/fs"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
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
	RailsFormat   = "rails"
	RailsNoFormat = "rails-no-format"
	GoSegment     = "go"
)

// Route identifies a dispatch target, not a translation of its implementation.
// Path uses :name for one segment, *name for a trailing catch-all.
type Route struct {
	Method     string             `json:"method"`
	Path       string             `json:"path"`
	Target     string             `json:"target"`
	Action     string             `json:"action,omitempty"`
	File       string             `json:"file"`
	Line       int                `json:"line"`
	Defaults   map[string]Default `json:"defaults,omitempty"`
	PathStyle  string             `json:"path_style,omitempty"`
	Extension  string             `json:"extension,omitempty"`
	Extensions []string           `json:"extensions,omitempty"`
	EmptyTail  bool               `json:"empty_tail,omitempty"`
	Digits     []string           `json:"digits,omitempty"`
}

type Issue struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

type Report struct {
	Production bool    `json:"production,omitempty"`
	Routes     []Route `json:"routes"`
	Issues     []Issue `json:"issues"`
}

// Registry keeps outbound Rails helpers out of the inbound router manifest.
// Only partial application plans need them, never router round trips.
type Registry struct {
	Rack map[string]RackReply `json:"rack,omitempty"`
	Report
	NamedPaths map[string]string `json:"named_paths,omitempty"`
}

// RackReply retains a fixed response independently of the routing table.
type RackReply struct {
	Status      int    `json:"status"`
	ContentType string `json:"content_type"`
	Body        string `json:"body"`
}

var (
	extensionName = regexp.MustCompile("^[A-Za-z0-9_]+$")
	defaultName   = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_]*$")
	verb          = regexp.MustCompile("^(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)$")
	literal       = regexp.MustCompile("^[a-zA-Z0-9_.~-]+$")
	prefix        = regexp.MustCompile("^[a-zA-Z0-9_~@-]+$")
	variable      = regexp.MustCompile("^[:*][a-zA-Z_][a-zA-Z0-9_]*$")
)

// Portable checks the common grammar before handing paths to a second router. In
// particular, a literal in Go must not become a Rails optional segment.
func (r Route) Portable() bool {
	if !verb.MatchString(r.Method) || !strings.HasPrefix(r.Path, "/") || r.Target == "" {
		return false
	}
	if r.Extension != "" && (r.PathStyle != RailsFormat || !extensionName.MatchString(r.Extension)) {
		return false
	}
	if r.Extensions != nil {
		if r.PathStyle != RailsFormat || r.Extension != "" || len(r.Extensions) < 2 || len(r.Extensions) > 16 {
			return false
		}
		seen := map[string]bool{}
		for _, name := range r.Extensions {
			if seen[name] || len(name) > 64 || !extensionName.MatchString(name) {
				return false
			}
			seen[name] = true
		}
	}
	switch r.PathStyle {
	case "", RailsFormat, RailsNoFormat, GoSegment:
	default:
		return false
	}
	if r.EmptyTail && (r.PathStyle != GoSegment || !strings.HasPrefix(r.Path, "/*") ||
		len(r.Defaults) != 0 || r.Path == "/*controller" || r.Path == "/*action") {
		return false
	}
	if !r.validDigits() {
		return false
	}
	if r.Path == "/" {
		return r.PathStyle != RailsFormat
	}
	rails := r.PathStyle == RailsFormat || r.PathStyle == RailsNoFormat
	seen := map[string]bool{"format": r.PathStyle == RailsFormat, "controller": rails, "action": rails}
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

// Numeric requirements apply to whole dynamic Rails segments only.
// Never accept arbitrary patterns or silently ignore a stale constraint.
func (r Route) validDigits() bool {
	if r.Digits == nil {
		return true
	}
	if len(r.Digits) == 0 || r.PathStyle != RailsFormat && r.PathStyle != RailsNoFormat {
		return false
	}
	names := map[string]bool{}
	for part := range strings.SplitSeq(r.Path, "/") {
		if strings.HasPrefix(part, ":") {
			names[part[1:]] = true
		}
	}
	for _, key := range r.Digits {
		if !names[key] || key == "format" {
			return false
		}
		delete(names, key)
	}
	return true
}

// ValidText accepts nonempty UTF-8 text without control characters.
func ValidText(s string) bool {
	return strings.TrimSpace(s) != "" && utf8.ValidString(s) && strings.IndexFunc(s, unicode.IsControl) < 0
}

func validLocation(file string, line int) bool {
	return line > 0 && ValidText(file) && fs.ValidPath(file) && !strings.ContainsAny(file, "\\:") &&
		(file == "config/routes.rb" || !strings.Contains(file, "/") && strings.HasSuffix(file, ".go"))
}

// Validate checks the route grammar, defaults and source locations before generation.
func (report Report) Validate() error {
	for _, r := range report.Routes {
		if !r.Portable() || !ValidText(r.Target) || r.Action != "" && !ValidText(r.Action) || !validLocation(r.File, r.Line) {
			return fmt.Errorf("ルートまたは宣言位置が不正です")
		}
		for key, d := range r.Defaults {
			if key == "controller" || key == "action" || !defaultName.MatchString(key) ||
				!ValidText(d.Value) || d.Symbol && !defaultName.MatchString(d.Value) {
				return fmt.Errorf("ルートの既定値が不正です")
			}
		}
	}
	for _, issue := range report.Issues {
		if !ValidText(issue.Reason) || !validLocation(issue.File, issue.Line) {
			return fmt.Errorf("未対応箇所の記録が不正です")
		}
	}
	return nil
}
