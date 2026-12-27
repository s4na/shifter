package compiler

import (
	"strings"
	"testing"
)

func TestCompileRoutesWithExplicitAbstractBase(t *testing.T) {
	for _, marker := range []string{"primary_abstract_class", "self.abstract_class = true"} {
		t.Run(marker, func(t *testing.T) {
			files := map[string]string{
				"models.rb": `class Puzzle < ApplicationRecord
  has_many :tiles
end
class Tile < ApplicationRecord
  belongs_to :puzzle
end`,
				"parent.rb": "class ApplicationRecord < ActiveRecord::Base\n  " + marker + "\nend",
				"controller.rb": `class PuzzlesController < ActionController::API
  before_action :guard, only: :show
  def show
    render json: Puzzle.find(1).tiles.map(&:id)
  end
  private
  def guard
    head :forbidden unless request.has_header?("HTTP_X_PASS")
  end
end`,
			}
			got, err := CompileRoutes(files, map[string]string{"puzzles#show": "PuzzlesController"})
			if err != nil {
				t.Fatal(err)
			}
			ordered(t, got,
				`v.define("ApplicationRecord", "ActiveRecord::Base")`,
				`v.define("Puzzle", "ApplicationRecord")`,
				`v.define("Tile", "ApplicationRecord")`,
				`v.before("PuzzlesController", "guard", []string{"show"}`,
				`v.model("Puzzle", "puzzles", "id")`,
				`v.association("Puzzle", "tiles", "has_many", "Tile", "puzzle_id", "")`,
				`v.model("Tile", "tiles", "id")`,
				`v.association("Tile", "puzzle", "belongs_to", "Puzzle", "puzzle_id", "")`)
			if strings.Count(got, "v.model(") != 2 {
				t.Fatal("only concrete descendants should have tables")
			}
		})
	}
}

func TestCompileRoutesRejectsUnsafeRecordBases(t *testing.T) {
	const marker = "primary_abstract_class"
	for _, tc := range []struct{ name, body, extra, action string }{
		{"implicit", "", "", ""},
		{"false", "self.abstract_class = false", "", ""},
		{"expression", "self.abstract_class = compute", "", ""},
		{"argument", "primary_abstract_class(true)", "", ""},
		{"block", "primary_abstract_class { configure }", "", ""},
		{"mixed", marker + "; before_save :notify", "", ""},
		{"concrete child", marker, "class Chip < Tile; end", ""},
		{"second primary", marker, "class Shard < ActiveRecord::Base; primary_abstract_class; end", ""},
		{"association", marker, "class Note < ActiveRecord::Base; belongs_to :slate; end", ""},
		{"direct read", marker, "", "Slate.find(1)"},
		{"direct creation", marker, "", "Slate.new"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{
				"models.rb":     "class Slate < ActiveRecord::Base\n" + tc.body + "\nend\nclass Tile < Slate; end\n" + tc.extra,
				"controller.rb": "class TilesController < ActionController::API\n def show\n" + tc.action + "\nhead :ok\nend\nend",
			}
			code, err := CompileRoutes(files, map[string]string{"tiles#show": "TilesController"})
			if err == nil || code != "" || !strings.Contains(err.Error(), "line ") {
				t.Fatalf("want a compiler rejection, got %q, %v", code, err)
			}
		})
	}
}

func TestRejectRecordWritersBeforeEmission(t *testing.T) {
	for _, setter := range []string{"tone=(value)", "[]=(key, value)", "write_attribute(key, value)", "assign_attributes(values)"} {
		src := "class Dye < ActiveRecord::Base\n def " + setter + "\n  raise ArgumentError\n end\nend"
		files := map[string]string{
			"model.rb": src,
			"api.rb": `class DyesController < ActionController::API
  def update
    Dye.find(1).update!(tone: "sky")
    head :ok
  end
end`,
		}
		code, err := CompileRoutes(files, map[string]string{"dyes#update": "DyesController"})
		if code != "" || err == nil || !strings.Contains(err.Error(), "record writer") {
			t.Errorf("writer %s was not rejected before generating an update: %v", setter, err)
		}
	}
}

func TestRecordStorageMetadata(t *testing.T) {
	compile := func(body string) (string, error) {
		return CompileRoutes(map[string]string{
			"model.rb": "class Dye < ActiveRecord::Base\n" + body + "\nend",
			"api.rb": `class DyesController < ActionController::API
  def update
    Dye.find(1).update!(tone: "sky")
    head :ok
  end
end`,
		}, map[string]string{"dyes#update": "DyesController"})
	}
	for _, body := range []string{
		`def self.table_name; "stored_dyes"; end`,
		`def self.primary_key; "code"; end`,
		`def self.table_name=(value); end`,
		`def self.table_name_prefix; "stored_"; end`,
		`self.primary_key = "code"; def self.primary_key; "id"; end`,
		`thread_mattr_accessor :table_name`,
	} {
		if code, err := compile(body); code != "" || err == nil || !strings.Contains(err.Error(), "metadata override") {
			t.Errorf("expected rejection for %s, got %v", body, err)
		}
	}
	code, err := compile(`self.table_name = "stored_dyes"; self.primary_key = "code"`)
	if err != nil || !strings.Contains(code, `v.model("Dye", "stored_dyes", "code")`) {
		t.Fatalf("literal metadata should be registered: %v", err)
	}
}
