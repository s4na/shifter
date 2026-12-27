// Package native compiles HTTP applications between Rails and Go.
// No generated endpoint requires a user-supplied implementation.
package native

import (
	"fmt"
	"go/format"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/s4na/shifter/internal/gorails"
	"github.com/s4na/shifter/internal/native/compiler"
	"github.com/s4na/shifter/internal/native/schema"
	"github.com/s4na/shifter/internal/native/server"
	"github.com/s4na/shifter/internal/routes"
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
	registry, err := discovery.RailsRoutes(input, production)
	if err != nil {
		return nil, err
	}
	// Unlike the routes command, native always needs an output directory.
	if n := len(registry.Report.Issues); n > 0 {
		return nil, fmt.Errorf("未対応のルート宣言が %d 件あります。shifter routes to-go 入力ディレクトリ で内容を確認してください", n)
	}
	mux, err := router.Generate("to-go", registry.Report, false)
	if err != nil {
		return nil, err
	}
	bindings, actions, err := bind(registry)
	if err != nil {
		return nil, err
	}
	functions, err := compiler.CompileRoutes(source, actions)
	if err != nil {
		return nil, err
	}
	ddl, err := compileSchema(dir)
	if err != nil {
		return nil, err
	}
	out := server.Files(ddl)
	out["shifter-native.json"] = fmt.Appendf(nil, "{\"format\":\"shifter-native-v1\",\"target\":\"to-go\",\"routes\":%d}\n", len(registry.Routes))
	for file, data := range mux {
		out["shifted/"+file] = data
	}
	out["actions.go"], err = format.Source([]byte("package main\n\n" + bindings + "\n" + functions))
	if err != nil {
		return nil, fmt.Errorf("invalid generated declarations")
	}
	return out, nil
}

func bind(registry routes.Registry) (string, map[string]string, error) {
	actions := map[string]string{}
	seen := map[string]bool{}
	var out strings.Builder
	out.WriteString("var bindings = map[string]binding{\n")
	for _, r := range registry.Routes {
		key := r.Method + " " + r.Path
		if seen[key] {
			return "", nil, fmt.Errorf("ambiguous registration at line %d", r.Line)
		}
		seen[key] = true
		if reply, ok := registry.Rack[r.Target]; ok {
			fmt.Fprintf(&out, "%q: {status:%d,media:%q,text:%q},\n", key, reply.Status, reply.ContentType, reply.Body)
			continue
		}
		path, action, ok := strings.Cut(r.Target, "#")
		if !ok || action == "" {
			return "", nil, fmt.Errorf("expected controller action at line %d", r.Line)
		}
		parts := strings.Split(path, "/")
		for i, part := range parts {
			var class strings.Builder
			for word := range strings.SplitSeq(part, "_") {
				if word == "" || word[0] < 'a' || word[0] > 'z' {
					return "", nil, fmt.Errorf("unsupported controller name at line %d", r.Line)
				}
				class.WriteString(strings.ToUpper(word[:1]) + word[1:])
			}
			parts[i] = class.String()
		}
		owner := strings.Join(parts, "::") + "Controller"
		actions[r.Target] = owner
		paths := slices.Sorted(maps.Keys(r.Defaults))
		for part := range strings.SplitSeq(r.Path, "/") {
			if i := strings.IndexAny(part, ":*"); i >= 0 {
				paths = append(paths, part[i+1:])
			}
		}
		if r.PathStyle == routes.RailsFormat {
			paths = append(paths, "format")
		}
		fmt.Fprintf(&out, "%q: {owner:%q,action:%q,paths:%#v},\n", key, owner, action, paths)
	}
	out.WriteString("}\n")
	return out.String(), actions, nil
}

func compileSchema(dir *os.Root) ([]byte, error) {
	const file = "db/schema.rb"
	files, err := (ruby.Scan{Suffix: ".rb", Optional: true}).Read(dir, file)
	if err != nil {
		return nil, err
	}
	if source, ok := files[file]; ok {
		return schema.Compile(source)
	}
	return nil, nil
}
