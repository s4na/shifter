package modcheck

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
)

type Module struct {
	Embedded     []string `json:"embedded,omitempty"`
	WithEmbedded int      `json:"with_embedded"`
	Sources      []string `json:"sources"`
	Name         string   `json:"name"`
	Lines        int      `json:"lines"`
	Definitions  int      `json:"definitions"`
	Groups       int      `json:"groups"`
	Imports      []string `json:"imports"`
	ImportedBy   []string `json:"imported_by"`
}

type Report struct {
	Modules   []Module       `json:"modules"`
	Cycles    []string       `json:"cyclic_edges"`
	Files     map[string]int `json:"files"`
	Functions map[string]int `json:"functions"`
}

type analysis struct {
	Report
	imports      graph
	declarations map[string]graph
	moduleLines  map[string]int
	sources      map[string]names
	embedded     map[string]names
	moduleRoots  names
}

func newAnalysis() *analysis {
	return &analysis{
		Report:  Report{Files: map[string]int{}, Functions: map[string]int{}},
		imports: graph{}, declarations: map[string]graph{}, moduleLines: map[string]int{},
		sources: map[string]names{}, embedded: map[string]names{}, moduleRoots: names{},
	}
}

func (a *analysis) module(name, source string, lines int) graph {
	a.imports.add(name)
	a.moduleLines[name] += lines
	if a.declarations[name] == nil {
		a.declarations[name] = graph{}
		a.sources[name] = names{}
	}
	a.sources[name][source] = true
	return a.declarations[name]
}

func (a *analysis) report() Report {
	reverse := graph{}
	for from, targets := range a.imports {
		for to := range targets {
			reverse.connect(to, from)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(a.declarations)) {
		defs := a.declarations[name]
		m := Module{
			Name: name, Sources: a.sources[name].sorted(), Lines: a.moduleLines[name], Definitions: len(defs), Groups: defs.groups(),
			Imports: a.imports[name].sorted(), ImportedBy: reverse[name].sorted(),
		}
		a.addEmbedded(&m)
		a.Modules = append(a.Modules, m)
	}
	a.Cycles = a.imports.cyclicEdges()
	return a.Report
}

// Include production sources, generator templates and module boundaries. Tests and example
// applications have different boundaries from the converter itself.
func Included(name string) bool {
	if strings.Contains(name, "/") && !strings.HasPrefix(name, "internal/") && !strings.HasPrefix(name, "cmd/") {
		return false
	}
	if path.Base(name) == "go.mod" {
		return true
	}
	if strings.HasSuffix(name, "_test.go") {
		return false
	}
	for _, suffix := range []string{".go", ".rb", ".go.txt", ".rb.txt"} {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}

// Inspect reads source text only. It never loads an imported package or runs
// the files being measured.
func Inspect(files map[string][]byte) (Report, error) {
	a := newAnalysis()
	goFiles := map[string]map[string][]byte{}
	ruby := map[string]string{}
	for name, data := range files {
		if !Included(name) {
			continue
		}
		if path.Base(name) == "go.mod" {
			a.moduleRoots[path.Dir(name)] = true
			continue
		}
		lines := strings.Count(strings.TrimSuffix(string(data), "\n"), "\n") + 1
		if len(data) == 0 {
			lines = 0
		}
		a.Files[name] = lines
		switch path.Ext(name) {
		case ".go":
			dir := path.Dir(name)
			if goFiles[dir] == nil {
				goFiles[dir] = map[string][]byte{}
			}
			goFiles[dir][name] = data
		case ".rb":
			ruby[name] = string(data)
		}
	}
	if len(goFiles) == 0 && len(ruby) == 0 {
		return Report{}, fmt.Errorf("no production sources found")
	}
	for _, dir := range slices.Sorted(maps.Keys(goFiles)) {
		if err := a.analyzeGo(dir, goFiles[dir]); err != nil {
			return Report{}, err
		}
	}
	if err := a.analyzeRuby(ruby); err != nil {
		return Report{}, err
	}
	return a.report(), nil
}
