package railsinput

import (
	_ "embed"
	"os"
	"strings"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/app/railsinput/catalog"
	"github.com/s4na/shifter/internal/associations"
	"github.com/s4na/shifter/internal/railsparse"
	"github.com/s4na/shifter/internal/source/ruby"
)

//go:embed declarations.rb
var declarations string

//go:embed related_read.rb
var relatedRead string

//go:embed relation.rb
var relation string

//go:embed record_loader.rb
var recordLoader string

//go:embed record_write.rb
var recordWrite string

//go:embed health.rb
var health string

//go:embed view_projection.rb
var viewProjection string

//go:embed actions.rb
var actions string

var railsActions = railsparse.WithSyntax(railsparse.CallbackSequence(), recordLoader, declarations, relation, relatedRead, recordWrite, health, viewProjection, actions)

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
	if len(input.Records.Tables) > 0 {
		models := map[string]string{}
		related := false
		for path, source := range files {
			if strings.HasPrefix(path, "app/models/") {
				models[path] = source
				related = related || strings.Contains(source, "has_many") || strings.Contains(source, "belongs_to")
			}
		}
		if related {
			report, err := associations.InspectFiles(models, input.Records.Tables)
			if err != nil {
				return endpoint.Report{}, err
			}
			input.Associations = report.Associations
		}
	}
	check, err := healthInputs(dir, input.Routes.Routes, files)
	if err != nil {
		return endpoint.Report{}, err
	}
	return ruby.Parse[endpoint.Report]("Rails action analysis", railsActions, []any{input, files, check})
}
