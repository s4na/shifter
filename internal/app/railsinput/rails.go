package railsinput

import (
	_ "embed"
	"os"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/app/railsinput/catalog"
	"github.com/s4na/shifter/internal/app/railsinput/read"
	"github.com/s4na/shifter/internal/app/railsinput/write"
	"github.com/s4na/shifter/internal/railsparse"
	"github.com/s4na/shifter/internal/source/ruby"
)

//go:embed declarations.rb
var declarations string

//go:embed record_loader.rb
var recordLoader string

//go:embed health.rb
var health string

//go:embed actions.rb
var actions string

var railsActions = railsparse.WithSyntax(railsparse.CallbackSequence(), recordLoader, declarations, read.Program(), write.Program(), health, actions)

// readActions passes source text and the reports to the analyzer. No application
// filenames are used as require paths and no application code is evaluated.
func readActions(root string, input catalog.Input) (endpoint.Report, error) {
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
	input.Associations, err = read.Associations(files, input.Records.Tables)
	if err != nil {
		return endpoint.Report{}, err
	}
	check, err := frameworkInputs(dir, input.Routes.Routes, files)
	if err != nil {
		return endpoint.Report{}, err
	}
	return ruby.Parse[endpoint.Report]("Rails action analysis", railsActions, []any{input, files, check})
}
