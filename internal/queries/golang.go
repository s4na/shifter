package queries

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/s4na/shifter/internal/source"
)

// Go extracts individual constant SQLite SELECT calls from a single package.
func Go(root string) (Report, error) {
	methods := []string{"Query", "QueryRow", "QueryContext", "QueryRowContext"}
	calls, issues, err := source.SQLCalls(root, methods, func(sql string, binds int) string {
		if !SQLiteSelect(sql, binds) {
			return "expected one supported SQLite SELECT with matching anonymous parameters"
		}
		return ""
	})
	if err != nil {
		return Report{}, err
	}
	out := Report{Queries: []Query{}, Issues: issues}
	for _, c := range calls {
		out.Queries = append(out.Queries, Query{
			Name: c.Name, File: c.File, Line: c.Line, SQL: c.SQL, Args: c.Args,
			Single: strings.HasPrefix(c.Method, "QueryRow"),
		})
	}
	return out, nil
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
