package modcheck

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strconv"
	"strings"
)

const modulePath = "github.com/s4na/shifter"

func (a *analysis) analyzeGo(dir string, files map[string][]byte) error {
	set := token.NewFileSet()
	var nodes []*ast.File
	for _, name := range slices.Sorted(maps.Keys(files)) {
		file, err := parser.ParseFile(set, name, files[name], parser.SkipObjectResolution|parser.ParseComments)
		if err != nil {
			return err
		}
		if err := a.collectEmbedded(dir, file); err != nil {
			return err
		}
		nodes = append(nodes, file)
		a.module(dir, name, a.Files[name])
		for _, imp := range file.Imports {
			target, _ := strconv.Unquote(imp.Path.Value)
			switch {
			case target == modulePath:
				a.imports.connect(dir, ".")
			case strings.HasPrefix(target, modulePath+"/"):
				a.imports.connect(dir, strings.TrimPrefix(target, modulePath+"/"))
			}
		}
	}
	// Resolve local objects only. External names may stay unresolved, so the
	// declaration graph is a lower bound. Build and vet check types separately.
	info := types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}
	config := types.Config{Error: func(error) {}}
	config.Check(dir, set, nodes, &info)
	decls := map[types.Object]ast.Node{}
	for _, file := range nodes {
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				obj := info.Defs[d.Name]
				if obj == nil {
					continue
				}
				decls[obj] = d
				start, end := set.PositionFor(d.Pos(), false), set.PositionFor(d.End(), false)
				key := start.Filename + ":" + obj.Id()
				if fn, ok := obj.(*types.Func); ok {
					key = start.Filename + ":" + fn.FullName()
				}
				a.Functions[key] = max(a.Functions[key], end.Line-start.Line+1)
			case *ast.GenDecl:
				collectSpecs(decls, d, info)
			}
		}
	}
	connectReferences(a.declarations[dir], decls, info)
	return nil
}

func collectSpecs(decls map[types.Object]ast.Node, d *ast.GenDecl, info types.Info) {
	for _, spec := range d.Specs {
		switch s := spec.(type) {
		case *ast.TypeSpec:
			if obj := info.Defs[s.Name]; obj != nil {
				decls[obj] = s
			}
		case *ast.ValueSpec:
			for _, id := range s.Names {
				if obj := info.Defs[id]; obj != nil && id.Name != "_" {
					decls[obj] = s
				}
			}
		}
	}
}

func connectReferences(g graph, decls map[types.Object]ast.Node, info types.Info) {
	// Object positions distinguish methods with the same name and shadowing.
	key := func(obj types.Object) string { return strconv.Itoa(int(obj.Pos())) }
	for obj, decl := range decls {
		from := key(obj)
		g.add(from)
		ast.Inspect(decl, func(node ast.Node) bool {
			id, ok := node.(*ast.Ident)
			if !ok {
				return true
			}
			to := info.Uses[id]
			if _, ok := decls[to]; ok {
				g.connect(from, key(to))
				g.connect(key(to), from)
			}
			return true
		})
	}
}
