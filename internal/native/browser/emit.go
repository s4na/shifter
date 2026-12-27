package browser

import (
	_ "embed"
	"errors"
	"fmt"
	"go/format"
	"strings"
)

//go:embed runtime.go.txt
var runtime string

// Emit includes only templates selected by the action compiler.
func Emit(candidates map[string]View, used []string) ([]byte, error) {
	var file, functions strings.Builder
	file.WriteString(runtime)
	file.WriteString("\nvar implicitViews = map[string]func(*frame) string{\n")
	for _, binding := range used {
		view, ok := candidates[binding]
		if !ok || view.Code == "" {
			return nil, errors.New("missing selected view")
		}
		fmt.Fprintf(&file, "%q: %s,\n", binding, Identifier(binding))
		functions.WriteString(view.Code)
	}
	file.WriteString("}\n")
	file.WriteString(functions.String())
	data, err := format.Source([]byte(file.String()))
	if err != nil {
		return nil, errors.New("invalid generated HTML views")
	}
	return data, nil
}
