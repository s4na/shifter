package records

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestSQLiteReadColumns(t *testing.T) {
	r, err := SQLite([]byte(`
-- CREATE TABLE skipped (...);
CREATE TABLE IF NOT EXISTS "plans" (
  [code] INTEGER PRIMARY KEY AUTOINCREMENT,
  slug VARCHAR(50) COLLATE nocase NOT NULL,
  comment TEXT DEFAULT 'it''s private; /* not SQL */',
  kind_id BIGINT REFERENCES kinds(code) ON DELETE SET NULL,
  weight DOUBLE PRECISION DEFAULT -0.5 CHECK (weight IN (0, 0.5, 1)),
  published BOOLEAN NOT NULL DEFAULT 0,
  payload BLOB DEFAULT X'00FF',
  updated DATETIME(6) DEFAULT (strftime('%Y,%s', 'now')),
  CONSTRAINT pair UNIQUE (slug, updated),
  FOREIGN KEY (kind_id) REFERENCES kinds(code)
);
CREATE UNIQUE INDEX plans_slug ON plans (slug);
/* CREATE TABLE fake (id int); */
create table kinds (code TEXT, title TEXT, primary key(code)) without rowid
`))
	want := []Table{
		{"plans", "code", []Column{
			{"code", "integer", false}, {"slug", "string", false}, {"comment", "string", true}, {"kind_id", "integer", true},
			{"weight", "float", true}, {"published", "boolean", false}, {"payload", "binary", true}, {"updated", "datetime", true},
		}, nil},
		{"kinds", "code", []Column{{"code", "string", false}, {"title", "string", true}}, nil},
	}
	if err != nil || len(r.Issues) > 0 || !reflect.DeepEqual(r.Tables, want) {
		t.Fatalf("%v %+v", err, r)
	}
}

func TestSQLiteRejectsAmbiguousLayouts(t *testing.T) {
	r, err := SQLite([]byte(`CREATE TABLE valid(code INTEGER, PRIMARY KEY(code DESC));
CREATE TABLE loose(code TEXT PRIMARY KEY);
CREATE TABLE loose_int(code INT PRIMARY KEY);
CREATE TABLE loose_order(code INTEGER PRIMARY KEY DESC);
CREATE TABLE no_key(some_text TEXT);
CREATE TABLE many(k integer,p text, primary key(k,p));
CREATE TABLE unknown(k integer primary key,v unsupported);
CREATE VIRTUAL TABLE search USING fts5(description);
INSERT INTO valid VALUES ('do not include this');
CREATE TABLE strict_key(code TEXT PRIMARY KEY) STRICT;`))
	if err != nil || len(r.Tables) != 2 || r.Tables[0].Name != "valid" || r.Tables[1].Name != "strict_key" || strings.Contains(fmt.Sprint(r), "do not include this") {
		t.Fatalf("%v %+v", err, r)
	}
	var lines []int
	for _, issue := range r.Issues {
		if issue.Reason == "" {
			t.Fatal(issue)
		}
		lines = append(lines, issue.Line)
	}
	if !slices.Equal(lines, []int{2, 3, 4, 5, 6, 7, 8, 9}) {
		t.Fatal(r)
	}
}

func TestSQLiteRejectsBrokenOrStaleDump(t *testing.T) {
	const ddl = "CREATE TABLE items (n INTEGER PRIMARY KEY);"
	for _, tail := range []string{"/*", "SELECT '", "(", ")", "DROP TABLE items", "ALTER TABLE items ADD COLUMN v TEXT", ddl} {
		r, err := SQLite([]byte(ddl + tail))
		if err == nil || len(r.Tables) != 0 {
			t.Fatalf("accepted %q: %+v", tail, r)
		}
	}
}

func TestSQLiteSkipsReservedAttributes(t *testing.T) {
	r, err := SQLite([]byte("CREATE TABLE good(id INTEGER PRIMARY KEY, type TEXT);\nCREATE TABLE bad(id INTEGER PRIMARY KEY, save TEXT);\nCREATE TABLE broken(attributes INTEGER PRIMARY KEY);"))
	if err != nil || len(r.Tables) != 1 || r.Tables[0].Name != "good" || len(r.Issues) != 2 || r.Issues[0].Line != 2 || r.Issues[1].Line != 3 {
		t.Fatal(err, r)
	}
	if _, err := Generate("to-rails", r, false); err == nil {
		t.Fatal("failed to stop on reserved names")
	}
	files, err := Generate("to-rails", r, true)
	if err != nil || strings.Count(string(files["shifted_records.rb"]), "class ") != 1 {
		t.Fatal(err, r)
	}
}
