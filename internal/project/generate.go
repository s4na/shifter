package project

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/s4na/shifter/internal/app"
)

// Generate keeps all diagnostics, even for layers with no supported operations.
// An unsupported route may use a reviewed binding but never a successful stub.
func (p *Project) Generate(partial bool) (map[string][]byte, error) {
	if p.generators == nil {
		return nil, fmt.Errorf("inspect source before generating a project")
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return nil, err
	}
	options := app.ProjectOptions{
		Partial:      partial,
		FlowBindings: p.Target == "to-go" && p.generators["flows"].Count > 0,
	}
	files, err := app.ProjectServer(p.Target, p.Application, options)
	if err != nil {
		return nil, err
	}
	files["shifter-project.json"] = append(data, '\n')
	for _, name := range slices.Sorted(maps.Keys(p.generators)) {
		part := p.generators[name]
		if part.Issues > 0 && !partial {
			return nil, fmt.Errorf("%s: review %d issues before generation", name, part.Issues)
		}
		if part.Count == 0 {
			continue
		}
		code, err := part.Generate(partial)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		for filename, source := range code {
			files[path.Join("parts", name, filename)] = source
		}
	}
	if p.Target == "to-rails" {
		addLibraries(files)
	}
	return files, nil
}

// Load libraries only when requested by the caller. Do not guess database
// connections, credentials or transaction boundaries from unrelated handlers.
func addLibraries(files map[string][]byte) {
	var index strings.Builder
	database := false
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if strings.HasPrefix(name, "parts/") && strings.HasSuffix(name, ".rb") {
			database = database || strings.HasPrefix(name, "parts/records/") ||
				strings.HasPrefix(name, "parts/queries/") || strings.HasPrefix(name, "parts/mutations/")
			fmt.Fprintf(&index, "require_relative %q\n", strings.TrimSuffix(name, ".rb"))
		}
	}
	if index.Len() == 0 {
		return
	}
	files["parts.rb"] = []byte(index.String())
	if !database {
		return
	}
	for _, gem := range []string{`gem "activerecord", "~> 8.1.0"`, `gem "sqlite3", "~> 2.0"`} {
		if !bytes.Contains(files["Gemfile"], []byte(gem)) {
			files["Gemfile"] = fmt.Appendln(files["Gemfile"], gem)
		}
	}
}
