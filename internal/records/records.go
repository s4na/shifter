// Package records translates database layouts into read-only application adapters.
package records

type Column struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Nullable bool   `json:"nullable"`
}

type Table struct {
	Name    string   `json:"name"`
	Key     string   `json:"key"`
	Columns []Column `json:"columns"`
	// Defaults names Rails columns with a default option. Never evaluate its value.
	Defaults []string `json:"defaults,omitempty"`
}

type Issue struct {
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

type Report struct {
	Tables []Table `json:"tables"`
	Issues []Issue `json:"issues"`
}
