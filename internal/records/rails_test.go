package records

import (
	"reflect"
	"testing"
)

func TestRailsLayouts(t *testing.T) {
	t.Setenv("RUBYOPT", "-rmissing_initializer")
	report, err := Rails([]byte(`ActiveRecord::Schema[8.1].define(version: 10) do
  create_table :depots, force: :cascade do |d|
    d.string :city, :zone, null: false
    d.column "floor", :bigint
    d.boolean :locked, default: false
    d.float :temperature
    d.json :details, default: -> { raise "not evaluated" }
    d.timestamps
    d.index ["city", "zone"], unique: true
  end
  create_table "parcels", id: :uuid, primary_key: :tracking do |t|
    t.binary "seal", limit: 12
    t.date "arrival", null: false
    t.uuid "parent_ref"
    t.text "note"
  end
  create_table :counters, id: false do |record|
    record.primary_key :label, :string
    record.integer :total, null: false
  end
  add_foreign_key :parcels, :depots
end`))
	if err != nil || len(report.Issues) > 0 {
		t.Fatal(err, report.Issues)
	}
	want := []Table{
		{"depots", "id", []Column{
			{"id", "integer", false},
			{"city", "string", false},
			{"zone", "string", false},
			{"floor", "integer", true},
			{"locked", "boolean", true},
			{"temperature", "float", true},
			{"details", "json", true},
			{"created_at", "datetime", false},
			{"updated_at", "datetime", false},
		}, []string{"locked", "details"}},
		{"parcels", "tracking", []Column{
			{"tracking", "uuid", false},
			{"seal", "binary", true},
			{"arrival", "date", false},
			{"parent_ref", "uuid", true},
			{"note", "string", true},
		}, nil},
		{"counters", "label", []Column{
			{"label", "string", false},
			{"total", "integer", false},
		}, nil},
	}
	if !reflect.DeepEqual(report.Tables, want) {
		t.Fatalf("got %+v, want %+v", report.Tables, want)
	}
}

func TestRailsSkipsIncompleteTables(t *testing.T) {
	report, err := Rails([]byte(`ActiveRecord::Schema.define do
  create_table("empty_key", id: false) { |t| t.integer :size }
  create_table("many_keys", primary_key: [:a, :b]) { |t| t.string :a, :b }
  create_table("wrong_type") { |t| t.decimal :cost }
  create_table("dynamic") { |t| t.string ENV.fetch("COL") }
  create_table("flags") { |t| t.boolean :flag, null: allow_null? }
  create_table("lists") { |t| t.string :items, array: true }
  create_table("mixed") { |t| t.string :text; t.date :due if scheduled? }
  create_table("twice") { |t| t.string :code }
  create_table("twice") { |t| t.binary :code }
  create_table("double_key") { |t| t.string :code, primary_key: true }
  create_table("identifiers") { |t| t.string "contains spaces" }
  execute "CREATE TABLE ..."
  raise "never execute input"
  create_table("nested") { |t| t.string :a, default: t.string(:b) }
  create_table("ready", id: false) { |t| t.string :key, primary_key: true }
end`))
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Tables) != 1 || report.Tables[0].Name != "ready" || report.Tables[0].Key != "key" ||
		!reflect.DeepEqual(report.Tables[0].Columns, []Column{{"key", "string", false}}) {
		t.Fatalf("got %+v", report.Tables)
	}
	lines := []int{2, 3, 4, 5, 6, 7, 8, 10, 11, 12, 13, 14, 15}
	if len(report.Issues) != len(lines) {
		t.Fatal(report.Issues)
	}
	for i, issue := range report.Issues {
		if issue.Line != lines[i] || issue.Reason == "" {
			t.Fatal(issue)
		}
	}
}

func TestRailsSchemaInputErrors(t *testing.T) {
	for _, source := range []string{"ActiveRecord::Schema.define do", "other.define { raise }"} {
		if _, err := Rails([]byte(source)); err == nil {
			t.Fatalf("accepted %q", source)
		}
	}
}
