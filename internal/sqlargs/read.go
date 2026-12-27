package sqlargs

import (
	"slices"

	"github.com/s4na/shifter/internal/flows"
	"github.com/s4na/shifter/internal/pathinputs"
	"github.com/s4na/shifter/internal/sqllinks"
)

// Read joins a checked, single-operation hook to its exact argument
// plan. The caller still owns authorization and database selection.
type Read struct {
	Kind  string   `json:"kind"`
	Types []string `json:"types"`
}

type site struct {
	binding flows.Binding
	hook    string
}

type reads map[site]sqllinks.Read

func indexReads(links sqllinks.Report) reads {
	index := reads{}
	for _, r := range slices.Concat(links.Reads, links.Records) {
		key := site{r.Binding, r.Hook}
		if _, exists := index[key]; exists {
			index[key] = sqllinks.Read{}
			continue
		}
		index[key] = r
	}
	return index
}

func (rs reads) match(p Plan, paths map[string]pathinputs.Input) *Read {
	r := rs[site{p.Binding, p.Hook}]
	if p.Layer != "queries" || r.Query == "" || r.Query != p.Name || len(r.Types) != len(p.Slots) {
		return nil
	}
	for i, slot := range p.Slots {
		if slot.Parameter == 0 {
			return nil
		}
		if slot.Path == "" {
			continue
		}
		input, ok := paths[slot.Path]
		if !ok || !slot.Inline && !input.Ready || slot.Inline && input.Hook != p.Hook {
			return nil
		}
		kind := "string"
		if input.Integer {
			kind = "int64"
		}
		if r.Types[i] != kind {
			return nil
		}
	}
	return &Read{Kind: r.Type, Types: r.Types}
}
