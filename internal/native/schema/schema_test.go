package schema

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"
)

const sample = `ActiveRecord::Schema[8.1].define(version: 2026_01_01_000001) do
  create_table "gardens", force: :cascade do |t|
    t.string "label", limit: 30, null: false
    t.index ["label"], name: "garden_label", unique: true
  end
  create_table :plots, force: true do |row|
    row.references :garden, null: false, foreign_key: true
    row.bigint :area, default: -4
    row.boolean :available, default: false, null: false
    row.text :note, default: "seed'); DELETE FROM gardens; --"
    row.float :cost, default: 1.25
    row.date :checked, default: nil
    row.timestamps null: true, precision: 3
  end
  add_index :plots, [:garden_id, :area], unique: true
  create_table :paths, id: false do |t|
    t.integer :start_id
    t.belongs_to :plot, index: {unique: true, name: "path_plot"}
    t.timestamps
  end
  add_foreign_key :paths, :gardens, column: :start_id, on_delete: :nullify, on_update: :cascade
  add_foreign_key :paths, :plots, on_delete: :cascade
end`

// The test runner executes only generated SQL for the fixed synthetic
// example above, on throwaway in-memory SQLite connections.
func TestSQLite(t *testing.T) {
	ddl, err := Compile(sample)
	if err != nil {
		t.Fatal(err)
	}
	const exercise = `
require "sqlite3"

def violation
  yield
  raise "accepted invalid operation"
rescue SQLite3::ConstraintException
end

sql = STDIN.read
db = SQLite3::Database.new(":memory:")
db.execute_batch(sql)
raise unless db.get_first_value("PRAGMA foreign_keys") == 1 && !db.transaction_active?
raise unless db.execute("PRAGMA table_info(paths)").map { |row| row[1..3] } == [
  ["start_id", "INTEGER", 0], ["plot_id", "INTEGER", 0],
  ["created_at", "DATETIME(6)", 1], ["updated_at", "DATETIME(6)", 1]
]
raise unless db.execute("PRAGMA table_info(plots)")[-3][4] == "NULL"
raise unless db.execute("PRAGMA table_info(plots)").last[2..3] == ["DATETIME(3)", 0]
raise unless db.execute("PRAGMA index_list(plots)").map { |row| row[1] }.sort ==
             ["index_plots_on_garden_id", "index_plots_on_garden_id_and_area"]
raise unless db.execute("PRAGMA index_info(index_plots_on_garden_id_and_area)").map(&:last) == ["garden_id", "area"]
db.execute("INSERT INTO gardens (label) VALUES ('East'), ('West')")
violation { db.execute("INSERT INTO gardens (label) VALUES ('West')") }
violation { db.execute("INSERT INTO plots DEFAULT VALUES") }
violation { db.execute("INSERT INTO plots (garden_id) VALUES (3)") }
db.execute("INSERT INTO plots (garden_id) VALUES (1)")
violation { db.execute("INSERT INTO plots (garden_id) VALUES (1)") }
raise unless db.get_first_row("SELECT id,area,available,note,cost FROM plots") ==
             [1,-4,0,"seed'); DELETE FROM gardens; --",1.25]
db.execute("INSERT INTO paths VALUES (2,1,'2026-01-01','2026-01-02')")
violation { db.execute("DELETE FROM gardens WHERE id = 1") }
db.execute("UPDATE gardens SET id = 3 WHERE id = 2")
raise unless db.get_first_value("SELECT start_id FROM paths") == 3
db.execute("DELETE FROM gardens WHERE id = 3")
raise unless db.get_first_row("SELECT start_id FROM paths") == [nil]
db.execute("DELETE FROM plots")
raise unless db.get_first_value("SELECT count(*) FROM paths") == 0

used = SQLite3::Database.new(":memory:")
used.execute("CREATE TABLE untouched (qty INTEGER)")
used.execute("INSERT INTO untouched VALUES (9)")
violation { used.execute_batch(sql) }
raise if used.transaction_active?
raise unless used.execute("SELECT name FROM sqlite_schema") == [["untouched"]]
raise unless used.get_first_value("SELECT qty FROM untouched") == 9
`
	cmd := exec.CommandContext(t.Context(), "ruby", "-e", exercise)
	cmd.Dir = t.TempDir()
	cmd.Stdin = bytes.NewReader(ddl)
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
}

func TestRejectEntireSchema(t *testing.T) {
	for _, pair := range [][2]string{
		{"[8.1]", "[dynamic]"},
		{"version:", "unknown:"},
		{"force: :cascade", "options: 'STRICT'"},
		{"do |t|", "do |t, x = side_effect|"},
		{"t.string", "other.string"},
		{"t.string", "t.virtual"},
		{"limit: 30", "collation: :nocase"},
		{"limit: 30", "null: true"},
		{"limit: 30", "limit: 1 + 2"},
		{"null: false", "null: nil"},
		{"unique: true", "where: 'id > 1'"},
		{"unique: true", "unique: dynamic"},
		{"unique: true", "order: :desc"},
		{"garden_label", "gardens"},
		{"[:garden_id, :area]", "[:garden_id, :missing]"},
		{"[:garden_id, :area]", `"lower(area)"`},
		{":area, default", ":id, default"},
		{"t.integer :start_id", "t.integer :id\n    t.integer :start_id"},
		{"foreign_key: true", "polymorphic: true"},
		{"foreign_key: true", "foreign_key: {to_table: :other}"},
		{"default: false", "default: 1"},
		{"default: -4", "default: 9223372036854775808"},
		{"t.integer :start_id", "t.integer :start_id, limit: 1, default: 128"},
		{"default: -4", "default: -> { 'CURRENT_TIMESTAMP' }"},
		{"seed", "#{call}"},
		{"seed", `\x00`},
		{"precision: 3", "precision: 7"},
		{"on_update: :cascade", "validate: false"},
		{"on_update: :cascade", "on_update: :unknown"},
		{"column: :start_id", "column: :missing"},
		{"add_foreign_key :paths, :plots", "add_foreign_key :paths, :other"},
		{"  add_index", "  add_check_constraint :gardens, 'id > 0'\n  add_index"},
	} {
		t.Run(pair[1], func(t *testing.T) {
			s := strings.Replace(sample, pair[0], pair[1], 1)
			if s == sample {
				t.Fatal("missing fixture fragment")
			}
			reject(t, s)
		})
	}
	for _, suffix := range []string{"\nexecute 'SELECT 1'", "\n__END__\nunknown", "\n)", "\x00", "\xff"} {
		reject(t, sample+suffix)
	}
}

func reject(t *testing.T, source string) {
	t.Helper()
	if ddl, err := Compile(source); err == nil || ddl != nil {
		t.Fatal("accepted an incomplete or unsupported schema")
	}
}
