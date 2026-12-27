# Port a Go handler one branch at a time

**English** · [日本語](flows.ja.md) · [Guides](README.md)

A [Rails project](projects.md) can keep the order of Go conditions,
early returns and [fixed replies](responses.md). You supply the missing
operations as Ruby functions called hooks. Routes stay at **501** until
you bind a handler. These partial handlers never count as complete endpoints.

## Try a guarded request

Use the [development tools](development.md) from the repository root.
The example uses a test header to select a preview. Use the original
application’s authentication and authorization when porting a real route.

```sh
out=$(mktemp -d)
mkdir "$out/src"
cat > "$out/src/web.go" <<'GO'
package web
import "net/http"
func preview(next http.HandlerFunc) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        if r.Header.Get("X-Preview") != "yes" { w.WriteHeader(403); return }
        next(w, r)
    }
}
func show(w http.ResponseWriter, r *http.Request) {
    ok := r.Header.Get("Accept") == "text/plain"
    if !ok { http.Error(w, "Need plain text", 406); return }
    w.Write([]byte("Sample"))
}
func install(m *http.ServeMux) {
    m.HandleFunc("GET /sample", preview(show))
}
GO
go run ./cmd/shifter project --partial to-rails "$out/src" "$out/api"
ruby - "$out/api" <<'RUBY'
require File.expand_path("parts.rb", ARGV.fetch(0))
binding = ["GET", "/sample", "preview(show)"]
hooks = {
  "web.go:15:33" => lambda do |env, state, inner|
    next [403, {}, []] unless env["HTTP_X_PREVIEW"] == "yes"
    inner.call
  end,
  "web.go:10:5" => ->(env, state) { {"ok" => env["HTTP_ACCEPT"] == "text/plain"} }
}
env = {"REQUEST_METHOD" => "GET"}
app = ShiftedFlows.bind(binding, hooks)
p [ShiftedFlows.bind(binding).call(env).first, app.call(env).first,
   app.call(env.merge("HTTP_X_PREVIEW" => "yes")).first,
   app.call(env.merge("HTTP_X_PREVIEW" => "yes", "HTTP_ACCEPT" => "text/plain")).first]
RUBY
```

One route has zero complete endpoints. Expect `[501, 403, 406, 200]`.
Missing hooks block the handler. The preview check then rejects a request.
With the preview enabled, the generated branch chooses between two replies.

## Read and bind a plan

Inspect `parts.flows.report.flows` in `shifter-project.json`. The report
and code can contain source locations, names and values. Keep them private.

1. Match the exact `binding` tuple of method, path pattern and target.
   Read the original handler at `source`. Each hook spans `key` to `end`
   (exclusive), using file, line and byte column. A span can include
   several statements and the initializer of an `if`.
2. Review `steps` and supply **every** hook by its key. Recheck the keys
   after edits. They may change or refer to different code. Never take
   a binding, hook or reply key from a request.
3. Test refusals, successful requests and stored data in isolation. In
   `config/handlers.rb`, load `require_relative "../parts"`, define the
   binding and hooks, then add `binding => ShiftedFlows.bind(binding, hooks)`
   to `HANDLERS` before it is frozen. Keep existing entries.

Hooks receive the Rack environment and a fresh state hash shared within
one request. Review all side effects, error paths and transaction boundaries.

| Hook | What to implement |
| --- | --- |
| `around` | Port the local wrapper. The third argument is a callable. Invoke `inner.call` only after access checks. Return a Rack response. |
| `run` | Execute the statements in order. Save needed results in state. The return value is ignored. |
| `nil`, `bool`, `text` | Execute the steps ending in an assignment. Return a hash keyed by the reported `result` string. Supply the actual value for the comparison. For a Go nil test, supply Ruby `nil` only when the Go value compares equal to nil. |
| `predicate` | Evaluate the whole condition and return `true` or `false`. |
| `finish` | Complete the path and return a Rack triple, including any headers and body. A bare return may need this hook too. |

A missing hook anywhere in the plan returns 501 before any hook runs.
An absent result key or a non-boolean decision stops the request at that
point with 501. Earlier effects are not rolled back. Hook exceptions
propagate to the caller.

## Limits

Only ordinary Go registrations with one local handler and at most one
local wrapper are considered. Shifter can keep `if`, `else if`, `else`
and `return`. It can compare the request method with a string or a
standard Go constant such as `http.MethodGet`. It can check the result
of the preceding assignment against nil, a boolean or a string. More complex
conditions need a predicate hook. A plan requires at least one branch
and at least one supported comparison or fixed reply.

Loops, `switch`, `select`, `defer`, goroutines, nested functions and branches
nested more than 24 levels are excluded. Review skipped entries under
`parts.flows.report.issues`. For those routes, supply a complete handler.
There is no standalone flows command or reverse conversion.
