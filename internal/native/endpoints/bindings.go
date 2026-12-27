// Package endpoints resolves the action, verb and view for each Rails route.
package endpoints

import (
	"fmt"
	"go/format"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/s4na/shifter/internal/native/browser"
	"github.com/s4na/shifter/internal/native/compiler"
	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/source/ruby"
)

type Catalog struct {
	Owners   map[string]string
	Layouts  map[string]bool
	methods  map[string][]string
	views    map[string]browser.View
	bindings string
}

// Resolve shares binding checks and implicit response candidates with the audit.
func Resolve(dir *os.Root, registry routes.Registry, rules string) (*Catalog, error) {
	bindings, actions, err := bind(registry, rules)
	if err != nil {
		return nil, err
	}
	views, err := browser.Lookup(dir, actions)
	if err != nil {
		return nil, err
	}
	c := &Catalog{Owners: actions, bindings: bindings, views: views, Layouts: map[string]bool{}, methods: map[string][]string{}}
	for binding, v := range views {
		c.Layouts[binding] = v.Layout
	}
	for _, route := range registry.Routes {
		c.methods[route.Target] = append(c.methods[route.Target], route.Method)
	}
	return c, nil
}

// Compile keeps the selected views and the corresponding actions together.
func (c *Catalog) Compile(source map[string]string, rules string) (actions, views []byte, err error) {
	result, err := compiler.CompileViews(source, c.Owners, rules, c.methods, c.Layouts)
	if err != nil {
		return nil, nil, err
	}
	actions, err = format.Source([]byte("package main\n\n" + c.bindings + "\n" + result.Source))
	if err != nil {
		return nil, nil, fmt.Errorf("invalid generated declarations")
	}
	views, err = browser.Emit(c.views, result.Views)
	if err != nil {
		return nil, nil, err
	}
	return actions, views, nil
}

// bind builds the exact dispatch table used by generation and the offline audit.
func bind(registry routes.Registry, rules string) (string, map[string]string, error) {
	names, err := controllerNames(registry, rules)
	if err != nil {
		return "", nil, err
	}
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
		if names != nil {
			owner = names[path]
			if owner == "" {
				return "", nil, fmt.Errorf("unresolved controller inflection")
			}
		}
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

func controllerNames(registry routes.Registry, rules string) (map[string]string, error) {
	if rules == "" {
		return nil, nil
	}
	paths := map[string]bool{}
	for _, r := range registry.Routes {
		if _, ok := registry.Rack[r.Target]; ok {
			continue
		}
		name, _, _ := strings.Cut(r.Target, "#")
		paths[name] = true
	}
	const resolve = `
require "json"
rules, paths = JSON.parse(STDIN.read)
StaticInflections.read(rules)
puts JSON.generate(paths.to_h { |path| [path, ActiveSupport::Inflector.camelize(path) + "Controller"] })
`
	return ruby.Parse[map[string]string]("controller names", ruby.InflectionsReader()+resolve, []any{rules, slices.Sorted(maps.Keys(paths))})
}
