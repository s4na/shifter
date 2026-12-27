package railsinput

import (
	_ "embed"
	"os"
	"strings"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/source/ruby"
)

// Only these trusted sources form the program. Files from the application
// travel as JSON on stdin, never through the Ruby load path.
//
//go:embed syntax.rb
var syntax string

//go:embed declarations.rb
var declarations string

//go:embed relation.rb
var relation string

//go:embed record_write.rb
var recordWrite string

//go:embed health.rb
var health string

//go:embed view_projection.rb
var viewProjection string

//go:embed actions.rb
var actions string

var railsActions = strings.Join([]string{syntax, declarations, relation, recordWrite, health, viewProjection, actions}, "\n")

// readActions passes source text and the reports to the analyzer. No application
// filenames are used as require paths and no application code is evaluated.
func readActions(root string, input inputs) (endpoint.Report, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return endpoint.Report{}, err
	}
	defer dir.Close()
	// controller.rb covers single-file, non-autoloaded APIs.
	scan := ruby.Scan{Suffix: ".rb", Optional: true}
	files, err := scan.Read(dir, "controller.rb", "app/controllers", "app/models")
	if err != nil {
		return endpoint.Report{}, err
	}
	check, err := healthInputs(dir, input.Routes.Routes, files)
	if err != nil {
		return endpoint.Report{}, err
	}
	return ruby.Parse[endpoint.Report]("Rails action analysis", railsActions, []any{input, files, check})
}
