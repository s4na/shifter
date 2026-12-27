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

//go:embed controllers.rb
var controllers string

// WithControllers adds the static class index to a trusted syntax reader.
func WithControllers(programs ...string) string {
	return WithSyntax(controllers, strings.Join(programs, "\n"))
}

// WithSyntax shares the literal and HTTP status grammar between analyzers.
// Pass embedded Ruby programs only.
func WithSyntax(programs ...string) string {
	return syntax + "\n" + strings.Join(programs, "\n")
}

// Controllers scans ordinary controller directories and single-file examples.
func Controllers[T any](root, label, program string) (T, error) {
	var zero T
	dir, err := os.OpenRoot(root)
	if err != nil {
		return zero, err
	}
	defer dir.Close()
	scan := ruby.Scan{Suffix: ".rb", Optional: true}
	files, err := scan.Read(dir, "app/controllers", "controller.rb")
	if err != nil {
		return zero, err
	}
	if len(files) == 0 {
		return zero, fmt.Errorf("expected Ruby sources in app/controllers or controller.rb")
	}
	return ruby.Parse[T](label, program, files)
}
