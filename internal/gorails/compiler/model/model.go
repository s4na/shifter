// Package model indexes Go declarations without loading packages or executing
// initializers. The emitter requests descriptors only for types it encounters.
package model

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/s4na/shifter/internal/gorails/compiler/diagnostic"
	"github.com/s4na/shifter/internal/gorails/compiler/schema"
	"github.com/s4na/shifter/internal/gorails/linker"
	"github.com/s4na/shifter/internal/gorails/module"
)

type Key struct{ Owner, Name string }
type Program struct {
	Files         *token.FileSet
	Functions     map[Key]*ast.FuncDecl
	Values        map[string]*ast.ValueSpec
	Named         map[string]ast.Expr
	Aliases       map[string]bool
	Roots         []Key
	imports       map[*ast.Ident]string
	locals        map[*ast.Object]string
	constantTypes map[*ast.Object]string
	types         schema.Table
	anonymous     map[*ast.StructType]string
}

func (p *Program) Reject(n ast.Node, reason string) {
	panic(diagnostic.Issue{At: n.Pos(), Line: p.Files.PositionFor(n.Pos(), false).Line, Reason: reason})
}

func Parse(files map[string]string, roots ...Key) *Program {
	return ParseModule(files, nil, roots...)
}

func ParseModule(files map[string]string, src *module.Module, roots ...Key) *Program {
	pos := token.NewFileSet()
	var parsed []*ast.File
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(pos, "", files[name], parser.ParseComments)
		if err != nil {
			panic(diagnostic.Issue{Reason: "invalid Go source"})
		}
		parsed = append(parsed, file)
	}
	plan := linker.Bind(pos, parsed, src)
	if plan.Unsafe > 0 {
		panic(diagnostic.Issue{Reason: "unverified local dependency or initialization"})
	}
	p := index(pos, plan.Files, false)
	if len(p.Roots) == 0 {
		panic(diagnostic.Issue{Reason: "no handler registrations"})
	}
	if len(roots) > 0 {
		for _, key := range roots {
			if p.Functions[key] == nil {
				panic(diagnostic.Issue{Reason: "unknown handler factory"})
			}
		}
		p.Roots = roots
	}
	return p
}

// Isolated shares only the immutable declaration index. In particular a failed
// type description must not leave a partially built record in the next check.
func (p Program) Isolated() *Program {
	p.locals = map[*ast.Object]string{}
	p.constantTypes = nil
	p.types = schema.Table{}
	p.anonymous = map[*ast.StructType]string{}
	return &p
}

// Inspect indexes resolved syntax trees for per-declaration diagnostics.
// The caller reports package initializers separately.
func Inspect(pos *token.FileSet, files []*ast.File) *Program {
	return index(pos, files, true)
}

func index(pos *token.FileSet, files []*ast.File, inspect bool) *Program {
	p := Program{
		Files: pos, Functions: map[Key]*ast.FuncDecl{}, Values: map[string]*ast.ValueSpec{}, Named: map[string]ast.Expr{}, Aliases: map[string]bool{},
		imports: map[*ast.Ident]string{},
	}
	var pkg string
	main := false
	for _, file := range files {
		if file == nil || file.Scope == nil {
			panic(diagnostic.Issue{Reason: "expected resolved Go declarations"})
		}
		if pkg != "" && pkg != file.Name.Name {
			p.Reject(file, "multiple packages")
		}
		pkg = file.Name.Name
		p.indexImports(file)
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch spec := s.(type) {
					case *ast.TypeSpec:
						if _, ok := p.Named[spec.Name.Name]; ok {
							p.Reject(spec, "duplicate type")
						}
						p.Named[spec.Name.Name] = spec.Type
						p.Aliases[spec.Name.Name] = spec.Assign.IsValid()
					case *ast.ValueSpec:
						for _, id := range spec.Names {
							if id.Name == "_" {
								continue
							}
							if p.Values[id.Name] != nil {
								p.Reject(id, "duplicate global")
							}
							p.Values[id.Name] = spec
						}
					}
				}
			case *ast.FuncDecl:
				k := Key{Name: d.Name.Name}
				if d.Recv != nil {
					if len(d.Recv.List) != 1 {
						p.Reject(d, "invalid receiver list")
					}
					k.Owner = receiver(d.Recv.List[0].Type)
					if k.Owner == "" {
						p.Reject(d, "invalid receiver")
					}
				}
				if k.Owner == "" && k.Name == "init" {
					if inspect {
						continue
					}
					p.Reject(d, "package initializer")
				}
				if p.Functions[k] != nil {
					p.Reject(d, "duplicate function")
				}
				p.Functions[k] = d
				if registers(d) {
					if k == (Key{Name: "main"}) {
						main = true
					} else {
						p.Roots = append(p.Roots, k)
					}
				}
			}
		}
	}
	if len(p.Roots) == 0 && main {
		p.Roots = []Key{{Name: "main"}}
	}
	return p.Isolated()
}

func receiver(e ast.Expr) string {
	switch n := ast.Unparen(e).(type) {
	case *ast.Ident:
		return n.Name
	case *ast.StarExpr:
		return receiver(n.X)
	}
	return ""
}

func registers(d *ast.FuncDecl) bool {
	if d.Body == nil {
		return false
	}
	found := false
	ast.Inspect(d.Body, func(node ast.Node) bool {
		if c, ok := node.(*ast.CallExpr); ok {
			if sel, ok := c.Fun.(*ast.SelectorExpr); ok && (sel.Sel.Name == "HandleFunc" || sel.Sel.Name == "Handle") {
				found = true
			}
		}
		return !found
	})
	return found
}

func text(s string) string {
	v, err := strconv.Unquote(s)
	if err != nil {
		panic(diagnostic.Issue{Reason: "invalid Go string"})
	}
	return v
}

func (p *Program) indexImports(f *ast.File) {
	names := map[string]string{}
	for _, imp := range f.Imports {
		full := text(imp.Path.Value)
		base := path.Base(full)
		if full == "github.com/redis/go-redis/v9" {
			base = "redis"
		}
		if imp.Name != nil {
			base = imp.Name.Name
		}
		if base == "." {
			p.Reject(imp, "dot import")
		}
		if base == "_" {
			continue
		}
		if _, ok := names[base]; ok {
			p.Reject(imp, "ambiguous import")
		}
		names[base] = full
	}
	for _, id := range f.Unresolved {
		if full := names[id.Name]; full != "" {
			p.imports[id] = full
		}
	}
}

// Package returns a canonical name even when the import is renamed. Unknown
// external types can be opaque fields, but cannot provide executable code.
func (p *Program) Package(x ast.Expr, opaque bool) string {
	id, ok := x.(*ast.Ident)
	if !ok {
		return ""
	}
	full := p.imports[id]
	switch full {
	case "":
		return ""
	case "github.com/redis/go-redis/v9":
		return "redis"
	case "github.com/distribution/reference", "text/template", "log/slog", "os", "net", "bytes", "context", "crypto/sha256", "database/sql", "encoding/json", "errors", "fmt", "io", "log", "mime", "net/http", "net/url", "strconv", "strings", "time", "math", "sort", "slices":
		return path.Base(full)
	}
	if !opaque {
		p.Reject(id, "unknown package")
	}
	// An unknown import path such as "sql" must not obtain the driver
	// descriptor reserved for the standard library's "database/sql".
	return "@external:" + full
}

func (p *Program) Local(id *ast.Ident) bool {
	if id.Obj == nil {
		return false
	}
	if spec, ok := id.Obj.Decl.(*ast.ValueSpec); ok && spec == p.Values[id.Name] {
		return false
	}
	return id.Obj.Kind == ast.Var || id.Obj.Kind == ast.Con
}

// Reachable conservatively includes same-named methods selected through
// interfaces. Leave disconnected command-line helpers out of the program.
func (p *Program) Reachable() []Key {
	queue := slices.Clone(p.Roots)
	seen := map[Key]bool{}
	methods := map[string][]Key{}
	for key := range p.Functions {
		if key.Owner != "" {
			methods[key.Name] = append(methods[key.Name], key)
		}
	}
	for _, list := range methods {
		slices.SortFunc(list, func(a, b Key) int { return strings.Compare(a.Owner, b.Owner) })
	}
	var out []Key
	for len(queue) > 0 {
		k := queue[0]
		queue = queue[1:]
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, k)
		f := p.Functions[k]
		if f.Body == nil {
			p.Reject(f, "missing function body")
		}
		fields := map[*ast.Ident]bool{}
		ast.Inspect(f.Body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.SelectorExpr:
				fields[x.Sel] = true
				pkg := p.Package(x.X, true)
				if pkg == "" {
					queue = append(queue, methods[x.Sel.Name]...)
				}
				switch pkg + "." + x.Sel.Name {
				case "http.Error", "http.NotFound", "http.Redirect", "fmt.Fprint", "fmt.Fprintln", "fmt.Fprintf", "json.NewEncoder", "io.WriteString", ".ExecuteTemplate":
					for _, name := range []string{"Write", "Header", "WriteHeader", "WriteString"} {
						queue = append(queue, methods[name]...)
					}
				}
			case *ast.KeyValueExpr:
				if id, ok := x.Key.(*ast.Ident); ok {
					fields[id] = true
				}
			case *ast.Ident:
				key := Key{Name: x.Name}
				if !fields[x] && p.imports[x] == "" && !p.Local(x) && p.Functions[key] != nil {
					queue = append(queue, key)
				}
			}
			return true
		})
	}
	return out
}
