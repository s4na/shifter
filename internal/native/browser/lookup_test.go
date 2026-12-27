package browser

import (
	"go/token"
	"os"
	"path"
	"strings"
	"testing"
)

func viewFixture(t *testing.T, files map[string]string) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	for file, data := range files {
		if err := root.MkdirAll(path.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := root.WriteFile(file, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestLookupExactAction(t *testing.T) {
	const selected = "gallery/cards#show"
	root := viewFixture(t, map[string]string{
		"app/views/gallery/cards/show.html.erb":   "<p><%= @title %></p>",
		"app/views/gallery/cards/_show.html.erb":  "partial",
		"app/views/gallery/cards/list.html.erb":   "<%= raw @text %>",
		"app/views/gallery/cards/edit.erb":        "no format",
		"app/views/gallery/cards/unused.html.erb": "unregistered",
		"app/views/gallery/cards/_row.html.erb":   "partial",
		"app/views/cards/show.html.erb":           "other namespace",
	})
	views, err := Lookup(root, map[string]string{
		selected: "Gallery::CardsController", "gallery/cards#list": "Gallery::CardsController",
		"gallery/cards#edit": "Gallery::CardsController", "gallery/cards#new": "Gallery::CardsController",
		"gallery/cards#_row": "Gallery::CardsController", "../cards#show": "CardsController",
	})
	if err != nil || len(views) != 1 {
		t.Fatal(views, err)
	}
	id := Identifier(selected)
	if !token.IsIdentifier(id) || id == Identifier("gallery_cards#show") {
		t.Fatal(id)
	}
	view := views[selected]
	if view.Layout || !strings.Contains(view.Code, "func "+id+"(") || !strings.Contains(view.Code, "viewText(") {
		t.Fatal(view)
	}
}

func TestLookupStaticLayout(t *testing.T) {
	root := viewFixture(t, map[string]string{
		"app/views/cards/show.html.erb":          "  <% if @visible %>\n<%= @title %>\n<% end %>\n",
		"app/views/layouts/application.html.erb": "<main><%= yield %></main>\r\n",
	})
	views, err := Lookup(root, map[string]string{"cards#show": "CardsController"})
	view := views["cards#show"]
	if err != nil || !view.Layout || !strings.Contains(view.Code, "func "+Identifier("cards#show")+"(") ||
		!strings.Contains(view.Code, `"<main>" + `) || !strings.Contains(view.Code, ` + "</main>\n"`) ||
		strings.Contains(view.Code, `WriteString("  ")`) {
		t.Fatal(views, err)
	}
}

func TestLookupSkipsAmbiguousViewOrUnsupportedLayout(t *testing.T) {
	for _, other := range []string{"cards/show+compact.erb", "cards/show.html+compact.erb",
		"cards/show.fr.html.erb", "cards/show.json.jbuilder", "cards/show.html", "cards/show",
		"layouts/cards.html.erb", "layouts/application.en.html.erb"} {
		t.Run(other, func(t *testing.T) {
			root := viewFixture(t, map[string]string{
				"app/views/cards/show.html.erb":          "body",
				"app/views/layouts/application.html.erb": "<%= yield %>",
				"app/views/" + other:                     "other",
			})
			views, err := Lookup(root, map[string]string{"cards#show": "CardsController"})
			if err != nil || len(views) != 0 {
				t.Fatal(views, err)
			}
		})
	}
	for _, layout := range []string{"", "<%= yield %><%= yield %>",
		"<% if @x %><%= yield %><% end %>", "<%= @title %><%= yield %>",
		"<%# <%= yield %> %>", "<%= yield %>\xff"} {
		root := viewFixture(t, map[string]string{
			"app/views/cards/show.html.erb":          "body",
			"app/views/layouts/application.html.erb": layout,
		})
		views, err := Lookup(root, map[string]string{"cards#show": "CardsController"})
		if err != nil || len(views) != 0 {
			t.Fatal(layout, views, err)
		}
	}
}

func TestLookupMissingDirectoryAndUnsafeFiles(t *testing.T) {
	actions := map[string]string{"cards#show": "CardsController"}
	if views, err := Lookup(viewFixture(t, nil), actions); err != nil || len(views) != 0 {
		t.Fatal(views, err)
	}
	wrongCase := viewFixture(t, map[string]string{"app/Views/cards/show.html.erb": "wrong directory"})
	if views, err := Lookup(wrongCase, actions); err != nil || len(views) != 0 {
		t.Fatal(views, err)
	}
	for _, link := range []string{"app", "app/views", "app/views/cards", "app/views/cards/show.html.erb", "app/views/layouts"} {
		t.Run(link, func(t *testing.T) {
			root := viewFixture(t, nil)
			if err := root.MkdirAll(path.Dir(link), 0700); err != nil {
				t.Fatal(err)
			}
			if err := root.Symlink("private-target", link); err != nil {
				t.Fatal(err)
			}
			if views, err := Lookup(root, actions); err == nil || views != nil || strings.Contains(err.Error(), "private-target") {
				t.Fatal(views, err)
			}
		})
	}
}

func TestLookupRejectsAmbiguousPartial(t *testing.T) {
	for _, other := range []string{"_label.ja.html.erb", "_label.html+small.erb", "_label.json.jbuilder", "_label.erb", "_label"} {
		root := viewFixture(t, map[string]string{
			"app/views/cards/show.html.erb":   `<%= render "cards/label" %>`,
			"app/views/cards/_label.html.erb": "default",
			"app/views/cards/" + other:        "alternative",
		})
		views, err := Lookup(root, map[string]string{"cards#show": "CardsController"})
		if err != nil {
			t.Fatal(err)
		}
		if len(views) != 0 {
			t.Fatalf("accepted competing partial %s", other)
		}
	}
}

func TestLookupRequiresExactPartial(t *testing.T) {
	for _, other := range []string{"cards/label.html.erb", "cards/_Label.html.erb", "cards/_label.en.html.erb", "other/_label.html.erb"} {
		root := viewFixture(t, map[string]string{
			"app/views/cards/show.html.erb": `<%= render "cards/label" %>`,
			"app/views/cards/edit.html.erb": "edit",
			"app/views/" + other:            "other",
		})
		views, err := Lookup(root, map[string]string{"cards#show": "CardsController", "cards#edit": "CardsController"})
		if err != nil || len(views) != 1 || views["cards#edit"].Code == "" {
			t.Fatal(other, views, err)
		}
	}
}
