// Package program checks a Rails action plan and emits Go handlers for
// explicit bindings. It needs no Ruby interpreter or application source.
package program

import "github.com/s4na/shifter/internal/routes"

type Binding [3]string

type Report struct {
	Flows  []Flow         `json:"flows"`
	Issues []routes.Issue `json:"issues"`
}

type Flow struct {
	Bindings []Binding `json:"bindings"`
	Source   string    `json:"source"`
	Hooks    []Hook    `json:"hooks"`
	Steps    []Step    `json:"steps"`
	Rescues  []Rescue  `json:"rescues,omitempty"`
}

// Rescue records the declared names for review. No class is loaded or resolved.
type Rescue struct {
	Source   string   `json:"source"`
	Classes  []string `json:"classes"`
	Variable string   `json:"variable,omitempty"`
	Steps    []Step   `json:"steps"`
}

// View is a candidate for JSON requests only. The caller owns negotiation.
type View struct {
	Name     string `json:"name"`
	Status   int    `json:"status"`
	Implicit bool   `json:"implicit,omitempty"`
}

// Body marks a terminal render with a dynamic value at Source. It carries
// the response format and status without copying the source expression.
type Body struct {
	Kind   string `json:"kind"`
	Status int    `json:"status"`
	Source string `json:"source"`
}

type Hook struct {
	// Wildcard preserves the Rails choice for a bare Accept: */*.
	Wildcard string `json:"wildcard,omitempty"`
	View     *View  `json:"view,omitempty"`
	Body     *Body  `json:"body,omitempty"`
	Key      string `json:"key"`
	End      string `json:"end"`
	Kind     string `json:"kind"`
	Inputs   []Use  `json:"inputs,omitempty"`
}

// Use marks a call inside a hook. A filter or path has an input source.
// A read-like method name cannot establish the receiver or SQL.
type Use struct {
	Source string `json:"source"`
	Kind   string `json:"kind"`
	Filter string `json:"filter,omitempty"`
	Path   string `json:"path,omitempty"`
}

type Step struct {
	Op      string            `json:"op"`
	Key     string            `json:"key,omitempty"`
	Reply   string            `json:"reply,omitempty"`
	Segment string            `json:"segment,omitempty"`
	Flash   string            `json:"flash,omitempty"`
	Then    []Step            `json:"then,omitempty"`
	Else    []Step            `json:"else,omitempty"`
	Formats map[string][]Step `json:"formats,omitempty"`
}
