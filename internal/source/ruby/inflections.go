package ruby

import (
	_ "embed"
	"os"
)

//go:embed inflections.rb
var inflectionsReader string

// InflectionsReader defines StaticInflections.read for Ruby syntax readers
// that need the same naming rules as the generated schema.
func InflectionsReader() string { return inflectionsReader }

// Inflections reads the optional initializer as inert text.
func Inflections(dir *os.Root) (string, error) {
	const file = "config/initializers/inflections.rb"
	files, err := (Scan{Suffix: ".rb", Optional: true}).Read(dir, file)
	return files[file], err
}
