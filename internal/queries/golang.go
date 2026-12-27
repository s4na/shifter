package queries

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/s4na/shifter/internal/source"
)

// Go extracts individual constant SQLite SELECT calls from a single package.
// External packages remain unresolved. Local Go constants are resolved across
// files without loading modules or executing the target package.
func Go(root string) (Report, error) {
	pos := token.NewFileSet()
	files, err := source.GoFiles(root, pos)
	if err != nil {
		return Report{}, err
	}
	info := types.Info{Types: map[ast.Expr]types.TypeAndValue{}}
	conf := types.Config{Error: func(error) {}}
	conf.Check("input", pos, files, &info)
	names := map[string]bool{}
	out := Report{Queries: []Query{}, Issues: []Issue{}}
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
					if queryMethod(n.Sel.Name) && !direct[n] {
						p := pos.PositionFor(n.Pos(), false)
						out.Issues = append(out.Issues, Issue{p.Filename, p.Line, "indirect query method"})
					}
				case *ast.CallExpr:
					sel, ok := ast.Unparen(n.Fun).(*ast.SelectorExpr)
					if !ok || !queryMethod(sel.Sel.Name) {
						return true
					}
					direct[sel] = true
					p := pos.PositionFor(n.Pos(), false)
					q, reason := goQuery(n, sel.Sel.Name, info.Types)
					if reason != "" {
						out.Issues = append(out.Issues, Issue{p.Filename, p.Line, reason})
						return true
					}
					q.File, q.Line = p.Filename, p.Line
					q.Name = uniqueName(names, name)
					out.Queries = append(out.Queries, q)
				}
				return true
			})
		}
	}
	return out, nil
}

func queryMethod(name string) bool {
	switch name {
	case "Query", "QueryRow", "QueryContext", "QueryRowContext":
		return true
	}
	return false
}

func uniqueName(used map[string]bool, base string) string {
	name := base
	for i := 2; used[name]; i++ {
		name = fmt.Sprintf("%s_%d", base, i)
	}
	used[name] = true
	return name
}

func goQuery(c *ast.CallExpr, method string, exprs map[ast.Expr]types.TypeAndValue) (Query, string) {
	idx := 0
	if strings.HasSuffix(method, "Context") {
		idx++
	}
	if len(c.Args) <= idx || c.Ellipsis.IsValid() {
		return Query{}, "missing SQL or dynamic argument list"
	}
	val := exprs[c.Args[idx]].Value
	if val == nil || val.Kind() != constant.String {
		return Query{}, "SQL must be a constant string"
	}
	args := c.Args[idx+1:]
	sql := constant.StringVal(val)
	if !SQLiteSelect(sql, len(args)) {
		return Query{}, "expected one supported SQLite SELECT with matching anonymous parameters"
	}
	q := Query{SQL: sql, Single: strings.HasPrefix(method, "QueryRow"), Args: make([]string, len(args))}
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

// Recognize a deliberately narrow SQL vocabulary. Never split at placeholders
// or semicolons inside a quoted SQL value. Reject comments, numbered and named
// bindings, and function calls outside the supported set.
var selectToken = regexp.MustCompile(`(?s)^(?:[ \t\r\n\f]+|'(?:''|[^'])*'|"(?:""|[^"])*"|` + "`(?:``|[^`])*`" + `|\[[^\]]*\]|[a-zA-Z_][a-zA-Z_0-9]*|[0-9]+|[(),.*<>=!+/%|?-])`)

// SQLiteSelect checks the supported SQL grammar and the positional bind count.
func SQLiteSelect(sql string, nargs int) bool {
	if !utf8.ValidString(sql) || strings.IndexByte(sql, 0) >= 0 {
		return false
	}
	sql = strings.TrimSpace(sql)
	sql = strings.TrimSuffix(sql, ";")
	depth, binds, tokens := 0, 0, 0
	prev := ""
	for len(sql) > 0 {
		if strings.HasPrefix(sql, "--") || strings.HasPrefix(sql, "/*") {
			return false
		}
		raw := selectToken.FindString(sql)
		if raw == "" {
			return false
		}
		sql = sql[len(raw):]
		if raw[0] <= ' ' {
			continue
		}
		word := strings.ToUpper(raw)
		if tokens == 0 && word != "SELECT" {
			return false
		}
		switch word {
		case "ATTACH", "DETACH", "CREATE", "DELETE", "DROP", "UPDATE", "INSERT", "REPLACE", "ALTER", "VACUUM", "PRAGMA", "REINDEX", "ANALYZE", "INTO", "LOAD_EXTENSION":
			return false
		case "?":
			if len(sql) > 0 && sql[0] >= '0' && sql[0] <= '9' {
				return false
			}
			binds++
		case "(":
			if !canOpenGroup(prev) {
				return false
			}
			depth++
		case ")":
			depth--
			if depth < 0 {
				return false
			}
		}
		prev = word
		tokens++
	}
	return tokens > 1 && depth == 0 && binds == nargs
}

func canOpenGroup(prev string) bool {
	switch prev {
	case "SELECT", "WHERE", "HAVING", "EXISTS", "IN", "ON", "NOT", "OR", "AND", "FROM", "WHEN", "THEN", "ELSE", "BY", "AS", "JOIN", "DISTINCT":
		return true
	case "COUNT", "SUM", "MIN", "MAX", "AVG", "COALESCE", "NULLIF", "IFNULL", "LENGTH", "LOWER", "UPPER", "SUBSTR", "ROUND", "ABS", "CAST", "JSON_EACH", "JSON_EXTRACT", "JSON_ARRAY_LENGTH", "DATE", "TIME", "DATETIME", "STRFTIME":
		return true
	}
	return len(prev) == 1 && strings.Contains("(,=<>!+-*/%|", prev)
}
