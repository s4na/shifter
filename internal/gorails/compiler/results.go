package compiler

import (
	"go/ast"
	"strings"

	"github.com/s4na/shifter/internal/gorails/compiler/model"
)

// A call supplying all the arguments to another call expands only when it
// returns multiple values. In particular, a single slice is one argument.
func (w *writer) expands(arg ast.Expr) bool {
	c, ok := ast.Unparen(arg).(*ast.CallExpr)
	if !ok {
		return false
	}
	var decl *ast.FuncDecl
	switch f := ast.Unparen(c.Fun).(type) {
	case *ast.FuncLit:
		return f.Type.Results.NumFields() > 1
	case *ast.Ident:
		if w.Local(f) {
			return localTuple(f)
		}
		decl = w.Functions[model.Key{Name: f.Name}]
	case *ast.SelectorExpr:
		if pkg := w.Package(f.X, false); pkg != "" {
			switch pkg + "." + f.Sel.Name {
			case "context.WithTimeout", "fmt.Fprint", "fmt.Fprintln", "fmt.Fprintf", "http.NewRequest", "http.NewRequestWithContext",
				"io.ReadAll", "io.WriteString", "json.Marshal", "mime.ParseMediaType", "strconv.Atoi", "strings.CutPrefix":
				return true
			}
			return false
		}
		owner := strings.TrimPrefix(w.Result(f.X, 0), "*")
		decl = w.Functions[model.Key{Owner: owner, Name: f.Sel.Name}]
		if decl == nil {
			switch f.Sel.Name {
			case "Exec", "ExecContext", "QueryContext", "BeginTx", "RowsAffected", "LastInsertId", "Result", "Do", "Write":
				return true
			}
		}
	}
	return decl != nil && decl.Type.Results.NumFields() > 1
}

func localTuple(f *ast.Ident) bool {
	var expr ast.Expr
	switch def := f.Obj.Decl.(type) {
	case *ast.Field:
		expr = def.Type
	case *ast.ValueSpec:
		expr = def.Type
		if expr == nil && len(def.Values) == 1 {
			expr = def.Values[0]
		}
	case *ast.AssignStmt:
		if len(def.Rhs) == 1 {
			expr = def.Rhs[0]
		}
	}
	switch fn := ast.Unparen(expr).(type) {
	case *ast.FuncType:
		return fn.Results.NumFields() > 1
	case *ast.FuncLit:
		return fn.Type.Results.NumFields() > 1
	}
	return false
}
