// Package read compiles Rails GET responses from a static source snapshot.
// The parent supplies the selected action, record loader and model declarations.
package read

import (
	_ "embed"
	"strings"

	"github.com/s4na/shifter/internal/associations"
	"github.com/s4na/shifter/internal/records"
)

//go:embed record_read.rb
var recordRead string

//go:embed related_read.rb
var relatedRead string

//go:embed relation.rb
var relation string

//go:embed view_projection.rb
var viewProjection string

// Program provides RecordRead and its SQL and view projection rules for
// use with railsparse.WithSyntax. It contains no application source.
func Program() string {
	return strings.Join([]string{relation, relatedRead, viewProjection, recordRead}, "\n")
}

// Associations inspects only models from the same snapshot as the action.
// Skip the additional parse when there is no schema or supported declaration.
func Associations(files map[string]string, tables []records.Table) ([]associations.Association, error) {
	if len(tables) == 0 {
		return nil, nil
	}
	models := map[string]string{}
	related := false
	for path, src := range files {
		if strings.HasPrefix(path, "app/models/") {
			models[path] = src
			related = related || strings.Contains(src, "has_many") || strings.Contains(src, "belongs_to")
		}
	}
	if !related {
		return nil, nil
	}
	report, err := associations.InspectFiles(models, tables)
	if err != nil {
		return nil, err
	}
	return report.Associations, nil
}
