# Read a Go path value in Rails

**English** · [日本語](path-inputs.ja.md) · [Guides](README.md)

A [project](projects.md) can turn `r.PathValue("slot")` and some integer
conversions into Ruby functions. Call them inside a reviewed
[Go handler flow](flows.md) after the original access checks. A read
saves its value and error for other hooks in the same request.

## Try a number and two errors

Use the [development tools](development.md) at the repository root.
This example supplies the path parameters that Rails would pass to Rack.

```sh
out=$(mktemp -d)
mkdir "$out/src"
cat > "$out/src/web.go" <<'GO'
package web
import (
    "fmt"
    "net/http"
    "strconv"
)
func show(w http.ResponseWriter, r *http.Request) {
    id, err := strconv.ParseInt(r.PathValue("slot"), 10, 64)
    if err != nil { http.Error(w, "Invalid", 400); return }
    fmt.Fprint(w, id)
}
func register(m *http.ServeMux) {
    m.HandleFunc("GET /goods/{slot}", show)
}
GO
go run ./cmd/shifter project --partial to-rails "$out/src" "$out/api"
ruby - "$out/api" <<'RUBY'
require File.expand_path("parts.rb", ARGV.fetch(0))
binding = ["GET", "/goods/:slot", "show"]
key = "web.go:8:16"
hooks = {
  "web.go:8:5" => ShiftedPaths.hook(binding, key),
  "web.go:10:5" => lambda do |env, state|
    id = state.fetch(key).fetch("value")
    [200, {"content-type" => "text/plain; charset=utf-8"}, [id.to_s]]
  end
}
app = ShiftedFlows.bind(binding, hooks)
["007", "7x", "9223372036854775808"].each do |text|
  env = {"REQUEST_METHOD" => "GET", "action_dispatch.request.path_parameters" => {slot: text}}
  status, headers, body = app.call(env)
  p [status, body.join]
end
RUBY
```

Expect zero complete endpoints. The example binds the hooks just for
the test. Ruby prints `[200, "7"]`, then `[400, "Invalid\n"]` twice.
One input has a trailing letter and the other exceeds the signed limit.

## Find and call a reader

Keep `shifter-project.json` private. Look under `parts.path_inputs.report`
for `inputs` and `issues`. Each input matches one route `binding`. The
`hook` identifies the surrounding work. The expression spans `key` to
`end` (exclusive). Review its original source and any `helper` declaration.
Never take a binding or key from the request.

- When `ready` is true, `ShiftedPaths.hook(binding, key)` can fill that
  one assignment hook. It returns the named values for a comparison
  or an `input` step. An unknown binding or key, extra work in the hook
  or a missing required block gives no hook. A missing capture leaves
  the request at 501.
- For other expressions, port the entire surrounding hook. Prepare
  `read = ShiftedPaths.reader(binding, key)` and check that it exists
  before binding. Call `read.call(env, state)` where the Go expression
  ran, preserving earlier operations and any short-circuit checks.
  The reader raises `ShiftedPaths::MissingInput` for a missing or invalid
  source. Stop the request before any dependent call.
- Both forms store a hash at `state[key]`. Check `"error"` as in the
  source. After validation, a later hook can use `state.fetch(key).fetch("value")`
  as a SQL argument. For a direct call, Shifter can also
  [build the argument list](sql-links.md#build-sql-arguments-from-the-path).
  Verify the operation and bind order.
  Input readers never execute SQL.

## Keep the input before a call

When a new local is a direct argument of the very next assignment,
Shifter can separate the path read from a call followed by a nil check.
Look for consecutive `input` and `nil` hooks. Bind both under their own
keys, even if the second assignment starts an `if`. When regenerating
an older project, check the new spans before reusing a hook that used to
cover both operations.

A missing hook blocks the flow before it starts. At the `input` step,
the generated hook stops with 501 if the original code discarded a
conversion error and the current conversion fails. This keeps zero or a
clamped value out of a following query. To reproduce a different policy,
use the reader directly in your own hook and review the error handling.
A separate Go check on the parse error still takes its original branch.

## Match the original input

The `sources` list follows Go's lookup order. A `capture` uses only Rails
path parameters with symbol keys. A `form` reads the first value that
`r.Form.Get` would see at that point. A `path` is an extra Go path value
outside the registered pattern. For either of the latter two, pass a
block to `reader` or `hook` taking `|kind, name, env, state|`. Reproduce
the original lookup and return a string, including an empty string for
an absent Go value. Do not use Rails' merged parameters. Lookup stops
at the first nonempty string, including `"0"` or invalid digits.

The supported integer operation is `strconv.ParseInt(text, 10, 64)`.
An optional sign and ASCII digits are accepted. A syntax error gives
zero and `ShiftedPaths::InvalidInteger`. Overflow gives the closest
signed bound and `ShiftedPaths::IntegerOverflow`. A helper may discard
the Go error. The reader still reports it so you can review that choice.

Only named path segments in ordinary registrations are considered.
Shifter can follow a local helper that parses one named path value or
tries empty-string fallbacks before parsing. It cannot establish every
change to the request through middleware or aliases. Verify decoding,
routing and form parsing with isolated examples. Keep any other work,
including authorization and database access, in explicit hooks.
