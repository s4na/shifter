package modcheck

import (
	"fmt"
	"slices"
)

// Limits are a starting point for review, not measurements of correctness.
// Keep afferent coupling and connected groups visible without gating on them:
// a widely reused contract and several independent operations can be useful.
type Limits struct {
	FileLines     int
	FunctionLines int
	Imports       int
}

func DefaultLimits() Limits { return Limits{FileLines: 500, FunctionLines: 100, Imports: 8} }

// Check allows existing excesses only while the same item stays at or below
// its original value. Both reports must be measured by the current analyzer.
func (l Limits) Check(base, current Report) []string {
	var failures []string
	check := func(label, unit string, n, previous, limit int) {
		if n > limit && n > previous {
			failures = append(failures, fmt.Sprintf("%s: %s %d (base %d, limit %d)", label, unit, n, previous, limit))
		}
	}
	for name, n := range current.Files {
		check(name, "file lines", n, base.Files[name], l.FileLines)
	}
	for name, n := range current.Functions {
		check(name, "function lines", n, base.Functions[name], l.FunctionLines)
	}
	fanout := map[string]int{}
	for _, m := range base.Modules {
		fanout[m.Name] = len(m.Imports)
	}
	for _, m := range current.Modules {
		check(m.Name, "direct dependencies", len(m.Imports), fanout[m.Name], l.Imports)
	}
	for _, edge := range current.Cycles {
		if !slices.Contains(base.Cycles, edge) {
			failures = append(failures, "new cyclic dependency: "+edge)
		}
	}
	slices.Sort(failures)
	return failures
}
