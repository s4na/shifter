// Package routes reads application route declarations without loading applications.
package routes

import (
	"regexp"
	"strings"
)

// Route identifies a dispatch target, not a translation of its implementation.
// Path uses :name for one segment, *name for a trailing catch-all.
type Route struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Target string `json:"target"`
	File   string `json:"file"`
	Line   int    `json:"line"`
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
	verb     = regexp.MustCompile("^(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)$")
	literal  = regexp.MustCompile("^[a-zA-Z0-9_.~-]+$")
	variable = regexp.MustCompile("^[:*][a-zA-Z_][a-zA-Z0-9_]*$")
)

// Check the common grammar before handing paths to a second router. In
// particular, a literal in Go must not become a Rails optional segment.
func portable(r Route) bool {
	if !verb.MatchString(r.Method) || !strings.HasPrefix(r.Path, "/") || r.Target == "" {
		return false
	}
	if r.Path == "/" {
		return true
	}
	seen := map[string]bool{}
	parts := strings.Split(r.Path[1:], "/")
	for i, part := range parts {
		if literal.MatchString(part) && part != "." && part != ".." {
			continue
		}
		if !variable.MatchString(part) || part[0] == '*' && i != len(parts)-1 || seen[part[1:]] {
			return false
		}
		seen[part[1:]] = true
	}
	return true
}
