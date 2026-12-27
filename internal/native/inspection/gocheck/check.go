// Package gocheck isolates failures in the declarations referenced directly
// by Go registrations. It never publishes or executes incomplete output.
package gocheck

import (
	"go/ast"
	"go/token"

	"github.com/s4na/shifter/internal/gorails/compiler"
	"github.com/s4na/shifter/internal/gorails/compiler/diagnostic"
	"github.com/s4na/shifter/internal/gorails/factory"
	"github.com/s4na/shifter/internal/gorails/linker"
	"github.com/s4na/shifter/internal/gorails/module"
	"github.com/s4na/shifter/internal/native/inspection/targets"
	"github.com/s4na/shifter/internal/source"
)

// Result is diagnostic only. Even a locally supported body can depend on
// unverified initialization, middleware, helper methods or external services.
type Result struct {
	Factory, Indexed         bool
	Checked, Helpers, Unsafe int
	Failures                 []*Failure
	Blocked, Pending         []int
}

type Failure struct {
	At     token.Pos
	Reason string
	Routes []int
}

// Keep unknown errors private. Only fixed compiler categories are public.
func failureAt(fn *ast.FuncDecl, err error) *Failure {
	out := &Failure{At: fn.Pos(), Reason: "unsupported handler or wrapper declaration"}
	if issue, ok := err.(diagnostic.Issue); ok {
		if issue.At.IsValid() {
			out.At = issue.At
		}
		switch issue.Reason {
		case "unknown package", "unhandled type", "unknown type qualifier", "unsupported package function",
			"unknown function", "unsupported expression", "unsupported statement", "unknown assignment target",
			"mutable package state", "unsupported use of opaque library result", "unsupported fixed array size",
			"invalid fixed array indices", "unsupported array map key", "unsupported array conversion",
			"unsupported pointer array range", "unsupported pointer array length", "ambiguous constant array length",
			"unresolved declaration", "missing composite type", "custom JSON, text or database conversion":
			out.Reason = issue.Reason
		}
	}
	return out
}

func Inspect(root string, pkg *source.GoPackage, handlers []ast.Expr, src *module.Module, allFunctions bool) Result {
	entry, err := factory.Inspect(root)
	out := Result{Factory: err == nil}
	groups := targets.Resolve(pkg.Files, &pkg.Info, handlers)
	entryEnd := token.Pos(pkg.Pos.Base())
	plan := linker.Bind(pkg.Pos, pkg.Files, src)
	out.Unsafe = plan.Unsafe
	check, err := compiler.Checker(pkg.Pos, plan.Files, entry.Setup)
	if err != nil {
		return out
	}
	out.Indexed = true
	// Different receiver methods may hit exactly the same unsupported
	// field. Report that location once and attach all affected routes.
	sites := map[site]*Failure{}
	failed := map[*ast.FuncDecl][]*Failure{}
	helpers := map[*ast.FuncDecl]error{}
	inspect := func(fn *ast.FuncDecl) []*Failure {
		failures, checked := failed[fn]
		if !checked {
			dependencies := checkHelpers(plan, fn, check, helpers)
			if err := check(fn); err != nil {
				issue := failureAt(fn, err)
				// Type inference can reject the result inside the dependency.
				// Its call site is already covered by the helper check.
				if issue.At < entryEnd {
					failures = append(failures, issue)
				} else if len(dependencies) == 0 {
					failures = append(failures, &Failure{At: fn.Pos(), Reason: "unsupported local helper"})
				}
			}
			failures = append(failures, dependencies...)
			failed[fn] = failures
		}
		return failures
	}
	for i, group := range groups {
		blocked := false
		for _, fn := range group {
			for _, failure := range inspect(fn) {
				out.record(sites, failure, i+1)
				blocked = true
			}
		}
		if blocked {
			out.Blocked = append(out.Blocked, i+1)
		} else {
			out.Pending = append(out.Pending, i+1)
		}
	}
	// Keep failures outside the registered handlers unassigned. A failed
	// unreferenced function cannot by itself block any particular route.
	if allFunctions {
		for _, file := range pkg.Files {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Recv == nil && fn.Name.Name == "init" {
					continue
				}
				if _, checked := failed[fn]; !checked {
					for _, failure := range inspect(fn) {
						out.record(sites, failure, 0)
					}
				}
			}
		}
	}
	out.Checked = len(failed)
	out.Helpers = len(helpers)
	return out
}

type site struct {
	at     token.Pos
	reason string
}

func (out *Result) record(sites map[site]*Failure, detail *Failure, route int) {
	key := site{detail.At, detail.Reason}
	failure := sites[key]
	if failure == nil {
		failure = detail
		sites[key] = detail
		out.Failures = append(out.Failures, detail)
	}
	if n := len(failure.Routes); route > 0 && (n == 0 || failure.Routes[n-1] != route) {
		failure.Routes = append(failure.Routes, route)
	}
}

// Associate a failed dependency with the call in the entry package. Its
// file and line numbers remain meaningful even outside the module tree.
func checkHelpers(plan linker.Plan, fn *ast.FuncDecl, check func(*ast.FuncDecl) error, seen map[*ast.FuncDecl]error) []*Failure {
	if len(plan.Calls) == 0 {
		return nil
	}
	var issues []*Failure
	for node := range ast.Preorder(fn) {
		call, ok := node.(*ast.CallExpr)
		if !ok || plan.Calls[call] == nil {
			continue
		}
		linked := plan.Calls[call]
		if _, ok := seen[linked]; !ok {
			seen[linked] = check(linked)
		}
		if seen[linked] != nil {
			issues = append(issues, &Failure{At: call.Pos(), Reason: "unsupported local helper"})
		}
	}
	return issues
}
