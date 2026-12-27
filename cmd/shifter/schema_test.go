package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestIndependentSchema(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "app/bad.rb", "raise 'never read controllers'")
	dest := filepath.Join(t.TempDir(), "db")
	cmd := []string{"schema", "to-sqlite", root, dest}
	if err := run(cmd); err == nil {
		t.Fatal("accepted missing schema")
	}
	fixture(t, root, "db/schema.rb", `ActiveRecord::Schema[8.2].define do
 create_table :tints do |t|
   t.json :colors
 end
 create_virtual_table "palette", "fts5", ["hue"]
end`)
	if err := run(cmd); err != nil {
		t.Fatal(err)
	}
	if err := run(cmd); err == nil {
		t.Fatal("overwrote the existing output")
	}
	entries, err := os.ReadDir(dest)
	if err != nil || len(entries) != 1 || entries[0].Name() != "schema.sql" {
		t.Fatal("expected only the schema script")
	}
	ddl, err := os.ReadFile(filepath.Join(dest, "schema.sql"))
	if err != nil || !bytes.Contains(ddl, []byte("CREATE VIRTUAL TABLE")) || !bytes.Contains(ddl, []byte(" JSON")) {
		t.Fatal("incomplete SQLite schema")
	}
}
