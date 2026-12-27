package jbuilder_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/views"
	"github.com/s4na/shifter/internal/views/jbuilder"
)

func inspect(t *testing.T, files map[string]string) views.Report {
	t.Helper()
	dir := t.TempDir()
	for name, src := range files {
		p := filepath.Join(dir, "app", "views", name)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	report, err := jbuilder.Inspect(dir)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func TestUnresolvedPartialBlocksEveryCaller(t *testing.T) {
	report := inspect(t, map[string]string{
		"cards/_ok.json.jbuilder":   `json.extract! card,:label`,
		"cards/show.json.jbuilder":  `json.partial! "cards/ok", card: @current`,
		"cards/loop.json.jbuilder":  `json.partial! "cards/a", card: @current`,
		"cards/_a.json.jbuilder":    `json.partial! "cards/b", card: card`,
		"cards/_b.json.jbuilder":    `json.partial! "cards/a", card: card`,
		"cards/index.json.jbuilder": `json.cards @cards, partial: "cards/missing", as: :card`,
		"cards/empty.json.jbuilder": `json.container do;json.partial! "cards/bad", card: @current;end`,
		"cards/_bad.json.jbuilder": `json.label card.label
   raise "source must not run"`,
	})
	if len(report.Views) != 2 || len(report.Issues) != 6 {
		t.Fatal(report)
	}
	if _, err := report.Generate(false); err == nil {
		t.Fatal("expected partial review")
	}
	out, err := report.Generate(true)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range out {
		if strings.Contains(string(file), "source must not run") {
			t.Fatal("copied rejected input")
		}
	}
	got, err := report.Render("cards/show.json.jbuilder", map[string]any{"@current": map[string]any{"label": "allow", "private": 42}})
	if err != nil || string(got) != `{"label":"allow"}` {
		t.Fatal(string(got), err)
	}
}

func TestUnrecognizedStatementsBlockWholeView(t *testing.T) {
	inputs := []string{
		`json.send(:field, @value)`,
		`json.value tap(@row) { abort }`,
		`json.extract! row, *keys`,
		`json.x @value if preview?(@user)`,
		`json.x 1; json.x 2`,
		`json.key_format! camelize: :lower;json.key_name "one"`,
		`json.partial! "../data/card", entry: row`,
		`json.partial! "data/card", entry: row, layout: "full"`,
		`json.url path_for("dynamic/#{prefix}")`,
		`json.items @records do |x,y| json.key x.key end`,
		`json.array! @records do |json| json.tag 1 end`,
		`json.cache! current_key() do; json.id 1;end`,
		`json.extract! @item, :id; json.id @other`,
		`json.x(`,
		`json.active "unfinished"
__END__
not a builder call`,
	}
	files := map[string]string{}
	for i, src := range inputs {
		files[string(rune('a'+i))+".json.jbuilder"] = src
	}
	report := inspect(t, files)
	if len(report.Views) > 0 || len(report.Issues) != len(inputs) {
		t.Fatal(report)
	}
	if _, err := report.Generate(true); err == nil {
		t.Fatal("generated no templates")
	}
}

func TestMissingIsDifferentFromNull(t *testing.T) {
	const view = "one.json.jbuilder"
	report := inspect(t, map[string]string{view: `json.field @input.child&.name`})
	for _, data := range []map[string]any{nil, {"@input": nil}, {"@input": map[string]any{"child": map[string]any{}}}} {
		if bytes, err := report.Render(view, data); err == nil || bytes != nil {
			t.Fatal(string(bytes), err)
		}
	}
	data := map[string]any{"@input": map[string]any{"child": nil}}
	got, err := report.Render(view, data)
	if err != nil || string(got) != `{"field":null}` {
		t.Fatal(string(got), err)
	}
}
