// Package callbacks resolves named Rails filter registrations for review.
// Callback bodies and guards always require an explicit implementation.
package callbacks

import (
	_ "embed"

	"github.com/s4na/shifter/internal/railsparse"
	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/source/ruby"
)

type Report struct {
	Issues []routes.Issue `json:"issues"`
	Chains []Chain        `json:"chains"`
}

type Rescue struct {
	Classes []string `json:"classes"`
	Status  int      `json:"status"`
	Body    string   `json:"body"`
}

type Chain struct {
	Rescue *Rescue `json:"rescue,omitempty"`
	Target string  `json:"target"`
	Steps  []Step  `json:"steps"`
	Issues []int   `json:"issues"`
}

type Step struct {
	Kind   string  `json:"kind"`
	Method string  `json:"method"`
	File   string  `json:"file"`
	Line   int     `json:"line"`
	Guards []Guard `json:"guards,omitempty"`
}

type Guard struct {
	Header    string `json:"header,omitempty"`
	Condition string `json:"condition"`
	Method    string `json:"method,omitempty"`
}

//go:embed chain.rb
var chain string

func Inspect(files map[string]string, pending []routes.Route) (Report, error) {
	return ruby.Parse[Report]("Rails callback analysis", railsparse.WithControllers(railsparse.CallbackSequence(), chain), []any{files, pending})
}
