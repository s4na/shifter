package records

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// SQLite reads a static CREATE TABLE dump. It never opens a database or runs
// SQL. Indexes and foreign keys do not describe fields for the read adapter.
func SQLite(source []byte) (Report, error) {
	var out Report
	if !utf8.Valid(source) || bytes.IndexByte(source, 0) >= 0 {
		return out, fmt.Errorf("expected UTF-8 schema text without NUL bytes")
	}
	stmts, err := sqliteStatements(string(source))
	if err != nil {
		return out, err
	}
	reserved, err := reservedAttributes()
	if err != nil {
		return out, err
	}
	tables := map[string]bool{}
	for _, s := range stmts {
		line := s[0].line
		switch {
		case s.take("CREATE", "INDEX"), s.take("CREATE", "UNIQUE", "INDEX"):
			continue
		case s.take("CREATE", "TABLE"):
			s.take("IF", "NOT", "EXISTS")
			name := s.name()
			if name == "" || !s.take("(") {
				out.Issues = append(out.Issues, Issue{line, "unsupported table declaration"})
				continue
			}
			key := strings.ToLower(name)
			if tables[key] {
				return Report{}, fmt.Errorf("line %d: ambiguous duplicate table", line)
			}
			tables[key] = true
			table, issue := sqliteTable(name, s, line, reserved)
			if issue.Reason != "" {
				out.Issues = append(out.Issues, issue)
				continue
			}
			out.Tables = append(out.Tables, table)
		case s.take("CREATE", "VIRTUAL", "TABLE"):
			out.Issues = append(out.Issues, Issue{line, "virtual tables are not supported"})
		case s.take("ALTER"), s.take("DROP"), s.take("ROLLBACK"):
			// A partial export could otherwise expose a stale schema.
			return Report{}, fmt.Errorf("line %d: a final schema dump is required", line)
		default:
			out.Issues = append(out.Issues, Issue{line, "expected a CREATE TABLE or CREATE INDEX statement"})
		}
	}
	return out, nil
}

type sqliteToken struct {
	text string
	line int
}
type sqliteTokens []sqliteToken

// Keep quoted tokens intact, including semicolons, parentheses and comment
// markers in defaults. Unrecognized characters are separate tokens.
var sqliteLex = regexp.MustCompile(`(?s)^(?:[ \t\r\n\f]+|--[^\n]*|/\*.*?\*/|'(?:''|[^'])*'|"(?:""|[^"])*"|` + "`(?:``|[^`])*`" + `|\[[^\]]*\]|[xX]'[a-fA-F0-9]*'|(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?|[a-zA-Z_0-9$]+|.)`)

func sqliteStatements(source string) ([]sqliteTokens, error) {
	var result []sqliteTokens
	var current sqliteTokens
	line, depth := 1, 0
	for len(source) > 0 {
		raw := sqliteLex.FindString(source)
		start := line
		line += strings.Count(raw, "\n")
		if (len(raw) == 1 && strings.ContainsAny(raw, "'\"[`")) || (raw == "/" && strings.HasPrefix(source, "/*")) {
			return nil, fmt.Errorf("line %d: unterminated SQL quote or comment", start)
		}
		source = source[len(raw):]
		switch {
		case raw[0] <= ' ', strings.HasPrefix(raw, "--"), strings.HasPrefix(raw, "/*"):
			continue
		case raw == "(":
			depth++
		case raw == ")":
			depth--
		case raw == ";":
			if depth != 0 {
				return nil, fmt.Errorf("line %d: unmatched SQL parentheses", start)
			}
			if len(current) > 0 {
				result = append(result, current)
				current = nil
			}
			continue
		}
		if depth < 0 {
			return nil, fmt.Errorf("line %d: unmatched SQL parentheses", start)
		}
		current = append(current, sqliteToken{raw, start})
	}
	if depth != 0 {
		return nil, fmt.Errorf("line %d: unmatched SQL parentheses", line)
	}
	if len(current) > 0 {
		result = append(result, current)
	}
	return result, nil
}

func (s *sqliteTokens) take(words ...string) bool {
	if len(*s) < len(words) {
		return false
	}
	for i, w := range words {
		if !strings.EqualFold((*s)[i].text, w) {
			return false
		}
	}
	*s = (*s)[len(words):]
	return true
}

var sqliteName = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]*$`)

func (s *sqliteTokens) name() string {
	if len(*s) == 0 {
		return ""
	}
	word := (*s)[0].text
	if strings.ContainsAny(word[:1], "\"[`") {
		word = word[1 : len(word)-1]
	}
	if !sqliteName.MatchString(word) {
		return ""
	}
	*s = (*s)[1:]
	return word
}

// Tokens are balanced by the lexer. A delimiter inside a group is data.
func (s *sqliteTokens) before(delimiter string) sqliteTokens {
	depth := 0
	for i, t := range *s {
		if depth == 0 && t.text == delimiter {
			body := (*s)[:i]
			*s = (*s)[i+1:]
			return body
		}
		switch t.text {
		case "(":
			depth++
		case ")":
			depth--
		}
	}
	body := *s
	*s = nil
	return body
}

func sqliteTable(name string, s sqliteTokens, line int, reserved map[string]bool) (Table, Issue) {
	table := Table{Name: name}
	fields := s.before(")")
	keyRequired := false
	for len(s) > 0 {
		if !s.take("WITHOUT", "ROWID") && !s.take("STRICT") {
			return Table{}, Issue{line, "unsupported table options"}
		}
		keyRequired = true
		if !s.take(",") && len(s) > 0 {
			return Table{}, Issue{line, "unsupported table options"}
		}
	}
	names := map[string]int{}
	var primary []string
	var integers []bool
	for len(fields) > 0 {
		n := fields[0].line
		f := fields.before(",")
		if f.take("CONSTRAINT") {
			f.name()
		}
		switch {
		case f.take("FOREIGN", "KEY"), f.take("UNIQUE"), f.take("CHECK"):
			continue
		case f.take("PRIMARY", "KEY", "("):
			primary = append(primary, f.name())
			if !f.take("ASC") {
				f.take("DESC")
			}
			if !f.take(")") {
				return Table{}, Issue{n, "expected a single primary key column"}
			}
		default:
			col, isKey, rowid := sqliteColumn(f)
			if col.Name == "" || col.Kind == "" {
				return Table{}, Issue{n, "unsupported column name, type or constraint"}
			}
			if reserved[col.Name] {
				return Table{}, Issue{n, "column conflicts with an Active Record method"}
			}
			lower := strings.ToLower(col.Name)
			if _, exists := names[lower]; exists {
				return Table{}, Issue{n, "duplicate column"}
			}
			if isKey {
				primary = append(primary, col.Name)
			}
			names[lower] = len(table.Columns)
			integers = append(integers, rowid)
			table.Columns = append(table.Columns, col)
		}
	}
	if len(primary) != 1 {
		return Table{}, Issue{line, "expected a single primary key"}
	}
	idx, ok := names[strings.ToLower(primary[0])]
	if !ok {
		return Table{}, Issue{line, "primary key column not found"}
	}
	key := &table.Columns[idx]
	// Only an exact INTEGER key aliases rowid. An inline PRIMARY KEY DESC
	// is the historical exception. Other ordinary keys may contain NULL.
	if keyRequired || integers[idx] {
		key.Nullable = false
	}
	if key.Nullable {
		return Table{}, Issue{line, "nullable primary key"}
	}
	table.Key = key.Name
	return table, Issue{}
}

var sqliteKinds = map[string]string{
	"INT": "integer", "INTEGER": "integer", "BIGINT": "integer", "TINYINT": "integer",
	"SMALLINT": "integer", "MEDIUMINT": "integer", "INT2": "integer", "INT8": "integer",
	"TEXT": "string", "VARCHAR": "string", "NVARCHAR": "string",
	"CHAR": "string", "CHARACTER": "string", "CLOB": "string",
	"REAL": "float", "FLOAT": "float", "DOUBLE": "float", "BOOLEAN": "boolean", "BOOL": "boolean",
	"DATETIME": "datetime", "TIMESTAMP": "datetime", "DATE": "date",
	"BLOB": "binary", "JSON": "json", "UUID": "uuid",
}

func sqliteColumn(s sqliteTokens) (Column, bool, bool) {
	name := s.name()
	typ := strings.ToUpper(s.name())
	col := Column{Name: name, Kind: sqliteKinds[typ], Nullable: true}
	if typ == "DOUBLE" {
		s.take("PRECISION")
	}
	rowid := typ == "INTEGER"
	if s.take("(") {
		s.before(")")
		rowid = false
	}
	key := false
	for len(s) > 0 {
		switch {
		case s.take("PRIMARY", "KEY"):
			if key {
				return Column{}, false, false
			}
			key = true
			if s.take("DESC") {
				rowid = false
			} else {
				s.take("ASC")
			}
		case s.take("NOT", "NULL"):
			col.Nullable = false
		case s.take("NULL"), s.take("UNIQUE"), s.take("AUTOINCREMENT"):
		case s.take("CHECK", "("):
			s.before(")")
		case s.take("DEFAULT"):
			if s.take("(") {
				s.before(")")
			} else {
				if !s.take("-") {
					s.take("+")
				}
				if len(s) == 0 {
					return Column{}, false, false
				}
				s = s[1:]
			}
		case s.take("CONSTRAINT"), s.take("COLLATE"), s.take("ON", "CONFLICT"):
			if s.name() == "" {
				return Column{}, false, false
			}
		case s.take("REFERENCES"):
			if s.name() == "" {
				return Column{}, false, false
			}
			if s.take("(") {
				s.before(")")
			}
		case s.take("ON", "UPDATE"), s.take("ON", "DELETE"):
			if !s.take("SET", "NULL") && !s.take("SET", "DEFAULT") && !s.take("CASCADE") && !s.take("RESTRICT") && !s.take("NO", "ACTION") {
				return Column{}, false, false
			}
		default:
			return Column{}, false, false
		}
	}
	return col, key, rowid
}
