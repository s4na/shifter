// Package discovery reads source registrations without loading an application.
package discovery

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/routes/gopattern"
	"github.com/s4na/shifter/internal/routes/registration"
	"github.com/s4na/shifter/internal/source"
)

// Go scans one Go package, in the default build context. No module lookup,
// package loading or application execution is needed.
func Go(root string) (routes.Report, error) {
	pkg, err := source.InspectGo(root)
	if err != nil {
		return routes.Report{}, err
	}
	report, _ := GoRegistrations(pkg)
	return report, nil
}

// GoRegistrations preserves one handler expression per accepted route,
// including multiple registrations expanded from a single helper.
func GoRegistrations(pkg *source.GoPackage) (routes.Report, []ast.Expr) {
	g := goScan{pos: pkg.Pos, info: pkg.Info}
	registration.Analyze(pkg.Files, &g.info).Walk(g.register, g.issue)
	return g.Report, g.handlers
}

type goScan struct {
	routes.Report
	handlers    []ast.Expr
	pos         *token.FileSet
	info        types.Info
	comparisons int
	mux         string
}

func (g *goScan) issue(n ast.Node, reason string) {
	p := g.pos.PositionFor(n.Pos(), false)
	g.Issues = append(g.Issues, routes.Issue{File: p.Filename, Line: p.Line, Reason: reason})
}

func (g *goScan) register(site registration.Site) {
	target := registration.Target(g.pos, site.Handler)
	if target == "" {
		g.issue(site.Node, "unsupported handler expression")
		return
	}
	p := g.pos.PositionFor(site.Node.Pos(), false)
	parsed := gopattern.Parse(site.Pattern)
	route := routes.Route{Method: parsed.Method, Path: parsed.Path, Target: target, File: p.Filename, Line: p.Line, PathStyle: routes.GoSegment}
	route.EmptyTail = site.Router == "net/http" && strings.HasPrefix(route.Path, "/*")
	if !route.Portable() {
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
	g.handlers = append(g.handlers, site.Handler)
}
