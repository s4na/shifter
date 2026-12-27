package queries

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func modelFile(t *testing.T, dir, name, code string) {
	t.Helper()
	path := filepath.Join(dir, "app/models", name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
}

func writeSchema(t *testing.T, root, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "db"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "db/schema.rb"), []byte("ActiveRecord::Schema.define do\n"+body+"\nend"), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestRailsScopeExpressions(t *testing.T) {
	t.Setenv("RUBYOPT", "-rmissing_setup")
	root := t.TempDir()
	modelFile(t, root, "application_record.rb", `class ApplicationRecord < ActiveRecord::Base
  primary_abstract_class
end`)
	writeSchema(t, root, `create_table "supply_batches" do |t|
 t.boolean "open"
 t.string "label"
 t.integer "cost"
end`)
	modelFile(t, root, "batch.rb", `class SupplyBatch < ApplicationRecord
  raise "do not load this model"
  scope :choose, ->(zone, minimum) {
    where("weight >= ?", minimum).where.not(zone: zone, packed_at: nil)
      .where(open: true).order(:bin, weight: :desc)
  }
  scope :quoted, -> { where(label: "owner's", cost: 42).order("lower(label)") }
  scope :inside, ->(area) { where(area:).where.not(backup: area) }
end`)
	report, err := Rails(root)
	if err != nil || len(report.Issues) > 0 {
		t.Fatal(err, report.Issues)
	}
	const file = "app/models/batch.rb"
	want := []Query{
		{Name: "supply_batch_choose", File: file, Line: 3, Args: []string{"minimum", "zone"},
			SQL: "SELECT * FROM [supply_batches] WHERE [weight] >= ? AND NOT ([zone] = ? AND [packed_at] IS NULL) AND [open] = 1 ORDER BY [bin] ASC, [weight] DESC"},
		{Name: "supply_batch_quoted", File: file, Line: 7, Args: []string{},
			SQL: "SELECT * FROM [supply_batches] WHERE [label] = 'owner''s' AND [cost] = 42 ORDER BY LOWER([label]) ASC"},
		{Name: "supply_batch_inside", File: file, Line: 8, Args: []string{"area", "area"},
			SQL: "SELECT * FROM [supply_batches] WHERE [area] = ? AND NOT ([backup] = ?)"},
	}
	if !reflect.DeepEqual(report.Queries, want) {
		t.Fatalf("got %+v, want %+v", report.Queries, want)
	}
}

func TestRailsRejectsAmbiguousScopes(t *testing.T) {
	root := t.TempDir()
	modelFile(t, root, "application_record.rb", `class ApplicationRecord < ActiveRecord::Base
  self.abstract_class = true
end`)
	modelFile(t, root, "parcel.rb", `class Parcel < ActiveRecord::Base
  belongs_to :office
  enum :stage, [:trial, :live]
  scope :assigned, ->(office) { where(office:) }
  scope :queued, -> { where(stage: "trial") }
  scope :with_extra, -> { joins(:office).where(open: true) }
  scope :partial, ->(x) { where(weight: x) if x }
  scope :raw, ->(x) { where("id = ? OR 1", x) }
  scope :bad, -> { order("label; DROP TABLE x") }
  scope :dynamic, ->(x) { where(label: "#{x}") }
  scope :deep, -> { where(office: { area: 2 }) }
  scope :unknown, -> { where(weight: 2) } if enabled?
  scope :duplicate, -> { order(:office_id) }
  scope :duplicate, -> { order(:cost) }
  scope :placeholder, -> { where(label: "?") }
end
class Audit < ApplicationRecord
  scope :high, -> { where(weight: 3) }
  default_scope { where(visible: true) }
end
class Bag < ApplicationRecord
  self.table_name = "custom"
  scope :ready, -> { where(open: false) }
end`)
	modelFile(t, root, "extra/line.rb", `module Extra
  included { scope :brief, -> { order(:cost) } }
end`)
	report, err := Rails(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Queries) != 0 || len(report.Issues) != 16 {
		t.Fatalf("got %+v", report)
	}
	for _, issue := range report.Issues {
		if issue.Reason == "" || issue.Line < 1 || issue.File == "" {
			t.Fatal(issue)
		}
	}
}

func TestRailsInheritedDefaults(t *testing.T) {
	root := t.TempDir()
	modelFile(t, root, "bag.rb", `class Bag < ApplicationRecord
  scope :ready, -> { order(:id) }
end`)
	modelFile(t, root, "parent.rb", `class ApplicationRecord < ActiveRecord::Base
  primary_abstract_class
  default_scope { where(available: true) }
end`)
	report, err := Rails(root)
	if err != nil || len(report.Queries) != 0 || len(report.Issues) != 2 {
		t.Fatal(err, report)
	}
}

func TestRailsRequiresKnownAbstractBase(t *testing.T) {
	for _, tt := range []struct {
		name, base string
		issues     int
	}{
		{"inherited filter", `class BaseRecord < ActiveRecord::Base
  self.abstract_class = true
  default_scope { where(visible: true) }
end
class ApplicationRecord < BaseRecord
  primary_abstract_class
end`, 2},
		{"inherited table", `class BaseRecord < ActiveRecord::Base
  self.abstract_class = true
  self.table_name = "custom"
end
class ApplicationRecord < BaseRecord
  primary_abstract_class
end`, 1},
		{"unknown parent", `class ApplicationRecord < AnotherRecord
  primary_abstract_class
end`, 1},
		{"concrete parent", `class ApplicationRecord < ActiveRecord::Base
  self.abstract_class = false
end`, 1},
		{"overridden filter", `class ApplicationRecord < ActiveRecord::Base
  primary_abstract_class
  def self.default_scope = where(visible: true)
end`, 1},
		{"conditional table", `class ApplicationRecord < ActiveRecord::Base
  primary_abstract_class
  self.table_name = "custom" if enabled?
end`, 1},
		{"reopened parent", `class ApplicationRecord < ActiveRecord::Base
  primary_abstract_class
end
class ::ApplicationRecord
  default_scope { where(visible: true) }
end`, 2},
		{"inherited ignored columns", `class ApplicationRecord < ActiveRecord::Base
  primary_abstract_class
  self.ignored_columns += ["retired"]
end`, 1},
		{"overridden projection", `class ApplicationRecord < ActiveRecord::Base
  primary_abstract_class
  def self.only_columns = ["id"]
end`, 1},
		{"missing declaration", "", 1},
		{"abstract parent", `class ApplicationRecord < ActiveRecord::Base
  self.abstract_class = true
end
module Extra
  class ApplicationRecord < AnotherRecord; end
end`, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			modelFile(t, root, "bag.rb", `class Bag < ApplicationRecord
  scope :ready, -> { order(:id) }
end
class Parcel < ActiveRecord::Base
  scope :ready, -> { order(:id) }
end`)
			modelFile(t, root, "parent.rb", tt.base)
			report, err := Rails(root)
			if err != nil || len(report.Issues) != tt.issues {
				t.Fatal(err, report)
			}
			if tt.issues == 0 {
				if len(report.Queries) != 2 || report.Queries[0].Name != "bag_ready" {
					t.Fatal(report)
				}
				return
			}
			if len(report.Queries) != 1 || report.Queries[0].Name != "parcel_ready" ||
				report.Issues[0].File != "app/models/bag.rb" || report.Issues[0].Line != 2 || report.Issues[0].Reason == "" {
				t.Fatal(report)
			}
		})
	}
}

func TestRailsModelSymlink(t *testing.T) {
	root := t.TempDir()
	modelFile(t, root, "plain.rb", "")
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "app/models/external")); err != nil {
		t.Fatal(err)
	}
	if _, err := Rails(root); err == nil {
		t.Fatal("accepted symlink")
	}
}

func TestRailsNestedFields(t *testing.T) {
	root := t.TempDir()
	modelFile(t, root, "shelf.rb", `class ApplicationRecord < ActiveRecord::Base
 primary_abstract_class
 if enabled?
   alias_attribute :public_label, :label
 end
end
class Shelf < ApplicationRecord
 scope :aliased, -> { where(public_label: "ink") }
 scope :custom, -> { order(:score) }
 scope :secondary, -> { where(code: "a") }
 scope :ordinary, -> { order(:id) }
 attribute :score, :integer if enabled?
 with_options(deterministic: true) { encrypts :label, :code }
end
class Item < ActiveRecord::Base
 alias_attribute dynamic_name, :label
 scope :ambiguous, -> { order(:id) }
end`)
	r, err := Rails(root)
	if err != nil || len(r.Issues) != 4 || len(r.Queries) != 1 || r.Queries[0].Name != "shelf_ordinary" {
		t.Fatal(err, r)
	}
}

func TestModelColumnProjection(t *testing.T) {
	root := t.TempDir()
	modelFile(t, root, "shelf.rb", `class Shelf < ActiveRecord::Base
  self.ignored_columns = ["retired"]
  scope :open, -> { order(:id) }
end
class Box < ActiveRecord::Base
  self.only_columns = [:id] if enabled?
  scope :open, -> { order(:id) }
end
class Tray < ActiveRecord::Base
  scope :available, -> { order(:id) }
end`)
	r, err := Rails(root)
	if err != nil || len(r.Queries) != 1 || r.Queries[0].Name != "tray_available" || len(r.Issues) != 2 {
		t.Fatal(err, r)
	}
}

func TestHashLiteralTypes(t *testing.T) {
	root := t.TempDir()
	modelFile(t, root, "shelf.rb", `class Shelf < ActiveRecord::Base
  scope :ambiguous, -> { where(quantity: "12items") }
  scope :inverse, -> { where.not(visible: "false") }
  scope :wrong, -> { where(label: 3) }
  scope :typed, -> { where(quantity: 12, visible: false, label: "x") }
  scope :bound, ->(quantity) { where(quantity:) }
end`)
	for _, present := range []bool{false, true} {
		expected := 1
		if present {
			writeSchema(t, root, `create_table "shelves" do |t|
 t.integer "quantity"
 t.boolean "visible"
 t.string "label"
end`)
			expected++
		}
		r, err := Rails(root)
		if err != nil || len(r.Queries) != expected || len(r.Issues) != 5-expected || r.Queries[expected-1].Name != "shelf_bound" || present && r.Queries[0].Name != "shelf_typed" {
			t.Fatal(err, r)
		}
	}
}

func TestNormalizedFields(t *testing.T) {
	root := t.TempDir()
	writeSchema(t, root, `create_table "trays" do |t|
  t.string "label", "code", "area", "tag"
end`)
	modelFile(t, root, "tray.rb", `class ApplicationRecord < ActiveRecord::Base
  primary_abstract_class
  normalizes :label, :code, with: ->(s) { s.downcase }
end
class Tray < ApplicationRecord
  normalizes :area, with: ->(s) { s.strip }
  scope :labelled, -> { where(label: "INK") }
  scope :coded, ->(key) { where.not(code: key) }
  scope :placed, -> { where(area: " west ") }
  scope :ordinary, -> { where(tag: "untouched") }
  scope :ordered, -> { order(:label) }
end`)
	r, err := Rails(root)
	if err != nil || len(r.Issues) != 3 || len(r.Queries) != 2 || r.Queries[0].Name != "tray_ordinary" || r.Queries[1].Name != "tray_ordered" {
		t.Fatal(err, r)
	}
}
