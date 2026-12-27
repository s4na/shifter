// Package modcheck measures static dependencies and review scope in Shifter.
package modcheck

import (
	"maps"
	"slices"
)

type names map[string]bool

func (s names) sorted() []string { return slices.Sorted(maps.Keys(s)) }

type graph map[string]names

func (g graph) add(name string) {
	if g[name] == nil {
		g[name] = names{}
	}
}

func (g graph) connect(a, b string) {
	g.add(a)
	g.add(b)
	g[a][b] = true
}

// Components in the undirected declaration graph are independent groups.
func (g graph) groups() int {
	seen := names{}
	count := 0
	for node := range g {
		if !seen[node] {
			count++
			g.visit(node, seen)
		}
	}
	return count
}

func (g graph) visit(node string, seen names) {
	if seen[node] {
		return
	}
	seen[node] = true
	for next := range g[node] {
		g.visit(next, seen)
	}
}

// An edge is cyclic precisely when its destination reaches its source. This
// also catches new edges within an existing strongly connected component.
func (g graph) cyclicEdges() []string {
	var cycles []string
	for from, neighbors := range g {
		for to := range neighbors {
			reached := names{}
			g.visit(to, reached)
			if reached[from] {
				cycles = append(cycles, from+" -> "+to)
			}
		}
	}
	slices.Sort(cycles)
	return cycles
}
