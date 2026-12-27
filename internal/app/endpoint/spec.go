// Package endpoint defines the shared behavior understood by readers and generators.
package endpoint

import (
	"github.com/s4na/shifter/internal/formula"
	"github.com/s4na/shifter/internal/gojson"
	"github.com/s4na/shifter/internal/params"
	"github.com/s4na/shifter/internal/routes"
)

type Report struct {
	Endpoints []Spec         `json:"endpoints"`
	Issues    []routes.Issue `json:"issues"`
}

const GoCalculation = "go_calculation"
const GoJSONObject = "go_json_object"

// Spec describes a complete response for a supported request.
// Kind is list, one, json, text, empty, exec, write, go_json_object, go_calculation, rails_redirect or rails_health.
// Body and Missing are JSON
// values (a string for text). Args binds SQL placeholders to path keys.
type Spec struct {
	Calculation formula.Object `json:"calculation,omitempty"`
	JSONObject  gojson.Object  `json:"json_object,omitempty"`
	// ParentTable requires a separate primary key lookup before a collection read.
	// The first SQL argument also supplies that key.
	ParentTable   string       `json:"parent_table,omitempty"`
	PathChecks    []PathCheck  `json:"path_checks,omitempty"`
	Exec          *Exec        `json:"exec,omitempty"`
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
	// RequiredStrings are the text fields validated before a conditional save.
	RequiredStrings []string       `json:"required_strings,omitempty"`
	Action          string         `json:"action"`
	Table           string         `json:"table"`
	PathKey         string         `json:"path_key,omitempty"`
	Record          bool           `json:"record,omitempty"`
	Filter          *params.Filter `json:"filter,omitempty"`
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

// ParentSQL uses a validated table name and binds the captured key as data.
func (e Spec) ParentSQL() string {
	return "SELECT [id] FROM [" + e.ParentTable + "] WHERE [id] = ? LIMIT 1"
}
