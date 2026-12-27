// Package railsparse passes local Ruby sources as data to trusted syntax readers.
package railsparse

import (
	_ "embed"
	"fmt"
	"os"
	"strings"

	"github.com/s4na/shifter/internal/source/ruby"
)

//go:embed syntax.rb
var syntax string

// WithSyntax shares the literal and HTTP status grammar between analyzers.
// Pass embedded Ruby programs only.
func WithSyntax(programs ...string) string {
	return syntax + "\n" + strings.Join(programs, "\n")
}

// Controllers reads a single source snapshot for all controller analyses.
func Controllers(root string) (map[string]string, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	scan := ruby.Scan{Suffix: ".rb", Optional: true}
	files, err := scan.Read(dir, "app/controllers", "controller.rb")
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("expected Ruby sources in app/controllers or controller.rb")
	}
	return files, nil
}
