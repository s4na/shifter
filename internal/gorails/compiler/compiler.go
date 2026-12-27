// Package compiler translates Go request handlers into Ruby lambdas. Only
// statically reachable declarations are emitted; the input is never built.
package compiler

import (
	"fmt"
	"go/ast"
	"go/token"
	"strings"

	"github.com/s4na/shifter/internal/gorails/compiler/diagnostic"
	"github.com/s4na/shifter/internal/gorails/compiler/library"
	"github.com/s4na/shifter/internal/gorails/compiler/model"
	"github.com/s4na/shifter/internal/gorails/compiler/schema"
	"github.com/s4na/shifter/internal/gorails/compiler/script"
	"github.com/s4na/shifter/internal/gorails/module"
	"github.com/s4na/shifter/internal/gorails/startup"
)

type writer struct {
	*library.Policy
	script         *script.Script
	body           *strings.Builder
	serial, indent int
	variables      map[*ast.Object]string
	deferred       string
	results        []string
}

func quote(s string) string                 { return schema.Quote(s) }
func join(items []string) string            { return strings.Join(items, ", ") }
func ruby(fn string, args ...string) string { return fn + "(" + join(args) + ")" }
func (w *writer) line(code string)          { w.body.WriteString(strings.Repeat("  ", w.indent) + code + "\n") }
func (w *writer) open(header string)        { w.line(header); w.indent++ }
func (w *writer) next(header string)        { w.indent--; w.open(header) }
func (w *writer) end()                      { w.indent--; w.line("end") }
func (w *writer) fresh() string             { w.serial++; return fmt.Sprintf("v%d", w.serial) }

func (w *writer) local(id *ast.Ident) string {
	if id.Name == "_" {
		return w.fresh()
	}
	if !w.Local(id) {
		w.Reject(id, "unknown local variable")
	}
	if w.variables[id.Obj] == "" {
		w.variables[id.Obj] = w.fresh()
	}
	return w.variables[id.Obj]
}

// Compile emits reachable declarations starting at the specified factories.
// Without explicit roots, compile the functions with direct registrations.
func Compile(files map[string]string, roots ...model.Key) (string, error) {
	return CompileServer(files, startup.Config{}, nil, roots...)
}

func CompileServer(files map[string]string, cfg startup.Config, src *module.Module, roots ...model.Key) (result string, err error) {
	defer diagnostic.Catch(&err)
	p := model.ParseModule(files, src, roots...)
	w := newWriter(p, cfg)
	for _, key := range p.Reachable() {
		w.register(key, p.Functions[key])
	}
	w.CheckWriterPromotion()
	return w.script.Source(w.body.String(), w.TemplateRuntime()), nil
}

func newWriter(p *model.Program, cfg startup.Config) *writer {
	return &writer{
		Policy: library.New(p, cfg), script: script.New(p),
		body: &strings.Builder{}, variables: map[*ast.Object]string{},
	}
}

func (w *writer) register(key model.Key, decl *ast.FuncDecl) {
	w.CheckFunction(decl)
	if mode := w.StringWriter(decl); mode != "" {
		w.line("(@string_writers ||= {})[" + quote(key.Owner) + "] = :" + mode)
	}
	callback := w.function(decl.Recv, decl.Type, decl.Body)
	w.line(ruby("register", quote(key.Owner), quote(key.Name), callback))
}

// Checker inspects each declaration in isolation, without proving reachability
// or following callees. Pass resolved files and their original declarations.
// For a capture-free literal, supply only its original Type and Body.
func Checker(pos *token.FileSet, files []*ast.File, cfg startup.Config) (check func(*ast.FuncDecl) error, err error) {
	defer diagnostic.Catch(&err)
	if pos == nil || len(files) == 0 {
		return nil, diagnostic.Issue{Reason: "missing Go package"}
	}
	p := model.Inspect(pos, files)
	keys := map[*ast.FuncDecl]model.Key{}
	literals := map[*ast.FuncType]*ast.BlockStmt{}
	for key, decl := range p.Functions {
		keys[decl] = key
	}
	for _, file := range files {
		for node := range ast.Preorder(file) {
			if f, ok := node.(*ast.FuncLit); ok {
				literals[f.Type] = f.Body
			}
		}
	}
	return func(fn *ast.FuncDecl) (err error) {
		defer diagnostic.Catch(&err)
		if fn == nil || fn.Body == nil {
			return diagnostic.Issue{Reason: "missing function body"}
		}
		key, ok := keys[fn]
		if !ok {
			if fn.Name != nil || fn.Recv != nil || literals[fn.Type] != fn.Body {
				return diagnostic.Issue{Reason: "unknown declaration"}
			}
			fn = &ast.FuncDecl{Name: ast.NewIdent("_"), Type: fn.Type, Body: fn.Body}
		}
		w := newWriter(p.Isolated(), cfg)
		w.register(key, fn)
		w.CheckWriterPromotion()
		return nil
	}, nil
}

func (w *writer) parameters(fields *ast.FieldList, param, receiver bool) []string {
	if fields == nil {
		return nil
	}
	var names []string
	for _, field := range fields.List {
		typ := w.Type(field.Type)
		_, variadic := field.Type.(*ast.Ellipsis)
		if len(field.Names) == 0 {
			if param {
				name := w.fresh()
				if variadic {
					name = "*" + name
				}
				names = append(names, name)
			}
			continue
		}
		for _, id := range field.Names {
			name := w.local(id)
			w.Bind(id, typ)
			if variadic {
				w.line(name + " = " + ruby("variadic_values", name, quote(typ)))
				name = "*" + name
			} else if !param {
				w.line(name + " = " + ruby("zero", quote(typ)))
			} else if receiver && strings.HasPrefix(typ, "*") {
				// A factory can be invoked from the Rack host with a fresh Row.
				w.line(name + " = " + ruby("receiver_ref", quote(typ[1:]), name))
			} else if w.CopyByValue(typ) {
				source := name
				if receiver {
					source = ruby("deref", source)
				}
				w.line(name + " = " + ruby("copy_value", source, quote(typ)))
			}
			names = append(names, name)
		}
	}
	return names
}

func (w *writer) function(recv *ast.FieldList, sig *ast.FuncType, body *ast.BlockStmt) string {
	saved, deferred, results := w.body, w.deferred, w.results
	w.body = &strings.Builder{}
	w.indent++
	args := append(w.parameters(recv, true, true), w.parameters(sig.Params, true, false)...)
	w.results = w.parameters(sig.Results, false, false)
	w.deferred = ""
	ast.Inspect(body, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.DeferStmt:
			w.deferred = w.fresh()
			return false
		}
		return w.deferred == ""
	})
	if w.deferred != "" {
		if len(w.results) > 0 {
			w.Reject(body, "defer with named results")
		}
		w.line(w.deferred + " = []")
		w.open("begin")
	}
	w.block(body)
	w.line("nil")
	if w.deferred != "" {
		w.next("ensure")
		w.line(w.deferred + ".reverse_each(&:call)")
		w.end()
	}
	w.indent--
	callback := "->(" + join(args) + ") {\n" + w.body.String() + strings.Repeat("  ", w.indent) + "}"
	w.body, w.deferred, w.results = saved, deferred, results
	return callback
}
