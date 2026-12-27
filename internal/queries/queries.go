// Package queries ports individual read operations, never controller actions.
package queries

type Query struct {
	Name   string   `json:"name"`
	File   string   `json:"file"`
	Line   int      `json:"line"`
	SQL    string   `json:"sql"`
	Args   []string `json:"args"`
	Single bool     `json:"single"`
}

type Issue struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

type Report struct {
	Queries []Query `json:"queries"`
	Issues  []Issue `json:"issues"`
}
