package schema

import (
	"strings"
	"testing"
)

func TestSchemaInflections(t *testing.T) {
	const source = `ActiveRecord::Schema[8.2].define do
  create_table :cacti do |t|
    t.string :variety
  end
  create_table :pots do |t|
    t.integer :cactus_id
  end
  create_table :cuttings do |t|
    t.references :cactus, foreign_key: true
  end
  add_foreign_key :pots, :cacti
end`
	const rules = `ActiveSupport::Inflector.inflections(:en) do |words|
  words.irregular "cactus", "cacti"
  words.acronym "UV"
end`
	ddl, err := CompileWithInflections(source, rules)
	if err != nil {
		t.Fatal(err)
	}
	exerciseSQLite(t, ddl, `
require "sqlite3"
db = SQLite3::Database.new(":memory:")
db.execute_batch(STDIN.read)
%w[pots cuttings].each do |table|
  raise unless db.execute("PRAGMA foreign_key_list(#{table})").map { |key| key[2..4] } ==
               [["cacti", "cactus_id", "id"]]
end
`)
	// A later compilation must not inherit another application's rules.
	reject(t, source)
}

func TestRejectUnsupportedInflections(t *testing.T) {
	const valid = `ActiveSupport::Inflector.inflections do |i|
  i.irregular "cactus", "cacti"
end`
	if _, err := CompileWithInflections(sample, valid); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{
		{"Inflector", "Other"},
		{"inflections", "inflections(:fr)"},
		{"|i|", "|i, x = dynamic|"},
		{"i.irregular", "other.irregular"},
		{"i.irregular", "i&.irregular"},
		{"i.irregular", "i.plural"},
		{"cactus", "#{dynamic}"},
		{"cacti", "cacti.*"},
		{`"cacti"`, "plural"},
		{`"cacti"`, `"cacti" do; dynamic; end`},
		{`i.irregular "cactus", "cacti"`, `i.acronym "U.*"`},
		{"end", "end\nother"},
		{"end", "end\n__END__\nother"},
		{"end", "end\x00"},
		{"end", "end\xff"},
	} {
		t.Run(pair[1], func(t *testing.T) {
			rules := strings.Replace(valid, pair[0], pair[1], 1)
			if ddl, err := CompileWithInflections(sample, rules); err == nil || ddl != nil {
				t.Fatal("accepted an unsupported initializer")
			}
		})
	}
}
