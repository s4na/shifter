package model

import (
	"go/ast"
	"strings"
)

// Expands reports whether a call supplies multiple arguments to another
// call. In particular, a single slice is one argument.
func (p *Program) Expands(arg ast.Expr) bool {
	c, ok := ast.Unparen(arg).(*ast.CallExpr)
	if !ok {
		return false
	}
	var decl *ast.FuncDecl
	switch f := ast.Unparen(c.Fun).(type) {
	case *ast.FuncLit:
		return f.Type.Results.NumFields() > 1
	case *ast.Ident:
		if p.Local(f) {
			sig := p.LocalSignature(f)
			return sig != nil && sig.Results.NumFields() > 1
		}
		decl = p.Functions[Key{Name: f.Name}]
	case *ast.SelectorExpr:
		if pkg := p.Package(f.X, false); pkg != "" {
			switch pkg + "." + f.Sel.Name {
			case "net.SplitHostPort", "reference.ParseNormalizedNamed", "template.ParseFS", "context.WithTimeout", "fmt.Fprint", "fmt.Fprintln", "fmt.Fprintf", "http.NewRequest", "http.NewRequestWithContext",
				"io.ReadAll", "io.WriteString", "json.Marshal", "mime.ParseMediaType", "strconv.Atoi", "strings.CutPrefix":
				return true
			}
			return false
		}
		owner := strings.TrimPrefix(p.Result(f.X, 0), "*")
		decl = p.Functions[Key{Owner: owner, Name: f.Sel.Name}]
		if decl == nil {
			switch f.Sel.Name {
			case "Exec", "ExecContext", "QueryContext", "BeginTx", "RowsAffected", "LastInsertId", "Result", "Do", "Write":
				return true
			}
		}
	}
	return decl != nil && decl.Type.Results.NumFields() > 1
}
