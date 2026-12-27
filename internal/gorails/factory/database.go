package factory

import "go/ast"

// The host has one configured connection. Do not silently substitute it for
// multiple independent databases on the handler's receiver.
func multipleDatabases(files []*ast.File, owner string) bool {
	if owner == "" {
		return false
	}
	for _, file := range files {
		names := imports(file)
		for _, decl := range file.Decls {
			group, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range group.Specs {
				typ, ok := spec.(*ast.TypeSpec)
				if !ok || typ.Name.Name != owner {
					continue
				}
				st, ok := typ.Type.(*ast.StructType)
				return ok && databaseFields(st, names) > 1
			}
		}
	}
	return false
}

func databaseFields(st *ast.StructType, names map[string]string) int {
	count := 0
	for _, field := range st.Fields.List {
		ptr, ok := ast.Unparen(field.Type).(*ast.StarExpr)
		if !ok {
			continue
		}
		target, ok := ast.Unparen(ptr.X).(*ast.SelectorExpr)
		if !ok || target.Sel.Name != "DB" {
			continue
		}
		if pkg, ok := target.X.(*ast.Ident); ok && names[pkg.Name] == "database/sql" {
			count += max(1, len(field.Names))
		}
	}
	return count
}
