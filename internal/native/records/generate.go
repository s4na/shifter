// Package records emits the model and association runtime for native handlers.
package records

import (
	_ "embed"

	"github.com/s4na/shifter/internal/native/records/storage"
)

//go:embed models.go.txt
var models []byte

//go:embed relations.go.txt
var relations []byte

//go:embed lifecycle.go.txt
var lifecycle []byte

//go:embed projection.go.txt
var projection []byte

//go:embed changes.go.txt
var changes []byte

func Files() map[string][]byte {
	files := storage.Files()
	files["models.go"] = models
	files["relations.go"] = relations
	files["lifecycle.go"] = lifecycle
	files["projection.go"] = projection
	files["changes.go"] = changes
	return files
}
