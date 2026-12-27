// Package schema translates literal Rails database declarations into a
// standalone script for an empty SQLite database.
package schema

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/s4na/shifter/internal/source/ruby"
)

//go:embed reader.rb
var reader string

//go:embed inflections.rb
var inflectionsReader string

// InflectionsReader defines StaticInflections.read for Ruby syntax readers
// that need the same naming rules as the generated schema.
func InflectionsReader() string { return inflectionsReader }

type schema struct {
	Tables  []table
	Indexes []index
	Keys    []foreignKey
	FTS5    []fts5Table
}

type fts5Table struct {
	Name    string
	Columns []string
	Porter  bool
}

type table struct {
	Name    string
	Primary bool
	Columns []column
}

type column struct {
	Name, Type   string
	Nullable     bool
	Size         *int
	Default      any
	ExplicitNull bool `json:"explicit_null"`
}

type index struct {
	Table, Name string
	Fields      []string
	Unique      bool
}

type foreignKey struct {
	Table, Name, Field, Target string
	Delete                     string `json:"on_delete"`
	Update                     string `json:"on_update"`
}

// Compile does not load Rails or run the application. Execute the script
// on a new connection with a batch runner that stops at the first error.
func Compile(source string) ([]byte, error) {
	return CompileWithInflections(source, "")
}

// CompileWithInflections reads the schema with literal English naming rules
// supplied as source text from the optional inflections initializer.
func CompileWithInflections(source, inflections string) ([]byte, error) {
	if !utf8.ValidString(source) || strings.ContainsAny(source, "\x00\x04\x1a") || !utf8.ValidString(inflections) {
		return nil, errors.New("invalid schema source")
	}
	d, err := ruby.Parse[schema]("Rails schema", inflectionsReader+reader, [2]string{source, inflections})
	if err != nil {
		return nil, err
	}
	return d.sqlite()
}

// Check the preconditions inside the write transaction before creating
// anything persistent. The guard disappears when the connection closes.
const start = `PRAGMA foreign_keys = ON;
BEGIN IMMEDIATE;
CREATE TEMP TABLE "_shifter_init" (ready INTEGER NOT NULL CHECK (ready = 1));
INSERT OR ROLLBACK INTO temp."_shifter_init"
  SELECT (SELECT foreign_keys FROM pragma_foreign_keys) AND NOT EXISTS (SELECT 1 FROM main.sqlite_schema);
`

func quote(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func (d schema) sqlite() ([]byte, error) {
	var out strings.Builder
	out.WriteString(start)
	names := map[string]bool{}
	columns := map[string]map[string]string{}
	primary := map[string]bool{}
	definitions := map[string][]string{}
	for _, t := range d.Tables {
		if names[t.Name] || len(t.Columns) >= 2000 {
			return nil, errors.New("invalid table")
		}
		names[t.Name] = true
		fields := map[string]string{}
		columns[t.Name] = fields
		if t.Primary {
			fields["id"] = "integer"
			primary[t.Name] = true
			definitions[t.Name] = []string{`"id" INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL`}
		}
		for _, c := range t.Columns {
			// The generated model uses id to identify a single row for updates.
			if !t.Primary && c.Name == "id" {
				return nil, errors.New("unsupported id column without a primary key")
			}
			if fields[c.Name] != "" {
				return nil, errors.New("duplicate column")
			}
			def, err := c.sql()
			if err != nil {
				return nil, err
			}
			fields[c.Name] = c.Type
			definitions[t.Name] = append(definitions[t.Name], def)
		}
		if len(fields) == 0 {
			return nil, errors.New("empty table")
		}
	}

	seen := map[[2]string]bool{}
	for _, k := range d.Keys {
		kind := columns[k.Table][k.Field]
		if (kind != "integer" && kind != "bigint") || !primary[k.Target] {
			return nil, errors.New("foreign key requires an integer column and a known primary key")
		}
		if k.Name == "" {
			digest := sha256.Sum256([]byte(k.Table + "_" + k.Field + "_fk"))
			k.Name = fmt.Sprintf("fk_rails_%x", digest[:5])
		}
		key := [2]string{k.Table, k.Name}
		if seen[key] {
			return nil, errors.New("duplicate foreign key")
		}
		seen[key] = true
		definitions[k.Table] = append(definitions[k.Table], k.sql())
	}
	for _, t := range d.Tables {
		fmt.Fprintf(&out, "CREATE TABLE %s (\n  %s\n);\n", quote(t.Name), strings.Join(definitions[t.Name], ",\n  "))
	}
	for _, t := range d.FTS5 {
		// FTS5 creates five shadow tables in the same namespace as tables and indexes.
		for _, suffix := range []string{"", "_data", "_idx", "_content", "_docsize", "_config"} {
			if names[t.Name+suffix] {
				return nil, errors.New("duplicate schema object")
			}
			names[t.Name+suffix] = true
		}
		out.WriteString(t.sql())
	}
	for _, idx := range d.Indexes {
		if names[idx.Name] {
			return nil, errors.New("duplicate schema object")
		}
		names[idx.Name] = true
		def, err := idx.sql(columns[idx.Table])
		if err != nil {
			return nil, err
		}
		out.WriteString(def)
	}
	out.WriteString("COMMIT;\n")
	return []byte(out.String()), nil
}

func (t fts5Table) sql() string {
	args := make([]string, len(t.Columns))
	for i, field := range t.Columns {
		args[i] = quote(field)
	}
	if t.Porter {
		args = append(args, "tokenize='porter'")
	}
	return fmt.Sprintf("CREATE VIRTUAL TABLE %s USING fts5(%s);\n", quote(t.Name), strings.Join(args, ", "))
}

func (c column) sql() (string, error) {
	types := map[string]string{
		"string": "VARCHAR", "text": "TEXT", "integer": "INTEGER", "bigint": "BIGINT",
		"boolean": "BOOLEAN", "float": "FLOAT", "binary": "BLOB", "datetime": "DATETIME",
		"date": "DATE", "time": "TIME", "json": "JSON",
	}
	kind, ok := types[c.Type]
	if !ok {
		return "", errors.New("unsupported column type")
	}
	if c.Size != nil {
		kind += fmt.Sprintf("(%d)", *c.Size)
	}
	def := quote(c.Name) + " " + kind
	if c.ExplicitNull {
		def += " DEFAULT NULL"
	} else if c.Default != nil {
		value, err := c.literal()
		if err != nil {
			return "", err
		}
		def += " DEFAULT " + value
	}
	if !c.Nullable {
		def += " NOT NULL"
	}
	return def, nil
}

func (c column) literal() (string, error) {
	switch v := c.Default.(type) {
	case json.Number:
		if c.Type == "float" {
			return v.String(), nil
		}
		if _, err := v.Int64(); err == nil && (c.Type == "integer" || c.Type == "bigint") {
			return v.String(), nil
		}
	case bool:
		if c.Type == "boolean" {
			if v {
				return "TRUE", nil
			}
			return "FALSE", nil
		}
	case string:
		if (c.Type == "string" || c.Type == "text") && !strings.ContainsAny(v, "\x00\r\n") {
			return "'" + strings.ReplaceAll(v, "'", "''") + "'", nil
		}
	}
	return "", errors.New("unsupported column default")
}

func (k foreignKey) sql() string {
	def := fmt.Sprintf(`CONSTRAINT %s FOREIGN KEY (%s) REFERENCES %s ("id")`, quote(k.Name), quote(k.Field), quote(k.Target))
	actions := map[string]string{"cascade": "CASCADE", "nullify": "SET NULL", "restrict": "RESTRICT"}
	if k.Delete != "" {
		def += " ON DELETE " + actions[k.Delete]
	}
	if k.Update != "" {
		def += " ON UPDATE " + actions[k.Update]
	}
	return def
}

func (idx index) sql(fields map[string]string) (string, error) {
	keys := make([]string, len(idx.Fields))
	seen := map[string]bool{}
	for i, name := range idx.Fields {
		if fields[name] == "" || seen[name] {
			return "", errors.New("missing or duplicate index column")
		}
		seen[name] = true
		keys[i] = quote(name)
	}
	kind := "INDEX"
	if idx.Unique {
		kind = "UNIQUE INDEX"
	}
	return fmt.Sprintf("CREATE %s %s ON %s (%s);\n", kind, quote(idx.Name), quote(idx.Table), strings.Join(keys, ", ")), nil
}
