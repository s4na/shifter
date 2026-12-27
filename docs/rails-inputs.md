# Use a Rails filter at the original call site

**English** · [日本語](rails-inputs.ja.md) · [Guides](README.md)

A [Rails action plan](rails-flows.md) can give a Go hook the exact
[Strong Parameters filter](parameters.md) used at that point. You decide
when to call it and how to handle errors. Binding a hook never reads the
request body or grants permission.

## Keep just the title

Follow the [development setup](development.md) and run from the repository
root. This test passes a small JSON object to the filter and inspects
the result without writing a record.

```sh
out=$(mktemp -d)
mkdir -p "$out/src/config"
cat > "$out/src/config/routes.rb" <<'RUBY'
Rails.application.routes.draw do
  post "/notes", to: "notes#create"
end
RUBY
cat > "$out/src/controller.rb" <<'RUBY'
class NotesController < ActionController::API
  def create
    accept(params.expect(note: [:title]))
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
    key := flows.Binding{"POST", "/notes", "notes#create"}
    h := flows.Bind(key, flows.Hooks{
        Around: func(_ *http.Request, _ flows.State, next func() http.HandlerFunc) http.HandlerFunc {
            // Trusted test data only. Check permissions here in the app.
            return next()
        },
        WithInputs: map[string]flows.InputHook{
            "controller.rb:3:5": func(_ *http.Request, _ flows.State, in flows.Inputs) flows.Outcome {
                value, err := in.Filter("controller.rb:3:12", body)
                if err != nil || !reflect.DeepEqual(value, map[string]any{"title": "Day"}) {
                    t.Fatal(value, err)
                }
                return flows.Outcome{Choice: "continue"}
            },
        },
    })
    w := httptest.NewRecorder()
    h.ServeHTTP(w, httptest.NewRequest("POST", "/notes", nil))
    if w.Code != 204 { t.Fatal(w.Code) }
}
GO
(cd "$out/app" && go test -run '^TestTitle$' -v .)
```

Expect `TestTitle` to pass. The filter returns the title without
`hidden`. The hook continues to the generated **204** response.

## Connect your action

1. Check `parts.flows.report.flows` in `shifter-project.json`. The hook
   `key` locates the whole statement or condition. In its `inputs`, each
   `filter` entry has a `source` for one call. File, line and byte column
   distinguish calls even on the same line. Keep both keys in trusted code.
2. Use `WithInputs` in place of `Steps` for that hook. An `InputHook` can
   call `Inputs.Filter` only for its own sites. Another location returns
   `params.ErrUnknown`. An unknown key in `WithInputs`, a duplicate
   binding or a missing hook causes **501** before any hook runs.
3. Preserve authorization and execution order. Pass a size-limited JSON
   object and handle [filter errors](parameters.md#use-the-generated-code)
   before any dependent writes. Return `Stop` to send an error response.
   A hook can use multiple sites. The caller must apply the right ones
   in the original order and supply the original input each time.

The typed API is generated only if an action includes a linked filter.
Shifter matches inline declarations and simple local helpers without
arguments. It skips known overrides of `params`, ambiguous helpers and
further processing of a filter result. Review custom methods, automatic
parameter wrapping, route values, query strings and forms yourself.
