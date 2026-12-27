// Package resolution checks partial references, possible output keys and
// transitive helper requirements before a JSON view can be rendered.
package resolution

import (
	"maps"
	"slices"

	"github.com/s4na/shifter/internal/views"
)

// Resolve removes views with missing, recursive or conflicting partials
// and collects the remaining helper and cache requirements.
func Resolve(r *views.Report) {
	type visit uint8
	const (
		visiting visit = iota + 1
		supported
		blocked
	)
	r.Needs = map[string]views.Requirements{}
	seen := map[string]visit{}
	collisions := map[string]bool{}
	keys := keyIndex{}
	var check func(string) bool
	check = func(name string) bool {
		if seen[name] != 0 {
			return seen[name] == supported
		}
		node, ok := r.Views[name]
		if !ok {
			return false
		}
		seen[name] = visiting
		helpers := map[string]bool{}
		var needs views.Requirements
		if !walk(node, func(n views.Node) bool {
			if n.Op == "select_partial" {
				helpers["partial!"] = true
			}
			if n.Op == "helper" {
				helpers[n.Name] = true
			}
			needs.Uncached = needs.Uncached || n.Uncached
			if n.View == "" {
				return true
			}
			if !check(n.View) {
				return false
			}
			child := r.Needs[n.View]
			needs.Uncached = needs.Uncached || child.Uncached
			for _, id := range child.Helpers {
				helpers[id] = true
			}
			return true
		}) {
			seen[name] = blocked
			return false
		}
		if !walk(node, func(n views.Node) bool {
			if n.Op != "merge" {
				return true
			}
			_, ok := keys.outputKeys(n)
			if !ok {
				collisions[name] = true
			}
			return ok
		}) {
			seen[name] = blocked
			return false
		}
		keys[name], _ = keys.outputKeys(node)
		needs.Helpers = slices.Sorted(maps.Keys(helpers))
		r.Needs[name] = needs
		seen[name] = supported
		return true
	}
	for _, name := range r.Names() {
		if !check(name) {
			delete(r.Views, name)
			reason := "missing, unsupported or recursive partial"
			if collisions[name] {
				reason = "overlapping keys or incompatible builder roots"
			}
			r.Issues = append(r.Issues, views.Issue{File: "app/views/" + name, Line: 1, Reason: reason})
		}
	}
}

func walk(n views.Node, check func(views.Node) bool) bool {
	if !check(n) {
		return false
	}
	if n.Source != nil && !walk(*n.Source, check) {
		return false
	}
	for _, arg := range n.Operands {
		if !walk(arg, check) {
			return false
		}
	}
	for _, arg := range n.Named {
		if !walk(arg, check) {
			return false
		}
	}
	for _, part := range n.Parts {
		if !walk(part, check) {
			return false
		}
	}
	for _, field := range n.Fields {
		if !walk(field, check) {
			return false
		}
	}
	if n.Item != nil && !walk(*n.Item, check) {
		return false
	}
	return n.Fallback == nil || walk(*n.Fallback, check)
}
