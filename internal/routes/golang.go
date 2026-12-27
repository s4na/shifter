package routes

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"github.com/s4na/shifter/internal/routes/gopattern"
	"github.com/s4na/shifter/internal/routes/registration"
	"github.com/s4na/shifter/internal/source"
)

// Go scans one Go package, in the default build context. No module lookup,
// package loading or application execution is needed.
func Go(root string) (Report, error) {
	g := goScan{pos: token.NewFileSet()}
	files, err := source.GoFiles(root, g.pos)
	if err != nil {
		return Report{}, err
	}
	g.checkPackage(files)
	registration.Analyze(files, &g.info).Walk(g.register, g.issue)
	return g.Report, nil
}

type goScan struct {
	Report
	pos         *token.FileSet
	info        types.Info
	comparisons int
	mux         string
}

func (g *goScan) issue(n ast.Node, reason string) {
	p := g.pos.PositionFor(n.Pos(), false)
	g.Issues = append(g.Issues, Issue{File: p.Filename, Line: p.Line, Reason: reason})
}

func (g *goScan) checkPackage(files []*ast.File) {
	g.info = types.Info{
		Defs:  map[*ast.Ident]types.Object{},
		Uses:  map[*ast.Ident]types.Object{},
		Types: map[ast.Expr]types.TypeAndValue{},
	}
	conf := types.Config{Error: func(error) {}}
	conf.Check("input", g.pos, files, &g.info)
}

func (g *goScan) register(site registration.Site) {
	target := g.handler(site.Handler)
	if target == "" {
		g.issue(site.Node, "unsupported handler expression")
		return
	}
	p := g.pos.PositionFor(site.Node.Pos(), false)
	parsed := gopattern.Parse(site.Pattern)
	route := Route{Method: parsed.Method, Path: parsed.Path, Target: target, File: p.Filename, Line: p.Line, PathStyle: goSegment}
	if !portable(route) {
		g.issue(site.Node, "unsupported Go method or path")
		return
	}
	mux := site.Router
	if mux == "" || g.mux != "" && mux != g.mux {
		g.issue(site.Node, "multiple or unresolved router instances")
	} else {
		g.mux = mux
	}
	// In-package routers are assumed to dispatch in registration order.
	// ServeMux favors more specific paths even when registered later.
	if !site.LocalMethod {
		for _, prev := range g.Routes {
			g.comparisons++
			if g.comparisons > 2_000_000 {
				if g.comparisons == 2_000_001 {
					g.issue(site.Node, "route overlap comparison limit reached")
				}
				break
			}
			earlier := gopattern.Pattern{Method: prev.Method, Path: prev.Path}
			if earlier.MayShadow(parsed) {
				g.issue(site.Node, "overlapping patterns may require more specific routes first")
				break
			}
		}
	}
	g.Routes = append(g.Routes, route)
}

// Never serialize a function body or an arbitrary argument into the report.
func (g *goScan) handler(x ast.Expr) string {
	switch e := ast.Unparen(x).(type) {
	case *ast.Ident:
		if e.Name != "nil" {
			return e.Name
		}
	case *ast.SelectorExpr:
		if name := g.handler(e.X); name != "" {
			return name + "." + e.Sel.Name
		}
	case *ast.FuncLit:
		p := g.pos.PositionFor(e.Pos(), false)
		return fmt.Sprintf("func@%s:%d:%d", p.Filename, p.Line, p.Column)
	case *ast.CallExpr:
		var args []string
		for _, arg := range e.Args {
			name := g.handler(arg)
			if name == "" {
				return ""
			}
			args = append(args, name)
		}
		if name := g.handler(e.Fun); name != "" && !e.Ellipsis.IsValid() {
			return name + "(" + strings.Join(args, ", ") + ")"
		}
	}
	return ""
}
