package discovery

import (
	"slices"
	"strings"
	"testing"
)

func TestCollectionRedirectPreservesOrderAndOmissions(t *testing.T) {
	report, err := Rails(railsFixture(t, `Rails.application.routes.draw do
  get "ahead", to: "staff#index"
  resources :tickets, only: :show, constraints: {id: Numbers, format: /raw|rss|TXT/} do
    get :print, on: :member
    resources :stubs, only: :show, param: :label do
      get "lookup", on: :collection, to: "stubs#lookup", as: :lookup
    end
    collection do
      get "window", to: redirect("/entrance")
      namespace :checks do
        post "scan", to: "checks#scan"
      end
    end
  end
  get "behind", to: "staff#show"
end`))
	if err != nil || len(report.Routes) != 3 || len(report.Issues) != 4 {
		t.Fatal(err, report)
	}
	got := report.Routes[1]
	if got.Path != "/tickets/window" || got.Method != "GET" || got.Line != 9 || got.Target != "redirect:301:/entrance" ||
		got.Extension != "" || !slices.Equal(got.Extensions, []string{"raw", "rss", "TXT"}) {
		t.Fatal(got)
	}
	for i, line := range []int{3, 4, 5, 10} {
		if report.Issues[i].Line != line {
			t.Fatal(report.Issues)
		}
	}
}

func TestCollectionRedirectNeedsAnIndependentRoute(t *testing.T) {
	const sample = `  resources :lanterns, only: :show, constraints: {id: Tickets::KEY, format: /text|rss/} do
    collection do
      get "lights", to: redirect("/new")
    end
  end
`
	var variants []string
	for _, tc := range [][2]string{
		{"Tickets::KEY", "read_rule"},
		{"Tickets::KEY", "tap { raise }::KEY"},
		{"Tickets::KEY", "Tickets::KEY, host: :local"},
		{"only: :show", "only: :ghost"},
		{"only: :show", `path: ":id"`},
		{"only: :show", "param: :code"},
		{"/text|rss/", "/text|rss/i"},
		{"/text|rss/", "/rss|rss/"},
		{"/text|rss/", "/text|rss|/"},
		{"/text|rss/", "/text|#{raise}/"},
		{"/text|rss/", "/.*|rss/"},
		{"/text|rss/", "/a|b/, format: /c|d/"},
		{"collection do", "member do"},
		{"collection do", "collection do |x|"},
		{"collection do", "get :lights, on: :collection\n    collection do"},
		{"collection do", "resources :stubs, shallow: true\n    collection do"},
		{"collection do", "collection do\n      get :lights"},
		{`"lights"`, `":id"`},
		{`"/new"`, `"//example.invalid"`},
		{`"/new"`, `"/new/%{id}"`},
		{`redirect("/new")`, `redirect("/new"), on: :member`},
		{`redirect("/new")`, "redirect(\"/new\")\n      match \"lights\", via: :head, to: \"other#show\""},
	} {
		variants = append(variants, strings.Replace(sample, tc[0], tc[1], 1))
	}
	variants = append(variants, "scope path: \"account/:id\" do\n"+sample+"end\n",
		"scope format: false do\n"+sample+"end\n")
	src := "Rails.application.routes.draw do\n" + strings.Join(variants, "") + "end"
	report, err := Rails(railsFixture(t, src))
	if err != nil || len(report.Routes) != 0 || len(report.Issues) < len(variants) {
		t.Fatal(err, report)
	}
}

func TestCollectionInvalidBytesDoNotHideOtherRoutes(t *testing.T) {
	const group = `resources :lanterns, path: "row", constraints: {id: RULE, format: /rss|xml/} do
  resources :colors, only: :index do
    get "palette", on: :collection
  end
  collection do
    get "showcase", to: redirect("/places")
  end
end`
	for name, declaration := range map[string]string{
		"resource":             strings.Replace(group, "row", `bad\xFF`, 1),
		"nested":               strings.Replace(group, "palette", `bad\xFF`, 1),
		"collection":           strings.Replace(group, "showcase", `bad\xFF`, 1),
		"destination":          strings.Replace(group, "places", `bad\xFF`, 1),
		"ordinary resource":    `resources :halls, path: "bad\xFF"`,
		"ordinary destination": `get "old", to: redirect("/bad\xFF")`,
		"block destination":    `get "old/:id", to: redirect { |p, r| "#{r.script_name}/bad\xFF/#{p[:id]}" }`,
	} {
		t.Run(name, func(t *testing.T) {
			report, err := Rails(railsFixture(t, `Rails.application.routes.draw do
  get "first", to: "notes#first"
  `+declaration+`
  get "last", to: "notes#last"
end`))
			if err != nil || len(report.Routes) != 2 || report.Routes[0].Path != "/first" ||
				report.Routes[1].Path != "/last" || len(report.Issues) != 1 || report.Issues[0].Line != 3 {
				t.Fatal(err, report)
			}
		})
	}
}

func TestCollectionRedirectRejectsOverlappingMemberPaths(t *testing.T) {
	var source strings.Builder
	source.WriteString("Rails.application.routes.draw do\n")
	group := func(scope, member string) {
		if scope != "" {
			source.WriteString(scope + " do\n")
		}
		source.WriteString(`resources :tickets, constraints: {id: KEY, format: /text|xml/} do
  ` + member + `
  collection do
    get "window", to: redirect("/places")
  end
end
`)
		if scope != "" {
			source.WriteString("end\n")
		}
	}
	for _, action := range []string{"index", "create", "new", "show", "update", "destroy"} {
		group("", "get :"+action+", on: :member")
		group("", "get \""+action+"\", on: :member")
	}
	for _, path := range []string{"", "/"} {
		group("scope path_names: {print: \""+path+"\"}", "get :print, on: :member")
	}
	for _, scope := range []string{"shallow", "scope shallow: true", "scope shallow_path: \"public\""} {
		group(scope, "resources :tickets, only: :show")
	}
	source.WriteString("get 'independent', to: 'notes#start'\nend")
	report, err := Rails(railsFixture(t, source.String()))
	if err != nil || len(report.Routes) != 1 || report.Routes[0].Path != "/independent" || len(report.Issues) != 17 {
		t.Fatal(err, len(report.Routes), len(report.Issues))
	}
}
