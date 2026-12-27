// Package associations extracts single-hop reads of persisted records.
package associations

import (
	_ "embed"
	"fmt"
	"os"

	"github.com/s4na/shifter/internal/records"
	"github.com/s4na/shifter/internal/source/ruby"
)

type Report struct {
	Associations []Association `json:"associations"`
	Issues       []Issue       `json:"issues"`
}

type Issue struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

// The caller binds the persisted value of OwnerKey, which is usually a
// foreign key on belongs_to and the owner's primary key on has_many/has_one.
type Association struct {
	Name        string   `json:"name"`
	File        string   `json:"file"`
	Line        int      `json:"line"`
	Kind        string   `json:"kind"`
	OwnerTable  string   `json:"owner_table"`
	OwnerKey    string   `json:"owner_key"`
	KeyType     string   `json:"key_type"`
	TargetTable string   `json:"target_table"`
	TargetKey   string   `json:"target_key"`
	SQL         string   `json:"sql"`
	Omitted     []string `json:"omitted,omitempty"`
}

//go:embed rails.rb
var parser string

// Rails reads the application's declarations and schema without running them.
func Rails(root string) (Report, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return Report{}, err
	}
	defer dir.Close()
	const schemaFile = "db/schema.rb"
	info, err := dir.Lstat(schemaFile)
	if err != nil {
		return Report{}, err
	}
	if !info.Mode().IsRegular() {
		return Report{}, fmt.Errorf("expected regular file: %s", schemaFile)
	}
	data, err := dir.ReadFile(schemaFile)
	if err != nil {
		return Report{}, err
	}
	schema, err := records.Rails(data)
	if err != nil {
		return Report{}, err
	}
	files, err := (ruby.Scan{Suffix: ".rb"}).Read(dir, "app/models")
	if err != nil {
		return Report{}, err
	}
	report, err := InspectFiles(files, schema.Tables)
	if err != nil {
		return Report{}, err
	}
	for _, issue := range schema.Issues {
		report.Issues = append(report.Issues, Issue{schemaFile, issue.Line, issue.Reason})
	}
	return report, nil
}

// InspectFiles checks one snapshot of model declarations against the supplied schema.
func InspectFiles(files map[string]string, tables []records.Table) (Report, error) {
	return ruby.Parse[Report]("association analysis", parser, []any{files, tables})
}
