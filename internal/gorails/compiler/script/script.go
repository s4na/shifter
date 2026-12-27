// Package script assembles one Ruby program and its referenced constants.
package script

import (
	"fmt"
	"go/ast"
	"strings"

	"github.com/s4na/shifter/internal/gorails/compiler/model"
	"github.com/s4na/shifter/internal/gorails/compiler/schema"
)

type Script struct {
	program   *model.Program
	globals   strings.Builder
	constants map[string]bool
}

func New(p *model.Program) *Script {
	return &Script{program: p, constants: map[string]bool{}}
}

func (w *Script) Source(body, templates string) string {
	code := w.program.Descriptors() + "@globals = {}\n" + w.globals.String() + body
	code = strings.ReplaceAll(strings.TrimSuffix(code, "\n"), "\n", "\n    ")
	return "class ShiftedProgram\n  def initialize_types\n    " + code + "\n  end\nend\n" + templates
}

// Constant emits dependencies before their first use. Mark a declaration as
// pending before compiling the initializer to detect recursive references.
func (w *Script) Constant(id *ast.Ident, emit func(ast.Expr) string) string {
	name := id.Name
	if ready, ok := w.constants[name]; ok {
		if !ready {
			w.program.Reject(id, "cyclic global")
		}
		return "global(" + schema.Quote(name) + ")"
	}
	spec := w.program.Values[name]
	if spec == nil || len(spec.Values) != len(spec.Names) {
		w.program.Reject(id, "unresolved declaration")
	}
	w.constants[name] = false
	for i, n := range spec.Names {
		if n.Name != name {
			continue
		}
		if n.Obj == nil || n.Obj.Kind != ast.Con {
			w.program.Reject(id, "mutable package state")
		}
		val := emit(spec.Values[i])
		if spec.Type != nil {
			val = "cast(" + schema.Quote(w.program.Type(spec.Type)) + ", " + val + ")"
		}
		fmt.Fprintf(&w.globals, "@globals[%s] = %s\n", schema.Quote(name), val)
	}
	w.constants[name] = true
	return "global(" + schema.Quote(name) + ")"
}
