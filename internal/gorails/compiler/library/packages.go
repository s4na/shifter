// Package library verifies the subset of package adapters that the Ruby runtime implements.
package library

import (
	"go/ast"
	"slices"

	"github.com/s4na/shifter/internal/gorails/compiler/model"
	"github.com/s4na/shifter/internal/gorails/startup"
)

type Policy struct {
	*model.Program
	Config      startup.Config
	allowed     map[ast.Node]bool
	stringWrite *ast.CallExpr
}

// Keep direct calls and values in sync with the generated program. In
// particular, an unknown package helper must not become a failed dispatch
// after an earlier write has completed.
var packageFunctions = map[string][]string{
	"bytes":   {"NewReader"},
	"context": {"Background", "TODO", "WithTimeout"},
	"errors":  {"Is", "New"},
	"fmt":     {"Fprint", "Fprintln", "Fprintf", "Sprintf", "Errorf"},
	"http":    {"NewServeMux", "Handle", "HandleFunc", "ListenAndServe", "MaxBytesReader", "Error", "NotFound", "Redirect", "NewRequest", "NewRequestWithContext"},
	"io":      {"ReadAll", "LimitReader", "WriteString"},
	"json":    {"Marshal", "Unmarshal", "NewEncoder", "NewDecoder"},
	"mime":    {"ParseMediaType"},
	"sha256":  {"Sum256"},
	"slices":  {"Contains"},
	"strconv": {"Itoa", "Atoi", "FormatInt", "ParseInt"},
	"strings": {"TrimSpace", "TrimSuffix", "TrimPrefix", "HasPrefix", "HasSuffix", "Contains", "CutPrefix", "ToUpper", "ToLower", "Join", "Split", "Repeat",
		"TrimLeft", "ReplaceAll", "Cut", "EqualFold"},
	"url": {"QueryEscape", "QueryUnescape", "PathEscape", "PathUnescape"},
}

var packageValues = map[string][]string{
	"io":    {"EOF"},
	"sql":   {"ErrNoRows", "ErrTxDone"},
	"redis": {"Nil"},
	"time":  {"Nanosecond", "Microsecond", "Millisecond", "Second", "Minute", "Hour"},
	"http": {"DefaultServeMux", "DefaultClient", "ErrBodyNotAllowed", "MethodGet", "MethodPost", "MethodPut", "MethodPatch", "MethodDelete", "MethodHead", "MethodOptions", "MethodConnect", "MethodTrace",
		"StatusOK", "StatusCreated", "StatusAccepted", "StatusNoContent", "StatusMovedPermanently", "StatusFound", "StatusSeeOther", "StatusNotModified", "StatusTemporaryRedirect", "StatusPermanentRedirect", "StatusBadRequest", "StatusUnauthorized", "StatusForbidden", "StatusNotFound", "StatusMethodNotAllowed", "StatusConflict", "StatusUnprocessableEntity", "StatusInternalServerError", "StatusServiceUnavailable"},
}

func (p *Policy) CheckPackageValue(pkg string, n *ast.SelectorExpr) {
	if !p.allowed[n] && !slices.Contains(packageValues[pkg], n.Sel.Name) {
		p.Reject(n, "unsupported package value")
	}
}

func (p *Policy) CheckPackageCall(pkg, name string, c *ast.CallExpr) {
	if pkg == "io" && name == "WriteString" {
		p.stringWrite = c
	}
	if p.allowed[c] || slices.Contains(packageFunctions[pkg], name) {
		return
	}
	// ListenAndServe transfers control to the generated server. Its enclosing
	// Fatal never runs, unlike a standalone logging or termination call.
	if pkg == "log" && name == "Fatal" && len(c.Args) == 1 {
		if launch, ok := c.Args[0].(*ast.CallExpr); ok {
			if f, ok := launch.Fun.(*ast.SelectorExpr); ok && p.Package(f.X, false) == "http" && f.Sel.Name == "ListenAndServe" {
				return
			}
		}
	}
	p.Reject(c, "unsupported package function")
}
