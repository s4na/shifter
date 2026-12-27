// Package gocheck isolates failures in the declarations referenced directly
// by Go registrations. It never publishes or executes incomplete output.
package gocheck

import (
	"go/ast"
	"go/token"

	"github.com/s4na/shifter/internal/gorails/compiler"
	"github.com/s4na/shifter/internal/gorails/compiler/diagnostic"
	"github.com/s4na/shifter/internal/gorails/factory"
	"github.com/s4na/shifter/internal/native/inspection/targets"
	"github.com/s4na/shifter/internal/source"
)

// Result is diagnostic only. Even a locally supported body can depend on
// unverified initialization, middleware, helper methods or external services.
type Result struct {
	Factory, Indexed bool
	Checked          int
	Failures         []*Failure
	Blocked, Pending []int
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

func Inspect(root string, pkg *source.GoPackage, handlers []ast.Expr) Result {
	entry, err := factory.Inspect(root)
	out := Result{Factory: err == nil}
	check, err := compiler.Checker(pkg.Pos, pkg.Files, entry.Setup)
	if err != nil {
		return out
	}
	out.Indexed = true
	// Different receiver methods may hit exactly the same unsupported
	// field. Report that location once and attach all affected routes.
	type site struct {
		at     token.Pos
		reason string
	}
	sites := map[site]*Failure{}
	failed := map[*ast.FuncDecl]*Failure{}
	for i, group := range targets.Resolve(pkg.Files, &pkg.Info, handlers) {
		blocked := false
		for _, fn := range group {
			failure, checked := failed[fn]
			if !checked {
				if err := check(fn); err != nil {
					detail := failureAt(fn, err)
					key := site{detail.At, detail.Reason}
					failure = sites[key]
					if failure == nil {
						failure = detail
						sites[key] = detail
						out.Failures = append(out.Failures, failure)
					}
				}
				failed[fn] = failure
			}
			if failure != nil {
				if n := len(failure.Routes); n == 0 || failure.Routes[n-1] != i+1 {
					failure.Routes = append(failure.Routes, i+1)
				}
				blocked = true
			}
		}
		if blocked {
			out.Blocked = append(out.Blocked, i+1)
		} else {
			out.Pending = append(out.Pending, i+1)
		}
	}
	out.Checked = len(failed)
	return out
}
