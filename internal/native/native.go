// Package native compiles HTTP applications between Rails and Go.
// No generated endpoint requires a user-supplied implementation.
package native

import (
	"fmt"
	"os"

	"github.com/s4na/shifter/internal/gorails"
	"github.com/s4na/shifter/internal/native/endpoints"
	"github.com/s4na/shifter/internal/native/schema"
	"github.com/s4na/shifter/internal/native/server"
	"github.com/s4na/shifter/internal/routes/discovery"
	"github.com/s4na/shifter/internal/routes/router"
	"github.com/s4na/shifter/internal/source/ruby"
)

// Generate selects the source parser and server runtime for each target.
func Generate(target, input string, production bool) (map[string][]byte, error) {
	if production && target != "to-go" {
		return nil, fmt.Errorf("--production requires Rails input")
	}
	switch target {
	case "to-rails":
		return gorails.Generate(input)
	case "to-go":
		return toGo(input, production)
	default:
		return nil, fmt.Errorf("native expects to-go or to-rails")
	}
}

// ToGo returns the complete destination in memory. Refuse partial conversion.
func ToGo(input string) (map[string][]byte, error) {
	return toGo(input, false)
}

func toGo(input string, production bool) (map[string][]byte, error) {
	dir, err := os.OpenRoot(input)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	source, err := (ruby.Scan{Suffix: ".rb", Optional: true}).Read(dir, "app")
	if err != nil {
		return nil, err
	}
	rules, err := ruby.Inflections(dir)
	if err != nil {
		return nil, err
	}
	registry, err := discovery.RailsWithInflections(dir, production, rules)
	if err != nil {
		return nil, err
	}
	if n := len(registry.Report.Issues); n > 0 {
		return nil, fmt.Errorf("未対応のルート宣言が %d 件あります。shifter routes to-go 入力ディレクトリ で内容を確認してください", n)
	}
	mux, err := router.Generate("to-go", registry.Report, false)
	if err != nil {
		return nil, err
	}
	catalog, err := endpoints.Resolve(dir, registry, rules)
	if err != nil {
		return nil, err
	}
	actions, views, err := catalog.Compile(source, rules)
	if err != nil {
		return nil, err
	}
	ddl, err := CompileSchema(dir, rules)
	if err != nil {
		return nil, err
	}
	out := server.Files(ddl)
	out["shifter-native.json"] = fmt.Appendf(nil, "{\"format\":\"shifter-native-v1\",\"target\":\"to-go\",\"routes\":%d}\n", len(registry.Routes))
	for file, data := range mux {
		out["shifted/"+file] = data
	}
	out["actions.go"], out["views.go"] = actions, views
	return out, nil
}

// CompileSchema checks schema generation independently of controller generation.
func CompileSchema(dir *os.Root, rules string) ([]byte, error) {
	const file = "db/schema.rb"
	files, err := (ruby.Scan{Suffix: ".rb", Optional: true}).Read(dir, file)
	if err != nil {
		return nil, err
	}
	if source, ok := files[file]; ok {
		return schema.CompileWithInflections(source, rules)
	}
	return nil, nil
}
