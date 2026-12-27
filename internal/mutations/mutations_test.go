package mutations

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/source"
)

func writeSource(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestInspect(t *testing.T) {
	dir := t.TempDir()
	writeSource(t, dir, "sql.go", `package shop
const table = "trays"
func init() { panic("must not run") }`)
	writeSource(t, dir, "save.go", `package shop
func Save() {
 db.Exec("INSERT INTO "+table+"(id, label, note) VALUES (?, ?, 'it''s ?;');", id, format(label))
 tx.ExecContext(ctx, "update trays set label=?, note=NULL where id=? and rank < 10", label, id)
 (tx.Exec)("DELETE FROM trays WHERE id=? AND parent_id=?", id, id)
}`)
	writeSource(t, dir, "save_test.go", "not Go")
	report, err := Go(dir)
	want := []source.SQLCall{
		{Name: "Save", File: "save.go", Line: 3, Method: "Exec", SQL: "INSERT INTO trays(id, label, note) VALUES (?, ?, 'it''s ?;');", Args: []string{"id", "arg2"}},
		{Name: "Save_2", File: "save.go", Line: 4, Method: "ExecContext", SQL: "update trays set label=?, note=NULL where id=? and rank < 10", Args: []string{"label", "id"}},
		{Name: "Save_3", File: "save.go", Line: 5, Method: "Exec", SQL: "DELETE FROM trays WHERE id=? AND parent_id=?", Args: []string{"id", "id_2"}},
	}
	if err != nil || len(report.Issues) != 0 || !reflect.DeepEqual(report.Mutations, want) {
		t.Fatalf("%v %+v", err, report)
	}
}

func TestUnsupportedCalls(t *testing.T) {
	dir := t.TempDir()
	writeSource(t, dir, "calls.go", `package shop
func Write(sql string) {
//line other.go:100
 db.Exec(sql)
 db.Exec("UPDATE trays SET label = ?", "private")
 db.ExecContext(ctx, "DELETE FROM trays WHERE id=?", args...)
 db.ExecContext(ctx)
 db.Exec("DELETE FROM trays WHERE id=?")
 db.Exec("INSERT INTO trays(id) VALUES (?)", id, extra)
 indirect := db.Exec
}`)
	report, err := Go(dir)
	if err != nil || len(report.Mutations) != 0 || len(report.Issues) != 7 {
		t.Fatal(err, report)
	}
	for i, issue := range report.Issues {
		if issue.File != "calls.go" || issue.Line != i+4 || issue.Reason == "" {
			t.Fatal(issue)
		}
	}
	if strings.Contains(fmt.Sprint(report.Issues), "private") {
		t.Fatal("copied value into diagnostics")
	}
}

func TestRejectUnsafeSQL(t *testing.T) {
	for _, sql := range []string{
		"DROP TABLE trays", "PRAGMA writable_schema = ?", "SELECT ?",
		"INSERT INTO trays(id) VALUES (1)", "INSERT OR REPLACE INTO trays(id) VALUES (?)",
		"INSERT INTO trays(id, ID) VALUES (?, ?)", "INSERT INTO trays(id) VALUES (?, ?)",
		"INSERT INTO trays(id) SELECT ?", "INSERT INTO trays(id) VALUES (?),(?)",
		"INSERT INTO trays(id) VALUES (load_extension(?))",
		"UPDATE trays SET label=?", "UPDATE trays SET label='WHERE id=?'",
		"UPDATE trays SET label=? WHERE 1", "UPDATE trays SET label=? WHERE id=1",
		"UPDATE trays SET label=?, LABEL=? WHERE id=?",
		"DELETE FROM trays", "DELETE FROM trays WHERE id < ?",
		"DELETE FROM trays WHERE id=? OR 1", "DELETE FROM trays WHERE id=?; DELETE FROM trays",
		"DELETE FROM trays WHERE id=? -- trailing", "DELETE FROM trays WHERE id=? /* comment */",
		"DELETE FROM trays WHERE id=?;;", "DELETE FROM trays WHERE id=?\x00",
		"DELETE FROM trays WHERE id=? AND label='\xff'",
		"DELETE FROM trays WHERE id=?1", "DELETE FROM trays WHERE id=:id",
		"DELETE FROM sqlite_sequence WHERE name=?",
	} {
		if validate(sql, strings.Count(sql, "?")) == "" {
			t.Errorf("accepted %q", sql)
		}
	}
	for _, expr := range []string{"?", "1", "TRUE", "false", "current_time", "current_date", "CURRENT_TIMESTAMP", "'label'", `"missing"`} {
		sql := "DELETE FROM trays WHERE " + expr + " = ?"
		if validate(sql, strings.Count(sql, "?")) == "" {
			t.Errorf("accepted %q", sql)
		}
	}
}
