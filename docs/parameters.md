# Filter JSON requests with Rails parameter rules

**English** · [日本語](parameters.ja.md) · [Guides](README.md)

A request can include fields a controller never asked for. Translate a Strong
Parameters expression to Go to keep the same fields before validating a change.
Shifter reads the Ruby source locally without starting the app.

## Inspect the filters

Follow the [setup guide](development.md). Supply a Rails root containing
`app/controllers` or a single `controller.rb`.

```sh
out=$(mktemp -d)
mkdir -p "$out/shop/app/controllers"
cat > "$out/shop/app/controllers/labels_controller.rb" <<'RUBY'
class LabelsController < ActionController::API
  def label_params
    params.expect(label: [:name, :shown, tags: [], box: [:code]])
  end
end
RUBY
go run ./cmd/shifter params to-go "$out/shop"
go run ./cmd/shifter params to-go "$out/shop" "$out/params"
```

The first command reports one entry in `filters` and no `issues`. The second
writes `params.go` and `params.json` to a new directory. Filter names come from
the enclosing methods. Repeated names get suffixes like `_2`. Check the
file, line, one-based byte column and fields after each conversion.
A project can [connect filters to their call sites](rails-inputs.md).

Keep the report and generated code private. Check each issue before using
`params --partial to-go` to generate the supported subset. By default any issue
stops generation.

## Use the generated code

Use the same shell and run this example. The Go package uses the standard
library and needs no JSON configuration file.

```sh
cat > "$out/go.mod" <<'MOD'
module example.invalid/shop

go 1.26
MOD
cat > "$out/main.go" <<'GO'
package main

import (
    "encoding/json"
    "log"
    "os"

    "example.invalid/shop/params"
)

func main() {
    body := []byte(`{"label":{"name":"sky","shown":false,"tags":["blue"],"level":9}}`)
    fields, err := params.Object("label_params", body)
    if err != nil {
        log.Fatal(err)
    }
    if err := json.NewEncoder(os.Stdout).Encode(fields); err != nil {
        log.Fatal(err)
    }
}
GO
(cd "$out" && GOWORK=off go run .)
```

The output is `{"name":"sky","shown":false,"tags":["blue"]}`. The extra
`level` field was removed. Choose a fixed filter in the handler and limit
request size before reading the body. Reject errors before saving anything.

- `Filter(name, body)` returns the filtered value. A single `expect` argument
  yields its value, multiple arguments yield a list in declaration order.
  Numbers use `json.Number`. `Object(name, body)` requires an object result.
- `params.require(:label).permit(:name)` checks the root before filtering.
  A nonempty object with only extra fields yields an empty object.
  `params.expect(label: [:name])` filters first, so that input yields
  `ErrMissing`. A required scalar may be `false` or zero. Bare
  `params.permit(:name)` filters top-level fields.
- `ErrShape` means an object was required. `ErrUnknown` means the selected filter
  was not generated. `ErrInvalidJSON` rejects invalid input, duplicate keys,
  non-object request bodies and nesting beyond 100 levels.
- `tags: []` allows scalar arrays. With `expect`, use `box: [:code]` for an
  object and `boxes: [[:code]]` for an array of objects. With `permit`, the
  first form can also accept an array. Indexed nested attributes and scalar
  keys like `at(1i)` follow Rails conventions. Null array entries are removed
  by default. Null object members can pass scalar filters.

## Limits

The comparison covers JSON object bodies and Rails 8.1 defaults. It excludes
query strings, route values, automatic parameter wrapping, custom handling of
unpermitted fields, files and form data. Keys in declarations must start with
an ASCII letter or underscore and use letters, digits, underscores or hyphens.
Unrestricted hashes, `permit!`, dynamic field lists, a standalone `require` and
chained processing are unsupported. Indirect calls can escape detection.

This command moves individual filters. It assumes the standard `params`
method. Review surrounding conditions, authentication, authorization,
validation and database writes separately.
