# Read Rails path values and filter JSON in a Go hook

**English** · [日本語](rails-inputs.ja.md) · [Guides](README.md)

A [Rails action plan](rails-flows.md) can give a Go hook a path value
or the [Strong Parameters filter](parameters.md) used at that point. You decide
when to call it and how to handle errors. Binding a hook never reads the
request body or grants permission.

## Read a slug and keep just the title

Follow the [development setup](development.md) and run from the repository
root. This test passes a small JSON object to the filter and inspects
the result without writing a record.

```sh
out=$(mktemp -d)
mkdir -p "$out/src/config"
cat > "$out/src/config/routes.rb" <<'RUBY'
Rails.application.routes.draw do
  post "/notes/:slug", to: "notes#create"
end
RUBY
cat > "$out/src/controller.rb" <<'RUBY'
class NotesController < ActionController::API
  def create
    accept(params[:slug], params.expect(note: [:title]))
    head :no_content
  end
end
RUBY
go run ./cmd/shifter project --partial to-go "$out/src" "$out/app"
cat > "$out/app/filter_test.go" <<'GO'
package main

import (
    "net/http"
    "net/http/httptest"
    "reflect"
    "testing"
    "example.invalid/translated/parts/flows"
)

func TestTitle(t *testing.T) {
    body := []byte(`{"note":{"title":"Day","hidden":true}}`)
    key := flows.Binding{"POST", "/notes/:slug", "notes#create"}
    h := flows.Bind(key, flows.Hooks{
        Around: func(_ *http.Request, _ flows.State, next func() http.HandlerFunc) http.HandlerFunc {
            // Trusted test data only. Check permissions here in the app.
            return next()
        },
        WithInputs: map[string]flows.InputHook{
            "controller.rb:3:5": func(_ *http.Request, _ flows.State, in flows.Inputs) flows.Outcome {
                slug, ok := in.PathValue("controller.rb:3:12")
                if !ok || slug != "day" { t.Fatal(slug, ok) }
                value, err := in.Filter("controller.rb:3:27", body)
                if err != nil || !reflect.DeepEqual(value, map[string]any{"title": "Day"}) {
                    t.Fatal(value, err)
                }
                return flows.Outcome{Choice: "continue"}
            },
        },
    })
    w := httptest.NewRecorder()
    mux := http.NewServeMux()
    mux.Handle("POST /notes/{slug}", h)
    mux.ServeHTTP(w, httptest.NewRequest("POST", "/notes/day?slug=other", nil))
    if w.Code != 204 { t.Fatal(w.Code) }
}
GO
(cd "$out/app" && go test -run '^TestTitle$' -v .)
```

Expect `TestTitle` to pass. The hook gets `day` from the path even with
`slug=other` in the query. The filter returns the title without
`hidden`. The hook continues to the generated **204** response.

## Connect your action

1. Check `parts.flows.report.flows` in `shifter-project.json`. The hook
   `key` locates the whole statement or condition. In its `inputs`, each
   `filter` or `path` entry has a `source` for one call. File, line and byte column
   distinguish calls even on the same line. Keep both keys in trusted code.
2. Use `WithInputs` in place of `Steps` for that hook. An `InputHook` can
   use only its own sites. A wrong location returns `params.ErrUnknown`
   from `Inputs.Filter` and an empty string with `false` from
   `Inputs.PathValue`. An unknown key in `WithInputs`, a duplicate
   binding or a missing hook causes **501** before any hook runs.
3. Preserve authorization and execution order. Pass a size-limited JSON
   object and handle [filter errors](parameters.md#use-the-generated-code)
   before any dependent writes. Return `Stop` to send an error response.
   A hook can use multiple sites. The caller must apply the right ones
   in the original order and supply the original input each time.

## Check which values are available

Shifter generates each method only when at least one hook can use it.

`Inputs.PathValue` reads one segment from the router. An empty or absent
value returns an empty string and `false`. The generated router fills in
the segment just like `ServeMux` in the example. Query and JSON fields
never supply a missing path value. Keep any conversion or validation
in your hook.

All bindings of the action must have the same named segment, such as
`:id`. Use `params[:id]`, `params.fetch("id")` or `params.dig(:id)` with
one literal key. Wildcards, defaults for that key, known changes to
`params` and chained operations on the value are out of scope. A call on
the same value through a local or instance variable can also prevent a
match. Check whether other code changes the segment before you read it.

`Inputs.Filter` matches inline declarations and simple local helpers without
arguments. It skips known overrides of `params`, ambiguous helpers and
further processing of a filter result. Review custom methods, automatic
parameter wrapping, route values, query strings and forms yourself.
