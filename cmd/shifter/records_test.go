package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRecordConversion(t *testing.T) {
	for _, tc := range []struct{ direction, source, code string }{
		{"to-go", `ActiveRecord::Schema.define do
  create_table("trays") { |t| t.string "label"; t.integer "capacity" }
  create_table("links", id: false) { |t| t.integer "owner" }
end`, "records.go"},
		{"to-rails", "CREATE TABLE trays (id INTEGER PRIMARY KEY, label TEXT, capacity INTEGER); CREATE TABLE links (owner INTEGER);", "shifted_records.rb"},
	} {
		dir := t.TempDir()
		fixture(t, dir, "schema", tc.source)
		file := filepath.Join(dir, "schema")
		out := filepath.Join(dir, "records")
		if err := run([]string{"records", tc.direction, file, out}); err == nil {
			t.Fatal("accepted partial input")
		}
		args := []string{"records", "--partial", tc.direction, file, out}
		if err := run(args); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{tc.code, "records.json"} {
			data, err := os.ReadFile(filepath.Join(out, name))
			if err != nil || len(data) == 0 {
				t.Fatal(name, err)
			}
		}
		if err := run(args); !os.IsExist(err) {
			t.Fatal("unexpected overwrite", err)
		}
	}
}
