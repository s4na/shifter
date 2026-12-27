package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMutationConversion(t *testing.T) {
	dir := t.TempDir()
	fixture(t, dir, "shop.go", `package shop
func Add() { db.Exec("INSERT INTO trays(id, label, bin, payload, note) VALUES (?, ?, ?, ?, '#{abort} ?;')", id, label, bin, data) }
func Move() { tx.ExecContext(ctx, "UPDATE trays SET label=?, bin=? WHERE id=? AND bin=?", label, bin, id, old) }
func Remove() { db.Exec("DELETE FROM trays WHERE bin=?", bin) }
func Clear() { db.Exec("DELETE FROM trays") }`)
	out := filepath.Join(t.TempDir(), "adapter")
	t.Run("inspect and generate without Ruby", func(t *testing.T) {
		t.Setenv("RUBYOPT", "-rmissing_setup")
		if err := run([]string{"mutations", "to-rails", dir}); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{
			{"mutations", "to-rails", dir, out},
			{"mutations", "--partial", "to-rails", dir},
			{"mutations", "--partial", "to-go", dir, out},
		} {
			if run(args) == nil {
				t.Fatal("accepted", args)
			}
		}
		if _, err := os.Stat(out); !os.IsNotExist(err) {
			t.Fatal("unexpected output", err)
		}
		args := []string{"mutations", "--partial", "to-rails", dir, out}
		if err := run(args); err != nil {
			t.Fatal(err)
		}
		if err := run(args); !os.IsExist(err) {
			t.Fatal("unexpected overwrite", err)
		}
	})
	dispatch(t, out, "ruby", "-e", `
require "json"
require_relative "shifted_mutations"
def expect_error(type)
  yield
  abort "expected #{type}"
rescue type
end

report = JSON.parse(File.read("mutations.json"))
abort unless report.fetch("issues").size == 1
abort unless report.fetch("mutations").map { |m| m.fetch("name") } == %w[Add Move Remove]

ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: "check.sqlite3")
db = ActiveRecord::Base.connection
db.execute("CREATE TABLE trays (id INTEGER PRIMARY KEY, label TEXT, bin INTEGER, payload BLOB, note TEXT)")
rows = -> { db.select_rows("SELECT * FROM trays ORDER BY id") }
writes = ShiftedMutations
opts = {allow_write: true}
expect_error(ArgumentError) { writes.apply("Add", 1, "a", 2, nil, **opts) }
text = "a'); DELETE FROM trays; --"
blob = "\x00\xff".b
db.transaction do
  expect_error(ArgumentError) { writes.apply("Add", 1, "a", 2, nil) }
  expect_error(ArgumentError) { writes.apply("Remove", 2, allow_write: "true") }
  expect_error(ArgumentError) { writes.apply("Remove", **opts) }
  expect_error(ArgumentError) { writes.apply("Remove", [2], **opts) }
  expect_error(RangeError) { writes.apply("Remove", 2**63, **opts) }
  expect_error(RangeError) { writes.apply("Remove", Float::NAN, **opts) }
  expect_error(ArgumentError) { writes.apply("Remove", "\xff", **opts) }
  expect_error(KeyError) { writes.apply("Clear", **opts) }
  ActiveRecord::Base.while_preventing_writes do
    expect_error(ActiveRecord::ReadOnlyError) { writes.apply("Add", 1, "a", 2, nil, **opts) }
  end
  abort unless rows.call.empty?
  abort unless writes.apply("Add", 1, text, 2, blob, **opts) == 1
  abort unless writes.apply("Add", 2, nil, 3, nil, **opts) == 1
end
expected = [[1, text, 2, blob, '#{abort} ?;'], [2, nil, 3, nil, '#{abort} ?;']]
abort unless rows.call == expected
db.transaction do
  abort unless writes.apply("Move", "ink", 3, 1, 7, **opts) == 0
  abort unless writes.apply("Move", "ink", 3, 1, 2, **opts) == 1
  abort unless rows.call.first == [1, "ink", 3, blob, '#{abort} ?;']
  abort unless writes.apply("Remove", 3, **opts) == 2
  abort unless rows.call.empty?
  raise ActiveRecord::Rollback
end
abort unless rows.call == expected
expect_error(ActiveRecord::RecordNotUnique) do
  db.transaction do
    writes.apply("Remove", 2, **opts)
    writes.apply("Add", 2, "duplicate", 1, nil, **opts)
  end
end
abort unless rows.call == expected
db.transaction { writes.apply("Remove", 3, **opts) }
abort unless rows.call == expected.take(1)

# Check the database transaction as well as Active Record's wrapper.
checked = false
begin
  db.transaction do
    expect_error(ActiveRecord::RecordNotUnique) do
      db.execute("INSERT OR ROLLBACK INTO trays(id) VALUES (1)")
    end
    expect_error(ArgumentError) { writes.apply("Remove", 2, **opts) }
    checked = true
    raise ActiveRecord::Rollback
  end
rescue ActiveRecord::StatementInvalid
  # SQLite already rolled back, so Rails may attempt a second rollback.
  raise unless checked
end
abort unless checked && rows.call == expected.take(1)
`)
}
