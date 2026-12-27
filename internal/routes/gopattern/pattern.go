// Package gopattern normalizes Go route patterns and checks their order.
package gopattern

import "strings"

// Pattern represents a method and path without binding it to a handler.
type Pattern struct {
	Method string
	Path   string
}

// Parse translates Go wildcard notation to the path syntax used in reports.
// The caller checks the result against the destination's supported grammar.
// A zero Pattern marks an unsupported registration, such as a subtree root.
func Parse(pattern string) Pattern {
	i := strings.IndexAny(pattern, " \t")
	if i == -1 {
		return Pattern{}
	}
	method, path := pattern[:i], strings.TrimLeft(pattern[i:], " \t")
	if path == "/{$}" {
		return Pattern{method, "/"}
	}
	if path == "/" || strings.ContainsAny(path, ":*") {
		return Pattern{}
	}
	parts := strings.Split(path, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") {
			key := part[1 : len(part)-1]
			if name, tail := strings.CutSuffix(key, "..."); tail {
				parts[i] = "*" + name
			} else {
				parts[i] = ":" + key
			}
		}
	}
	return Pattern{method, strings.Join(parts, "/")}
}

// MayShadow reports whether registration order could mask a more specific
// later pattern, or the two could conflict under ServeMux specificity rules.
// Both patterns must already be normalized to use :key and a trailing *key.
func (a Pattern) MayShadow(b Pattern) bool {
	if !strings.HasPrefix(a.Path, "/") || !strings.HasPrefix(b.Path, "/") {
		return false
	}
	if a.Method != b.Method && !(a.Method == "GET" && b.Method == "HEAD") {
		return false
	}
	x, y := a.Path[1:], b.Path[1:]
	first, second := false, a.Method != b.Method
	for {
		u, restX, moreX := strings.Cut(x, "/")
		v, restY, moreY := strings.Cut(y, "/")
		if strings.HasPrefix(u, "*") {
			return true
		}
		if strings.HasPrefix(v, "*") {
			return second
		}
		if (u == "") != (v == "") {
			return false
		}
		left, right := strings.HasPrefix(u, ":"), strings.HasPrefix(v, ":")
		switch {
		case !left && !right && u != v:
			return false
		case left && !right:
			second = true
		case !left && right:
			first = true
		}
		if moreX != moreY {
			return false
		}
		if !moreX {
			return second || !first
		}
		x, y = restX, restY
	}
}
