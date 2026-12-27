package records

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadAdapters(t *testing.T) {
	ddl := []byte("CREATE TABLE drawers (id INTEGER PRIMARY KEY, type TEXT NOT NULL, price REAL, details BLOB)")
	source, err := SQLite(ddl)
	if err != nil {
		t.Fatal(err)
	}
	out, err := Generate("to-rails", source, false)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "shifted_records.rb"), out["shifted_records.rb"], 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "ruby", "-e", `
require_relative "shifted_records"
ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: ":memory:")
db = ActiveRecord::Base.connection
db.execute(STDIN.read)
db.execute("INSERT INTO drawers (id,type,details) VALUES (1,'plain',x'00ff')")
item = ShiftedRecords::DrawersRow.find(1)
abort unless item.readonly? && item.type == "plain" && item.price.nil? && item.details.bytes == [0,255]
abort unless ShiftedRecords::DrawersRow.find_by(id: 2).nil?
`)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(string(ddl))
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(data))
	}
}

func TestGoFields(t *testing.T) {
	input, err := Rails([]byte(`ActiveRecord::Schema.define do
  create_table "racks", id: :uuid do |t|
    t.boolean "empty", null: false
    t.text "label"
    t.timestamps
  end
end`))
	if err != nil {
		t.Fatal(err)
	}
	files, err := Generate("to-go", input, false)
	if err != nil {
		t.Fatal(err)
	}
	out := string(files["records.go"])
	for _, token := range []string{"FindRacks", "key []byte", "[empty]", "*string", "CAST([updated_at] AS TEXT)", "[id] = ?", "&row.UpdatedAt"} {
		if !strings.Contains(out, token) {
			t.Fatalf("missing %s", token)
		}
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "records.go"), files["records.go"], 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "go", "build", "records.go")
	cmd.Dir = dir
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(data))
	}
}

func TestRejectUnsafeOrAmbiguousRecords(t *testing.T) {
	table := Table{Name: "racks", Key: "id", Columns: []Column{{Name: "id", Kind: "integer"}}}
	for _, tc := range []Report{
		{Tables: []Table{table, table}},
		{Tables: []Table{{Name: "a/b"}}},
		{Tables: []Table{{Name: "safe", Key: "a", Columns: []Column{{Name: "a", Kind: "integer"}, {Name: "a'", Kind: "string"}}}}},
		{Tables: []Table{table}, Issues: []Issue{{Line: 1, Reason: "not supported"}}},
	} {
		if _, err := Generate("to-go", tc, false); err == nil {
			t.Fatal("accepted invalid report")
		}
	}
}
