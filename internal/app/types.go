// Package app translates HTTP endpoints with statically known behavior.
package app

import (
	"github.com/s4na/shifter/internal/queries"
	"github.com/s4na/shifter/internal/records"
	"github.com/s4na/shifter/internal/routes"
)

type Report struct {
	Endpoints []Endpoint     `json:"endpoints"`
	Issues    []routes.Issue `json:"issues"`
}

// Endpoint describes a complete response for a supported request.
// Kind is list, one, json, text or empty. Body and Missing are JSON
// values (a string for text). Args binds SQL placeholders to path keys.
type Endpoint struct {
	Route         routes.Route `json:"route"`
	Kind          string       `json:"kind"`
	Status        int          `json:"status"`
	ContentType   string       `json:"content_type,omitempty"`
	Body          any          `json:"body,omitempty"`
	SQL           string       `json:"sql,omitempty"`
	Args          []Param      `json:"args,omitempty"`
	Fields        []Field      `json:"fields,omitempty"`
	Missing       any          `json:"missing,omitempty"`
	MissingStatus int          `json:"missing_status,omitempty"`
	Failure       any          `json:"failure,omitempty"`
	FailureStatus int          `json:"failure_status,omitempty"`
}

type Param struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type Field struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Nullable bool   `json:"nullable,omitempty"`
}

// Inputs holds the reports inspected before matching a handler to a route.
type Inputs struct {
	Routes  routes.Report  `json:"routes"`
	Records records.Report `json:"records"`
	Queries queries.Report `json:"queries"`
}
