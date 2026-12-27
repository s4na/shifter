// Package app translates HTTP endpoints with statically known behavior.
package app

import (
	"github.com/s4na/shifter/internal/params"
	"github.com/s4na/shifter/internal/queries"
	"github.com/s4na/shifter/internal/records"
	"github.com/s4na/shifter/internal/routes"
)

type Report struct {
	Endpoints []Endpoint     `json:"endpoints"`
	Issues    []routes.Issue `json:"issues"`
}

// Endpoint describes a complete response for a supported request.
// Kind is list, one, json, text, empty or write. Body and Missing are JSON
// values (a string for text). Args binds SQL placeholders to path keys.
type Endpoint struct {
	Write         *Write       `json:"write,omitempty"`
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

// Write is one complete, filtered Rails record operation. Its SQL is built
// from inspected columns only. PathKey identifies a primary key in the URL.
type Write struct {
	Action  string         `json:"action"`
	Table   string         `json:"table"`
	PathKey string         `json:"path_key,omitempty"`
	Record  bool           `json:"record,omitempty"`
	Filter  *params.Filter `json:"filter,omitempty"`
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
	Params  params.Report  `json:"params"`
	Routes  routes.Report  `json:"routes"`
	Records records.Report `json:"records"`
	Queries queries.Report `json:"queries"`
}
