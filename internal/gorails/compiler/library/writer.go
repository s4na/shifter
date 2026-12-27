package library

import "go/ast"

// io.WriteString checks the dynamic type against io.StringWriter. A method
// with the same name and a different signature must not intercept writes.
func (p *Policy) StringWriter(fn *ast.FuncDecl) string {
	if fn.Recv == nil || fn.Name.Name != "WriteString" || !p.matches(fn.Type.Params, "string") || !p.matches(fn.Type.Results, "int", "error") {
		return ""
	}
	if _, ok := ast.Unparen(fn.Recv.List[0].Type).(*ast.StarExpr); ok {
		return "pointer"
	}
	return "value"
}

func (p *Policy) matches(fields *ast.FieldList, expected ...string) bool {
	if fields == nil || len(fields.List) != len(expected) || fields.NumFields() != len(expected) {
		return false
	}
	for i, field := range fields.List {
		id, ok := ast.Unparen(field.Type).(*ast.Ident)
		if !ok || id.Name != expected[i] || p.Named[id.Name] != nil {
			return false
		}
	}
	return true
}
