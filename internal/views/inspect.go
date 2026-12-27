// Package views translates the shape of Jbuilder JSON documents to Go.
// It analyzes source text only. The caller owns data access and authorization.
package views

import (
	_ "embed"
	"maps"
	"os"
	"slices"

	"github.com/s4na/shifter/internal/source/ruby"
)

//go:embed expression.rb
var expression string

//go:embed values.rb
var values string

//go:embed template.rb
var template string

func Rails(root string) (Report, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return Report{}, err
	}
	defer dir.Close()
	files, err := (ruby.Scan{Suffix: ".jbuilder"}).Read(dir, "app/views")
	if err != nil {
		return Report{}, err
	}
	report, err := ruby.Parse[Report]("JSON view analysis", expression+"\n"+values+"\n"+template, files)
	if err != nil {
		return Report{}, err
	}
	report.resolve()
	return report, nil
}

// A caller can only render a view if every partial it references is
// available. Resolve the whole graph before returning any usable entries.
func (r *Report) resolve() {
	type visit uint8
	const (
		visiting visit = iota + 1
		supported
		blocked
	)
	r.Needs = map[string]Requirements{}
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
		var needs Requirements
		if !node.walk(func(n Node) bool {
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
		if !node.walk(func(n Node) bool {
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
	for _, name := range slices.Sorted(maps.Keys(r.Views)) {
		if !check(name) {
			delete(r.Views, name)
			reason := "missing, unsupported or recursive partial"
			if collisions[name] {
				reason = "overlapping keys or incompatible builder roots"
			}
			r.Issues = append(r.Issues, Issue{File: "app/views/" + name, Line: 1, Reason: reason})
		}
	}
}

func (n Node) walk(check func(Node) bool) bool {
	if !check(n) {
		return false
	}
	if n.Source != nil && !n.Source.walk(check) {
		return false
	}
	for _, arg := range n.Operands {
		if !arg.walk(check) {
			return false
		}
	}
	for _, arg := range n.Named {
		if !arg.walk(check) {
			return false
		}
	}
	for _, part := range n.Parts {
		if !part.walk(check) {
			return false
		}
	}
	for _, field := range n.Fields {
		if !field.walk(check) {
			return false
		}
	}
	if n.Item != nil && !n.Item.walk(check) {
		return false
	}
	return n.Fallback == nil || n.Fallback.walk(check)
}
