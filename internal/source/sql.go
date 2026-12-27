package source

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// SQLCall is one direct call with constant SQL and an ordered bind list.
type SQLCall struct {
	Name   string   `json:"name"`
	File   string   `json:"file"`
	Line   int      `json:"line"`
	SQL    string   `json:"sql"`
	Args   []string `json:"args"`
	Method string   `json:"method"`
}

type SQLIssue struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

// SQLCalls finds selectors by name and validates constant SQL before returning
// any code or labels. Imports stay unresolved, so this does not prove that a
// receiver implements database/sql or that execution reaches a given call.
func SQLCalls(root string, methods []string, validate func(string, int) string) ([]SQLCall, []SQLIssue, error) {
	pos := token.NewFileSet()
	files, err := GoFiles(root, pos)
	if err != nil {
		return nil, nil, err
	}
	info := types.Info{Types: map[ast.Expr]types.TypeAndValue{}}
	conf := types.Config{Error: func(error) {}}
	conf.Check("input", pos, files, &info)
	names := map[string]bool{}
	calls, issues := []SQLCall{}, []SQLIssue{}
	direct := map[ast.Expr]bool{}
	for _, file := range files {
		for _, decl := range file.Decls {
			name := "init"
			if fn, ok := decl.(*ast.FuncDecl); ok {
				name = fn.Name.Name
			}
			ast.Inspect(decl, func(node ast.Node) bool {
				switch n := node.(type) {
				case *ast.SelectorExpr:
					if slices.Contains(methods, n.Sel.Name) && !direct[n] {
						p := pos.PositionFor(n.Pos(), false)
						issues = append(issues, SQLIssue{p.Filename, p.Line, "indirect query method"})
					}
				case *ast.CallExpr:
					sel, ok := ast.Unparen(n.Fun).(*ast.SelectorExpr)
					if !ok || !slices.Contains(methods, sel.Sel.Name) {
						return true
					}
					direct[sel] = true
					p := pos.PositionFor(n.Pos(), false)
					q, reason := goSQL(n, sel.Sel.Name, info.Types, validate)
					if reason != "" {
						issues = append(issues, SQLIssue{p.Filename, p.Line, reason})
						return true
					}
					q.File, q.Line = p.Filename, p.Line
					q.Name = uniqueName(names, name)
					calls = append(calls, q)
				}
				return true
			})
		}
	}
	return calls, issues, nil
}

func uniqueName(used map[string]bool, base string) string {
	name := base
	for i := 2; used[name]; i++ {
		name = fmt.Sprintf("%s_%d", base, i)
	}
	used[name] = true
	return name
}

func goSQL(c *ast.CallExpr, method string, exprs map[ast.Expr]types.TypeAndValue, validate func(string, int) string) (SQLCall, string) {
	idx := 0
	if strings.HasSuffix(method, "Context") {
		idx++
	}
	if len(c.Args) <= idx || c.Ellipsis.IsValid() {
		return SQLCall{}, "missing SQL or dynamic argument list"
	}
	val := exprs[c.Args[idx]].Value
	if val == nil || val.Kind() != constant.String {
		return SQLCall{}, "SQL must be a constant string"
	}
	args := c.Args[idx+1:]
	sql := constant.StringVal(val)
	if reason := validate(sql, len(args)); reason != "" {
		return SQLCall{}, reason
	}
	q := SQLCall{SQL: sql, Method: method, Args: make([]string, len(args))}
	used := map[string]bool{}
	for i, x := range args {
		label := fmt.Sprintf("arg%d", i+1)
		if id, ok := ast.Unparen(x).(*ast.Ident); ok && id.Name != "nil" && id.Name != "true" && id.Name != "false" && exprs[x].Value == nil {
			label = id.Name
		}
		q.Args[i] = uniqueName(used, label)
	}
	return q, ""
}
