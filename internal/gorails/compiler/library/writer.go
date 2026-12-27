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
		typ := field.Type
		seen := map[string]bool{}
		for {
			id, ok := ast.Unparen(typ).(*ast.Ident)
			if !ok || !p.Aliases[id.Name] {
				break
			}
			if seen[id.Name] {
				p.Reject(field, "cyclic type alias")
			}
			seen[id.Name] = true
			typ = p.Named[id.Name]
		}
		if _, unknown := ast.Unparen(typ).(*ast.SelectorExpr); unknown {
			p.Reject(field, "unknown string writer signature")
		}
		id, ok := ast.Unparen(typ).(*ast.Ident)
		if !ok || id.Name != expected[i] || p.Named[id.Name] != nil {
			return false
		}
	}
	return true
}

// Embedded concrete writers can promote methods through several paths.
// Until the receiver is unambiguous, do not fall back to a raw byte write.
func (p *Policy) CheckWriterPromotion() {
	if p.stringWrite == nil {
		return
	}
	// Unlike a defined string, an alias keeps the original method set.
	// Only local aliases ending in a predeclared type can be flattened here.
	for name, isAlias := range p.Aliases {
		if !isAlias {
			continue
		}
		id, ok := ast.Unparen(p.Named[name]).(*ast.Ident)
		if !ok || p.Named[id.Name] != nil && !p.Aliases[id.Name] {
			p.Reject(p.stringWrite, "unsupported writer type alias")
		}
	}
	for key := range p.Functions {
		if key.Name == "WriteString" && key.Owner != "" {
			if _, ok := p.Named[key.Owner].(*ast.StructType); !ok {
				p.Reject(p.stringWrite, "expected a struct string writer")
			}
		}
	}
	p.EachStruct(func(st *ast.StructType) {
		for _, field := range st.Fields.List {
			if len(field.Names) != 0 {
				continue
			}
			sel, ok := ast.Unparen(field.Type).(*ast.SelectorExpr)
			if !ok || p.Package(sel.X, true) != "http" || sel.Sel.Name != "ResponseWriter" {
				p.Reject(p.stringWrite, "unsupported embedded string writer")
			}
		}
	})
}
