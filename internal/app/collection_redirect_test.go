package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestCollectionRedirectRoundTrip(t *testing.T) {
	t.Setenv("SHIFTER_ORIGIN", "http://127.0.0.1")
	root := frameworkSource(t, `Rails.application.routes.draw do
  scope path: "festival", constraints: {format: :text}, defaults: {format: "text"} do
    resources :lanterns, path: "lights", only: %i[index show],
        constraints: {id: TicketRules::NUMBER, format: /text|rss/} do
      get :colors, on: :member
      resources :wicks, only: :index
      collection do
        get "glow", to: redirect("/gallery", status: 307)
        delete "glow", to: "lanterns#reset"
      end
    end
  end
  get "festival/lights/glow", to: redirect("/fallback")
end`)
	convert := func(dir, direction string) string {
		t.Helper()
		p, err := Inspect(direction, dir)
		if err != nil || len(p.Endpoints) != 2 || len(p.Routes) != 2 || len(p.Issues) != 4 {
			t.Fatal(err, p)
		}
		r := p.Endpoints[0].Route
		if r.Line != 8 || r.Defaults["format"].Value != "text" || !slices.Equal(r.Extensions, []string{"text", "rss"}) {
			t.Fatal(r)
		}
		if _, err := Generate(direction, p, false); err == nil {
			t.Fatal("lost unsupported parent or sibling")
		}
		files, err := Generate(direction, p, true)
		if err != nil {
			t.Fatal(err)
		}
		return serverFixture(t, files)
	}
	// The reader cannot look up the ID constant. Install two different
	// definitions only in the trusted fixture that runs the original Rails.
	middle := convert(root, "to-go")
	restored := convert(middle, "to-rails")
	var requests [][3]string
	for _, method := range []string{"GET", "HEAD"} {
		for _, suffix := range []string{"", ".text", ".rss", ".RSS", ".js", ".rs", ".rssx", ".r%73s"} {
			requests = append(requests, [3]string{method, "/festival/lights/glow" + suffix + "?format=csv", ""})
		}
	}
	generated := frameworkResponses(t, middle, requests, true)
	after := frameworkResponses(t, restored, requests, false)
	file := filepath.Join(root, "config/environment.rb")
	boot, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{`/\d+/`, `/[a-z]+/`} {
		prelude := "module TicketRules; NUMBER = " + pattern + "; end\n"
		if err := os.WriteFile(file, append([]byte(prelude), boot...), 0600); err != nil {
			t.Fatal(err)
		}
		before := frameworkResponses(t, root, requests, false)
		for i, input := range requests {
			status, path := 301, "/fallback"
			if i%8 < 3 {
				status, path = 307, "/gallery"
			}
			if before[i].Status != status || before[i].Location != "http://127.0.0.1"+path ||
				generated[i] != before[i] || after[i] != before[i] {
				t.Errorf("%s %v: Rails %+v, Go %+v, restored %+v", pattern, input, before[i], generated[i], after[i])
			}
		}
	}
}
