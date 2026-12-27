package discovery

import (
	_ "embed"
	"os"

	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/routes/collection"
	"github.com/s4na/shifter/internal/routes/segments"
	"github.com/s4na/shifter/internal/source/ruby"
)

//go:embed redirects.rb
var redirects string

//go:embed rack.rb
var rack string

//go:embed rails.rb
var railsScript string

// Rails expands literal declarations with the installed Action Pack. The parser
// receives source bytes, never an application path or an executable Ruby file.
func Rails(root string) (routes.Registry, error) {
	return RailsRoutes(root, false)
}

// RailsRoutes applies the selected environment and literal inflection rules.
func RailsRoutes(root string, production bool) (routes.Registry, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return routes.Registry{}, err
	}
	defer dir.Close()
	rules, err := ruby.Inflections(dir)
	if err != nil {
		return routes.Registry{}, err
	}
	return RailsWithInflections(dir, production, rules)
}

// RailsWithInflections expands resources with the same rules as controller bindings.
func RailsWithInflections(dir *os.Root, production bool, rules string) (routes.Registry, error) {
	const file = "config/routes.rb"
	files, err := (ruby.Scan{Suffix: ".rb"}).Read(dir, file)
	if err != nil {
		return routes.Registry{}, err
	}
	return ruby.Parse[routes.Registry]("Rails route analysis", ruby.InflectionsReader()+"\n"+collection.Source()+"\n"+segments.Source()+"\n"+redirects+"\n"+rack+"\n"+railsScript, []any{files[file], production, rules})
}
