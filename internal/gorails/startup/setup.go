// Package startup checks the inert parts of a Go server's main function.
// Keep registration discovery independent of generated runtime behavior.
package startup

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strconv"

	"github.com/s4na/shifter/internal/gorails/assets"
)

type Config struct {
	Logging bool
	Bundle  assets.Bundle
	// Prefix counts checked statements preserved in the generated factory.
	Prefix int
}

type checker struct{ info *types.Info }

func (v checker) obj(x ast.Expr) types.Object {
	id, _ := ast.Unparen(x).(*ast.Ident)
	return v.info.Uses[id]
}

func (v checker) symbol(x ast.Expr, path, method string) bool {
	sel, ok := ast.Unparen(x).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != method {
		return false
	}
	pkg, ok := v.obj(sel.X).(*types.PkgName)
	return ok && pkg.Imported().Path() == path
}

func (v checker) call(x ast.Expr, path, name string, n int) *ast.CallExpr {
	c, ok := ast.Unparen(x).(*ast.CallExpr)
	if !ok || c.Ellipsis.IsValid() || len(c.Args) != n || !v.symbol(c.Fun, path, name) {
		return nil
	}
	return c
}

func expression(stmt ast.Stmt) ast.Expr {
	if s, ok := stmt.(*ast.ExprStmt); ok {
		return s.X
	}
	return nil
}

func literal(x ast.Expr) (string, bool) {
	b, ok := ast.Unparen(x).(*ast.BasicLit)
	if !ok || b.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(b.Value)
	return s, err == nil
}

// Prepare edits only a verified listener address and an unreachable parse
// error guard. The logger and template binding still run before registrations.
func Prepare(root string, files []*ast.File, pos *token.FileSet, info *types.Info) (Config, error) {
	bundles, err := assets.Load(root, files, pos)
	if err != nil {
		return Config{}, err
	}
	v := checker{info}
	var cfg Config
	found := false
	for _, file := range files {
		for _, decl := range file.Decls {
			f, ok := decl.(*ast.FuncDecl)
			if !ok || f.Recv != nil || f.Name.Name != "main" || f.Body == nil {
				continue
			}
			if found {
				return Config{}, fmt.Errorf("duplicate main function")
			}
			found = true
			body := f.Body.List
			if len(body) < 2 {
				continue
			}
			if v.logger(body[0]) {
				cfg.Logging = true
				cfg.Prefix++
			}
			if len(bundles) > 0 {
				bundle, ok := v.parsed(body[cfg.Prefix:], bundles)
				if !ok {
					return Config{}, fmt.Errorf("expected an embedded template set with a checked parse result")
				}
				cfg.Bundle = bundle
				cfg.Prefix++
				body = append(body[:cfg.Prefix], body[cfg.Prefix+1:]...)
			}
			f.Body.List = v.listener(body)
		}
	}
	if len(bundles) > 0 && cfg.Bundle.Pattern == "" {
		return Config{}, fmt.Errorf("unbound embedded templates")
	}
	return cfg, nil
}

func (v checker) logger(stmt ast.Stmt) bool {
	c := v.call(expression(stmt), "log/slog", "SetDefault", 1)
	if c == nil {
		return false
	}
	logger := v.call(c.Args[0], "log/slog", "New", 1)
	if logger == nil {
		return false
	}
	h := v.call(logger.Args[0], "log/slog", "NewJSONHandler", 2)
	return h != nil && v.symbol(h.Args[0], "os", "Stderr") && v.obj(h.Args[1]) == types.Universe.Lookup("nil")
}

// Accept one immutable bundle. Do not turn arbitrary panics or other error
// handling into dead code. Successful static parsing is the precondition.
func (v checker) parsed(body []ast.Stmt, bundles map[string]assets.Bundle) (assets.Bundle, bool) {
	var none assets.Bundle
	if len(body) < 4 || len(bundles) != 1 {
		return none, false
	}
	a, ok := body[0].(*ast.AssignStmt)
	if !ok || a.Tok != token.DEFINE || len(a.Lhs) != 2 || len(a.Rhs) != 1 {
		return none, false
	}
	parse := v.call(a.Rhs[0], "text/template", "ParseFS", 2)
	if parse == nil {
		return none, false
	}
	fs, ok := v.obj(parse.Args[0]).(*types.Var)
	if !ok || fs.Pkg() == nil || fs.Parent() != fs.Pkg().Scope() {
		return none, false
	}
	b := bundles[fs.Name()]
	pattern, ok := literal(parse.Args[1])
	if !ok || pattern == "" || pattern != b.Pattern {
		return none, false
	}
	id, _ := a.Lhs[1].(*ast.Ident)
	errVar := v.info.Defs[id]
	guard, ok := body[1].(*ast.IfStmt)
	if !ok || guard.Init != nil || guard.Else != nil || len(guard.Body.List) != 1 || errVar == nil {
		return none, false
	}
	cmp, ok := ast.Unparen(guard.Cond).(*ast.BinaryExpr)
	if !ok || cmp.Op != token.NEQ || v.obj(cmp.X) != errVar || v.obj(cmp.Y) != types.Universe.Lookup("nil") {
		return none, false
	}
	stop, ok := expression(guard.Body.List[0]).(*ast.CallExpr)
	if !ok || stop.Ellipsis.IsValid() || len(stop.Args) != 1 || v.obj(stop.Fun) != types.Universe.Lookup("panic") || v.obj(stop.Args[0]) != errVar {
		return none, false
	}
	for id, obj := range v.info.Uses {
		if obj == fs && (id.Pos() < parse.Args[0].Pos() || id.End() > parse.Args[0].End()) {
			return none, false
		}
	}
	return b, true
}
