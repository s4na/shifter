package routes

import (
	_ "embed"
	"os"

	"github.com/s4na/shifter/internal/source/ruby"
)

//go:embed rails.rb
var railsScript string

// Rails expands literal declarations with the installed Action Pack. The parser
// receives source bytes, never an application path or an executable Ruby file.
func Rails(root string) (Report, error) {
	registry, err := railsRegistry(root)
	return registry.Report, err
}

func railsRegistry(root string) (Registry, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return Registry{}, err
	}
	defer dir.Close()
	const file = "config/routes.rb"
	files, err := (ruby.Scan{Suffix: ".rb"}).Read(dir, file)
	if err != nil {
		return Registry{}, err
	}
	return ruby.Parse[Registry]("Rails route analysis", railsScript, files[file])
}
