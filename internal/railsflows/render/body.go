// Package render describes the data needed to send a dynamic Rails response.
// Planning and the generated handler share the same description.
package render

import _ "embed"

// Body describes a terminal render without copying the expression at Source.
type Body struct {
	Kind   string `json:"kind"`
	Status int    `json:"status"`
	Source string `json:"source"`
	Call   *Call  `json:"call,omitempty"`
}

// Call points to the direct call and its declaration. A nil argument means
// that the method takes no arguments. A literal false must survive encoding.
type Call struct {
	Source   string `json:"source"`
	Target   string `json:"target"`
	Argument *bool  `json:"argument,omitempty"`
}

func (b Body) Valid() bool {
	if b.Source == "" || (b.Kind != "json" && b.Kind != "plain") {
		return false
	}
	return b.Call == nil || (b.Call.Source != "" && b.Call.Target != "")
}

//go:embed bodies.go.txt
var runtime []byte

func Source() []byte { return runtime }
