package modcheck

import (
	"fmt"
)

// Focus describes one module's files and the potential impact of changing
// its contract. Reachability is only an upper bound for the known edges.
type Focus struct {
	Module
	Files        map[string]int `json:"files"`
	Dependencies []string       `json:"dependencies"`
	Dependents   []string       `json:"dependents"`
}

// Focus returns the transitive dependencies and callers, each counted once.
// Only modules with source in this report participate. A cycle can never
// make the selected module its own caller.
func (r Report) Focus(name string) (Focus, error) {
	index := map[string]Module{}
	for _, m := range r.Modules {
		index[m.Name] = m
	}
	selected, ok := index[name]
	if !ok {
		return Focus{}, fmt.Errorf("unknown module %q", name)
	}
	forward, reverse := graph{}, graph{}
	for _, m := range index {
		for _, dep := range m.Imports {
			if _, ok := index[dep]; !ok {
				continue
			}
			forward.connect(m.Name, dep)
			reverse.connect(dep, m.Name)
		}
	}
	closure := func(g graph) []string {
		seen := names{}
		g.visit(name, seen)
		delete(seen, name)
		return seen.sorted()
	}
	files := map[string]int{}
	for _, path := range selected.Sources {
		files[path] = r.Files[path]
	}
	for _, path := range selected.Embedded {
		files[path] = r.Files[path]
	}
	return Focus{Module: selected, Files: files, Dependencies: closure(forward), Dependents: closure(reverse)}, nil
}
