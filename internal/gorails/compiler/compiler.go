// Package compiler translates Go request handlers into Ruby lambdas. Only
// statically reachable declarations are emitted; the input is never built.
package compiler

import (
	"fmt"
	"go/ast"
	"strings"

	"github.com/s4na/shifter/internal/gorails/compiler/library"
	"github.com/s4na/shifter/internal/gorails/compiler/model"
	"github.com/s4na/shifter/internal/gorails/compiler/schema"
	"github.com/s4na/shifter/internal/gorails/startup"
)

type writer struct {
	*library.Policy
	body, globals  *strings.Builder
	serial, indent int
	variables      map[*ast.Object]string
	constants      map[string]bool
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
	return CompileServer(files, startup.Config{}, roots...)
}

func CompileServer(files map[string]string, cfg startup.Config, roots ...model.Key) (result string, err error) {
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(model.Issue)
			if !ok {
				panic(r)
			}
			result, err = "", e
		}
	}()
	p := model.Parse(files)
	if len(roots) > 0 {
		for _, key := range roots {
			if p.Functions[key] == nil {
				return "", model.Issue{Reason: "unknown handler factory"}
			}
		}
		p.Roots = roots
	}
	w := &writer{Policy: library.New(p, cfg), body: &strings.Builder{}, globals: &strings.Builder{}, variables: map[*ast.Object]string{}, constants: map[string]bool{}}
	for _, key := range p.Reachable() {
		decl := p.Functions[key]
		w.CheckFunction(decl)
		if mode := w.StringWriter(decl); mode != "" {
			w.line("(@string_writers ||= {})[" + quote(key.Owner) + "] = :" + mode)
		}
		callback := w.function(decl.Recv, decl.Type, decl.Body)
		w.line(ruby("register", quote(key.Owner), quote(key.Name), callback))
	}
	w.CheckWriterPromotion()
	code := p.Descriptors() + "@globals = {}\n" + w.globals.String() + w.body.String()
	code = strings.ReplaceAll(strings.TrimSuffix(code, "\n"), "\n", "\n    ")
	return "class ShiftedProgram\n  def initialize_types\n    " + code + "\n  end\nend\n" + w.TemplateRuntime(), nil
}

func (w *writer) constant(id *ast.Ident) string {
	name := id.Name
	if ready, ok := w.constants[name]; ok {
		if !ready {
			w.Reject(id, "cyclic global")
		}
		return ruby("global", quote(name))
	}
	spec := w.Values[name]
	if spec == nil || len(spec.Values) != len(spec.Names) {
		w.Reject(id, "unresolved declaration")
	}
	w.constants[name] = false
	for i, n := range spec.Names {
		if n.Name != name {
			continue
		}
		if n.Obj == nil || n.Obj.Kind != ast.Con {
			w.Reject(id, "mutable package state")
		}
		val := w.expr(spec.Values[i])
		if spec.Type != nil {
			val = ruby("cast", quote(w.Type(spec.Type)), val)
		}
		fmt.Fprintf(w.globals, "@globals[%s] = %s\n", quote(name), val)
	}
	w.constants[name] = true
	return ruby("global", quote(name))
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
