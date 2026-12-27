package views

import "encoding/json"

// Report separates renderable view programs from files requiring manual review.
// Names are relative to app/views and include the template extension.
type Report struct {
	Needs  map[string]Requirements `json:"needs"`
	Views  map[string]Node         `json:"views"`
	Issues []Issue                 `json:"issues"`
}

// Requirements include all reachable partials and conditional helper sites.
type Requirements struct {
	Helpers  []string `json:"helpers,omitempty"`
	Uncached bool     `json:"uncached,omitempty"`
}

type Issue struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

// Node is a JSON projection. References are lookups on data supplied by
// the caller. The renderer cannot load files, execute Ruby or send requests.
type Node struct {
	Source   *Node               `json:"source,omitempty"`
	Operands []Node              `json:"operands,omitempty"`
	Named    map[string]Node     `json:"named,omitempty"`
	Name     string              `json:"name,omitempty"`
	Args     [][]string          `json:"args,omitempty"`
	Keywords map[string][]string `json:"keywords,omitempty"`
	Op       string              `json:"op"`
	Path     []string            `json:"path,omitempty"`
	Literal  json.RawMessage     `json:"literal,omitempty"`
	Parts    []Node              `json:"parts,omitempty"`
	Checks   [][]string          `json:"checks,omitempty"`
	Fields   map[string]Node     `json:"fields,omitempty"`
	Item     *Node               `json:"item,omitempty"`
	Local    string              `json:"local,omitempty"`
	View     string              `json:"view,omitempty"`
	Fallback *Node               `json:"fallback,omitempty"`
	Uncached bool                `json:"uncached,omitempty"`
}
