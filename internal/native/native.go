// Package native compiles HTTP applications between Rails and Go.
// No generated endpoint requires a user-supplied implementation.
package native

import (
	"fmt"
	"os"

	"github.com/s4na/shifter/internal/gorails"
	"github.com/s4na/shifter/internal/gorails/module"
	"github.com/s4na/shifter/internal/native/endpoints"
	"github.com/s4na/shifter/internal/native/schema"
	"github.com/s4na/shifter/internal/native/server"
	"github.com/s4na/shifter/internal/routes/discovery"
	"github.com/s4na/shifter/internal/routes/router"
	"github.com/s4na/shifter/internal/source/ruby"
)

// Input keeps strict generation and the fallback inspection on the same
// selected entry directory. Only an explicit package enables module reads.
type Input struct {
	Target, Root string
	Production   bool
	Module       *module.Module
}

func Open(target, root string, production bool, entry string) (Input, error) {
	in := Input{Target: target, Root: root, Production: production}
	if target != "to-go" && target != "to-rails" {
		return Input{}, fmt.Errorf("native expects to-go or to-rails")
	}
	if production && target != "to-go" {
		return Input{}, fmt.Errorf("--production requires Rails input")
	}
	if entry != "" {
		if target != "to-rails" || entry[0] == '-' {
			return Input{}, fmt.Errorf("--package requires a relative Go package path")
		}
		mod, err := module.Open(root, entry)
		if err != nil {
			return Input{}, err
		}
		in.Module, in.Root = mod, mod.Entry()
	}
	return in, nil
}

func Generate(target, input string, production bool) (map[string][]byte, error) {
	in, err := Open(target, input, production, "")
	if err != nil {
		return nil, err
	}
	return in.Generate()
}

func (in Input) Generate() (map[string][]byte, error) {
	if in.Module != nil {
		return gorails.GenerateModule(in.Module)
	}
	if in.Target == "to-rails" {
		return gorails.Generate(in.Root)
	}
	return toGo(in.Root, in.Production)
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
	source, err := ReadRails(dir)
	if err != nil {
		return nil, err
	}
	return source.Generate(dir, production)
}

// RailsSource keeps compilation and the independent audit of excluded
// declarations on the same snapshot of app/*.rb and its subdirectories.
type RailsSource map[string]string

func ReadRails(dir *os.Root) (RailsSource, error) {
	return (ruby.Scan{Suffix: ".rb", Optional: true}).Read(dir, "app")
}

func (source RailsSource) Generate(dir *os.Root, production bool) (map[string][]byte, error) {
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
