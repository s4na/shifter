// Package views renders JSON from resolved view programs and supplied data.
// It also emits standalone Go packages with the same renderer.
package views

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

//go:embed plan.go
var plan []byte

//go:embed values.go
var helpers []byte

//go:embed operands.go
var operands []byte

//go:embed compose.go
var compose []byte

//go:embed render.go
var renderer []byte

//go:embed library.go.txt
var library []byte

// Generate stores the program as data. No user-controlled string becomes
// a Go identifier, import, file path or executable source fragment.
func (report Report) Generate(partial bool) (map[string][]byte, error) {
	if len(report.Issues) > 0 && !partial {
		return nil, fmt.Errorf("review %d view issues before generation", len(report.Issues))
	}
	if len(report.Views) == 0 {
		return nil, fmt.Errorf("no supported JSON views")
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return nil, err
	}
	return map[string][]byte{"views.json": append(data, '\n'), "plan.go": plan, "values.go": helpers, "operands.go": operands, "compose.go": compose, "render.go": renderer, "views.go": library}, nil
}

// Names lists renderable templates in stable order.
func (r Report) Names() []string { return slices.Sorted(maps.Keys(r.Views)) }
