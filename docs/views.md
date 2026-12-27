# Render Jbuilder JSON in Go

**English** · [日本語](views.ja.md) · [Guides](README.md)

Use `views to-go` to move the shape of a JSON document. Shifter reads
`app/views/**/*.json.jbuilder` without loading the app. You supply the data
that the current user is allowed to see. The generated library has no HTTP
route or database connection.

For a GET that reads records and renders selected columns, see the
[server example](applications.md#read-records-through-a-jbuilder-template).

## Compare both renderers

Follow [setup](development.md) and run these commands from the repository root.

```sh
go run ./cmd/shifter views to-go demo/views
out=$(mktemp -d)
go run ./cmd/shifter views to-go demo/views "$out/views"
ruby demo/views.rb
```

Expect ten views and zero issues. The demo runs only the trusted
[example templates](../demo/views/app/views/tiles/board.json.jbuilder) in Action View with
caching disabled. It passes the same data to generated Go, compares parsed
JSON, then prints `42 Jbuilder documents matched Go`. It checks nested
partials, empty arrays, missing badges, large IDs and two visibility settings.
It does not compare whitespace or object key order.

## Read the report

- `views` maps filenames relative to `app/views` to their output structure.
  `needs` lists helper names and uncached blocks, including those in partials.
  Check the inputs even for a template with no warnings.
- `issues` lists unsupported files. A missing, unsupported or recursive
  partial also blocks its callers. Inspection alone exits 0 when it can
  read the inputs. Generation exits 1 for issues unless you review the
  report and add `--partial` before `to-go`. At least one usable view
  and a new destination are required.
- A [project](projects.md) places this package in `parts/views`. Keep the
  report and generated code private. They can contain source keys and
  constants.

## Supply inputs

Use `views.Render(name, inputs)` to get JSON bytes and an error. Use
`map[string]any` for objects and `[]any` for lists. Keep the `@` prefix
on instance variables. For `json.label @item.label` pass a map with
`"@item"` pointing to another map containing `"label"`. Supply computed
values such as a parameterless predicate under the exact name, including
the question mark. Use already formatted dates and URLs. An absent key
is an error. An explicit `nil` is a value.

For calls with arguments, use `views.RenderWith(name, inputs, resolve)`.
The [demo resolver](../demo/views/check.go.txt) handles seven reviewed calls.
Check the call name, receiver and arguments in your code. Allow only
expected operations. Never dispatch to a function by untrusted name.
A missing resolver or a returned error stops the render without returning
a partial document. Use pure helpers because object fields can be visited
in a different order.

A helper argument can be a lookup, a literal, a symbol, a nested call or
a list such as `[row.id, *tags]`. Expand only `[]any` lists. Integer literals
arrive as `json.Number` and symbols as `views.Symbol`. Pass a constant
like `Current` as input data. Shifter never loads the constant. General indexing
with `[]` and comparisons such as `>` also require a resolver. It can return
a map for a field read or a list for a partial, as in the
[detail template](../demo/views/app/views/tiles/detail.json.jbuilder).

## Limits

Supported forms include simple field reads, literals, `json.extract!`,
`json.(record, :field)`, nested objects, array blocks and view-root partials
with one local. Inline partials take a model (represented by a map), a
list of models or nil. A raw Ruby Hash is outside this contract. For
example, Jbuilder can treat an empty Hash as an empty collection.

A view can begin with a single local assignment from a data path. It
does not change the caller's inputs. A field such as `"#{label} in daylight"`
needs a string followed by fixed text. Format other types before rendering.

For `json.partial! "tiles/#{tile.style}/tag", tile: tile`, only one whole
directory name can vary. The reader collects matching files from the input
snapshot and checks every candidate, including unselected branches. The
renderer requires a known string and calls the resolver with name `partial!`,
the segment in `Arguments[0]` and the exact filename in `Keywords["view"]`.
Return the boolean `true` only for an approved pair. No file is opened
during rendering. An unknown key or a rejected choice stops the render.

You can mix fields and partials in an object. Shifter rejects potentially
overlapping keys and attempts to mix array and object roots. It supports
`if`, `unless`, `else` and trailing conditions. In conditions, combine data
reads using parentheses, `!`, `&&` and `||`. Only nil and false count as
false. The right side is read only when needed. You can also write a
boolean field with `!!@tile.badge`. Check custom operator methods separately.

A `case` can choose a field value or a group of builder calls. Use one
simple input path and one unqualified constant per `when`. The resolver
gets `===` with the constant name as a string and the input as the second
argument. Return a boolean for each reviewed test or an error for any
unknown type. Shifter never loads the constant. The first match wins.
Without a match or an `else`, a field gets null and a statement adds no keys.
Very long chains can exceed the JSON nesting limit for the generated plan.
The report lists those views as issues and keeps independent views available.

For a [condition on a local](../demo/views/app/views/tiles/visibility.json.jbuilder)
such as `local_assigns[:full]`, pass a `map[string]any` under
`"local_assigns"` at the top level. Use an empty map for no locals. A
missing entry in that map means nil. A nested partial sees only the local
given to that partial. Framework options and collection counters are outside
this contract.

A block that emits no fields omits
its nested object or array item. A partial collection keeps empty items
as `{}`.

For a partial collection, `json.array!` can join lists in order, as in
`(@extra || []) + @tiles`. Supply both inputs. Only nil or false uses
the empty fallback. Each side of `+` must be a list. The `cached:` option
can be a boolean or a one-argument lambda that reads only the current
record or its fields. Shifter skips the key computation and marks the
view as uncached when caching was requested.

A cache block with a simple key renders the uncached
body. Shifter does not read or update cached values. Some field expressions
can use `&&`, `||`, a ternary or a final safe navigation step.

Use the default Jbuilder key and null settings. Check custom formats,
layouts, variants, dynamic keys, ignored nulls and calls with side
effects separately. This conversion is one way. It does not prove that
the source model, controller or access checks were translated.
