// Package mutations ports individual parameterized writes to SQLite.
package mutations

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/s4na/shifter/internal/source"
)

type Report struct {
	Mutations []source.SQLCall  `json:"mutations"`
	Issues    []source.SQLIssue `json:"issues"`
}

func Go(root string) (Report, error) {
	calls, issues, err := source.SQLCalls(root, []string{"Exec", "ExecContext"}, validate)
	return Report{Mutations: calls, Issues: issues}, err
}

// Parse the entire statement, including the predicate. Looking for WHERE as a
// substring would accept constants, comments and extra statements.
var token = regexp.MustCompile(`^(?:[a-zA-Z_][a-zA-Z_0-9]*|[0-9]+\b|'(?:''|[^'])*'|[<>]=?|[(),;=?])`)

var nameStart = regexp.MustCompile(`^[a-zA-Z_]`)

type parser struct {
	next, rest string
	binds      int
}

func validate(sql string, binds int) string {
	if !utf8.ValidString(sql) || strings.IndexByte(sql, 0) >= 0 {
		return "expected UTF-8 SQL without NUL"
	}
	p := parser{rest: sql}
	p.advance()
	switch {
	case p.take("INSERT"):
		if !p.insert() || p.binds == 0 {
			return "expected a single parameterized INSERT INTO with columns and one VALUES list"
		}
	case p.take("UPDATE"):
		if !p.identifier() || !p.take("SET") || p.columns(true) == 0 || !p.where() {
			return "expected UPDATE with simple assignments and WHERE including column = ?"
		}
	case p.take("DELETE"):
		if !p.take("FROM") || !p.identifier() || !p.where() {
			return "expected DELETE FROM with WHERE including column = ?"
		}
	default:
		return "expected SQLite INSERT, UPDATE or DELETE"
	}
	p.take(";")
	if p.next != "" || p.rest != "" {
		return "unexpected SQL after mutation"
	}
	if binds != p.binds {
		return "expected one argument per anonymous parameter"
	}
	return ""
}

// Unrecognized input stays in rest and will fail the end-of-statement check.
func (p *parser) advance() {
	p.rest = strings.TrimLeft(p.rest, " \t\r\n\f")
	p.next = token.FindString(p.rest)
	p.rest = p.rest[len(p.next):]
}

func (p *parser) take(want string) bool {
	if !strings.EqualFold(p.next, want) {
		return false
	}
	p.advance()
	return true
}

func (p *parser) identifier() bool {
	if !nameStart.MatchString(p.next) {
		return false
	}
	name := strings.ToUpper(p.next)
	// A literal or special expression on the left of "= ?" could match
	// every row, even when no such column exists.
	switch name {
	case "TRUE", "FALSE", "NULL", "CURRENT_TIME", "CURRENT_DATE", "CURRENT_TIMESTAMP",
		"SELECT", "INSERT", "INTO", "VALUES", "DELETE", "UPDATE", "SET", "FROM",
		"WHERE", "AND", "OR", "NOT", "IS", "AS", "ON", "RETURNING":
		return false
	}
	if strings.HasPrefix(name, "SQLITE_") {
		return false
	}
	p.advance()
	return true
}

func (p *parser) value() bool {
	switch {
	case p.take("?"):
		p.binds++
	case p.take("NULL"):
	case p.next != "" && (p.next[0] == '\'' || p.next[0] >= '0' && p.next[0] <= '9'):
		p.advance()
	default:
		return false
	}
	return true
}

// columns reads an INSERT column list or UPDATE assignments.
func (p *parser) columns(assign bool) int {
	seen := map[string]bool{}
	for {
		name := strings.ToUpper(p.next)
		if seen[name] || !p.identifier() || assign && (!p.take("=") || !p.value()) {
			return 0
		}
		seen[name] = true
		if !p.take(",") {
			return len(seen)
		}
	}
}

func (p *parser) insert() bool {
	if !p.take("INTO") || !p.identifier() || !p.take("(") {
		return false
	}
	n := p.columns(false)
	if n == 0 || !p.take(")") || !p.take("VALUES") || !p.take("(") {
		return false
	}
	for i := range n {
		if i > 0 && !p.take(",") || !p.value() {
			return false
		}
	}
	return p.take(")")
}

func (p *parser) where() bool {
	if !p.take("WHERE") {
		return false
	}
	scoped := false
	for {
		if !p.identifier() {
			return false
		}
		if p.take("=") {
			scoped = scoped || p.next == "?"
		} else if !p.take("<") && !p.take("<=") && !p.take(">") && !p.take(">=") {
			return false
		}
		if !p.value() {
			return false
		}
		if !p.take("AND") {
			return scoped
		}
	}
}

// SQLiteMutation checks the same constrained grammar used by Go discovery.
// Recheck the statement and binding count before generating either server.
func SQLiteMutation(sql string, binds int) bool { return validate(sql, binds) == "" }
