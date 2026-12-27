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
			sig := w.LocalSignature(f)
			return sig != nil && sig.Results.NumFields() > 1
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
