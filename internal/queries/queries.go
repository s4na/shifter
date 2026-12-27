// Package queries ports individual read operations, never controller actions.
package queries

import "github.com/s4na/shifter/internal/source"

type Query struct {
	Name   string   `json:"name"`
	File   string   `json:"file"`
	Line   int      `json:"line"`
	SQL    string   `json:"sql"`
	Args   []string `json:"args"`
	Single bool     `json:"single"`
}

type Issue = source.SQLIssue

type Report struct {
	Queries []Query `json:"queries"`
	Issues  []Issue `json:"issues"`
}
