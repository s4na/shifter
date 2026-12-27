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
| `input` | Read one [path input](path-inputs.md) before the next call. Return a hash with a non-nil value for `result` and keep the input in the request state. |
| `predicate` | Evaluate the whole condition and return `true` or `false`. |
| `finish` | Complete the path and return a Rack triple, including any headers and body. A bare return may need this hook too. |

A missing hook anywhere in the plan returns 501 before any hook runs.
An absent result key or a non-boolean decision stops the request at that
point with 501. Earlier effects are not rolled back. Hook exceptions
propagate to the caller.

## Share a wrapper with a rule for each route

A local wrapper can serve several routes. Each route still needs an
explicit policy. Try the [synthetic Go and Rack example](../internal/flows/guard_test.go)
with the development tools.

```sh
go test -count=1 -run '^TestWrapperPoliciesAreBoundPerRoute$' ./internal/flows
```

Expect a passing test. GET and POST use different roles. DELETE uses
another wrapper. The test compares nine status codes, including refusals.
It also checks that an unlisted route cannot use a shared policy.
The role header in the test is only for synthetic requests.

1. Find an `around` hook with a `guard`. Review the wrapper body and
   every caller. Use `[declaration]` from the guard for a local function
   or `[declaration, receiver]` for a method. The latter requires the
   wrapper and the handler to use the same local variable. The receiver
   location identifies a declaration. Check the actual object, captured
   state and work at registration separately.
2. In a `wrappers` hash, map each reviewed key to
   `{call: implementation, policies: rules}`. In `rules`, map each exact
   route binding to its own non-nil policy. Use immutable values.
   The implementation receives the fixed binding, policy, Rack
   environment, request state and `inner`. Authenticate the caller and
   check access for this request before calling `inner.call`. Return the
   complete Rack response, including refusals.
3. Call `ShiftedFlows.bind(binding, hooks, responders, wrappers)`. Pass
   an empty hash for any unused group. A missing implementation or
   policy leaves the route at 501 before any hook runs. A local `around`
   entry takes priority. Even an invalid local entry blocks fallback.

When the report has no `guard`, or the callers have different startup
effects, keep individual `around` hooks.

## Handle a check and an early return together

For `if !check(w, input) { return }`, one explicit hook can decide whether
to continue and supply the complete refusal. Run the
[synthetic example](../internal/flows/check_test.go) from the repository root.

```sh
go test -count=1 -run '^TestEarlyReturnMatchesAuthorizedAndDeniedRequests$' ./internal/flows
```

Expect a passing test. It compares Go and Rack status codes, headers
and bodies for 24 GET, HEAD, POST and PATCH requests and checks the
order of calls. The test headers simulate a signed-in user and a
request check. After both checks pass, the generated code chooses
a redirect, a status or a text response. No hook supplies that reply.

1. Find a `predicate` hook with a `check`. Review the local function or
   method at `check.declaration`. Port all checks, headers and effects.
   Keep the outer wrapper and every other required hook.
2. For the original request, put
   `ShiftedFlows.check(binding, key) { |route, env, state| ... }`
   under the predicate's key in `hooks`. The block gets the exact route
   binding. When `check.parameter` points to the handler's third parameter,
   the wrapper must also save its verified argument in the request state.
   For example, use `state[:actor]`, add `argument: :actor` to the call and
   take that value as the block's fourth argument. This form requires the
   first use of the parameter, passed directly with the same named type.
3. Return exactly `true` to continue. To stop, return a Rack response
   with status 300–599, a header hash and a body supporting `each`.
   A missing or nil argument or an invalid decision stops the request
   with 501. The helper supplies the paired `check.finish` hook. Binding
   that hook too, or reusing a decision on another route, blocks the
   handler before any hook runs.

If you need another response form, bind both original hooks individually.
A [fixed reply](responses.md#what-carries-over) can follow a check that
uses the writer only on refusal. Other writes may still require a manual
response. Review how the helper uses the writer on both paths.

## Share a display helper and keep its arguments

When a `finish` hook has a `render` entry, you can port its display helper
once. Shifter passes the original name and status to your implementation.
It does not read templates or infer what the function does. Try the
[synthetic calls](../internal/flows/render_test.go) from the repository root.

```sh
go test -count=1 -run '^TestRenderKeepsTheBindingDeclarationAndCallSite$' ./internal/flows
```

Expect a passing test. It compares status, a header set by the helper
and body for nine GET, HEAD and POST requests, including denied requests.

1. Check the entire call and the local function at `render.declaration`.
   The hook must consist of one call, optionally followed by a bare return.
   It passes the original writer and request, a nonempty constant string,
   a constant integer from 200 to 599 and a named struct value. The final
   argument must be a variable or struct literal. Methods must use the
   handler's receiver. Check runtime state for each caller separately.
2. Map each reviewed declaration to a function in a `renderers` hash.
   Your function receives the fixed binding, Rack environment, request
   state, name, status and data. Port the helper's checks, headers,
   rendering and other effects. Return the complete Rack response.
   Treat the name as data. Use a trusted lookup for known templates.
3. At the hook's key, use
   `ShiftedFlows.render(binding, key, renderers) { |route, env, state| ... }`.
   The block supplies the last argument. Review its source span from
   `render.data` to `render.data_end` (exclusive), including any calls in
   a struct literal. Keep the outer wrapper and the other hooks.

Only the selected branch requests the data. A nil value stops it with
501 before calling the renderer. Missing implementations, a missing block
or reusing the hook at another site or route stop the handler with 501
before any hook runs. You can still implement an entire `finish` directly.

## Share one error response

Some `finish` hooks list a `responder` location. This points to a local
Go function or a method on the handler's receiver. A non-nil branch
passes it the original response writer and the exact error just checked,
then returns. The helper's body still needs an implementation.

After reviewing every use, you can implement that declaration once.
Pass a third hash to `ShiftedFlows.bind`, keyed by the declaration's
`responder` location. The function receives the environment, state and
checked value. Return a Rack triple. Port all access checks, logging,
headers and effects. Supply the actual error in the preceding hook.
The example returns only a fixed validation message. Keep internal
errors out of the response.

```sh
out=$(mktemp -d)
mkdir "$out/src"
cat > "$out/src/web.go" <<'GO'
package web
import (
    "errors"
    "net/http"
)
func check(value string) error {
    if value == "" { return errors.New("required") }
    return nil
}
func reject(w http.ResponseWriter, problem error) {
    http.Error(w, problem.Error(), 400)
}
func show(w http.ResponseWriter, r *http.Request) {
    if err := check(r.Header.Get("X-A")); err != nil { reject(w, err); return }
    if err := check(r.Header.Get("X-B")); err != nil { reject(w, err); return }
    w.WriteHeader(204)
}
func register(m *http.ServeMux) {
    m.HandleFunc("GET /check", show)
}
GO
go run ./cmd/shifter project --partial to-rails "$out/src" "$out/api"
ruby - "$out/api" <<'RUBY'
require File.expand_path("parts.rb", ARGV.fetch(0))
binding = ["GET", "/check", "show"]
check = ->(value) { {"err" => value.to_s.empty? ? ArgumentError.new("required") : nil} }
hooks = {
  "web.go:14:8" => ->(env, state) { check.call(env["HTTP_X_A"]) },
  "web.go:15:8" => ->(env, state) { check.call(env["HTTP_X_B"]) }
}
responders = {
  "web.go:10:1" => lambda do |env, state, error|
    headers = {"content-type" => "text/plain; charset=utf-8", "x-content-type-options" => "nosniff"}
    [400, headers, [error.message + "\n"]]
  end
}
app = ShiftedFlows.bind(binding, hooks, responders)
env = {"REQUEST_METHOD" => "GET"}
p [ShiftedFlows.bind(binding, hooks).call(env).first,
   app.call(env).first, app.call(env.merge("HTTP_X_A" => "a")).first,
   app.call(env.merge("HTTP_X_A" => "a", "HTTP_X_B" => "b")).first]
RUBY
```

Expect `[501, 400, 400, 204]`. Without the shared response, missing hooks
stop the request before either check runs. With it, either failed check
produces 400. Supplying both headers reaches the fixed 204 reply.

A local `finish` entry takes priority, even if it is invalid. All required
entries must be callable. Continue to bind the outer wrapper and other
hooks. A different receiver, a changed argument or extra work in the
branch requires an individual hook.

## Keep the order of a range loop

From the repository root, run the [nested loop test](../internal/flows/iteration_test.go).

```sh
go test -count=1 -run '^TestNestedRangesReturnFromHandler$' ./internal/flows
```

Expect the test to pass. It compares Go and Rack status and body for 10
GET and POST requests, including empty input, duplicate values and an early
return from the inner loop.

A `range` step names the loop variables in `range.index` and `range.value`.
Its `then` steps run once per pair. A `return` exits the handler, including
all outer loops. Use the following rules when binding hooks.

- A plain `[]string` literal with constant UTF-8 values and no explicit
  indices supplies its own pairs. Look for `range.strings`.
- Otherwise the `range` hook supplies an array of `[key, value]` pairs in
  iteration order. Use `ShiftedFlows.indexed(rows)` for an array of rows.
  Pass nil as the value if only a key is declared. Invalid pairs stop
  execution with 501 before entering the loop.
- Inside any body hook, `ShiftedFlows.item(state, key)` returns the current
  pair for the loop with that step's `key`. Use the outer key to read an
  outer pair. No pair remains after its loop exits.

Use fresh variables declared with `:=`. Reassignment, taking a variable's
address, `break` and `continue` are unsupported. Only bind finite inputs.
Check the actual type, iteration order, effects and any changes to the
source collection yourself. A map has no fixed order. Avoid channels and
iterator functions, especially when Shifter cannot infer a type.

## Collect keys and filter rows

For a complete loop like `for _, p := range paints { seen[p.Code] = true }`,
Shifter can populate a boolean map. It can also append rows to a separate
slice when the loop body is exactly `if seen[p.Code] { out = append(out, p) }`
or uses `!seen[p.Code]`. Try the [four-request test](../internal/flows/rows_test.go).

```sh
go test -count=1 -run '^TestRowMembershipMatchesGo$' ./internal/flows
```

Expect the test to pass. It compares GET and POST with and without access,
including duplicate keys, a false map entry and existing output rows.

A `rows` hook supplies the collections for one whole loop. For the second
example, return a hash such as `{"paints" => rows, "seen" => flags, "out" => selected}`.
Use the variable names from `rows.source`, `rows.members` and, when present,
`rows.output`. Use request-local values with the following shapes.

- Supply an ordered array of row hashes with string field names. Use
  `rows.field` and `rows.key_type` to check each key. Supported keys are
  UTF-8 strings and signed 64-bit integers (Go `int` on a 64-bit system or `int64`).
- Use a hash of keys to booleans. An absent key means false. Without an
  output array, the generated loop sets each row's entry to true.
- For selection, pass a separate mutable array. Rows whose entry is true
  are appended in order, including duplicates. With `rows.exclude`, only
  false or absent entries match. The same row objects are reused, so
  treat them as read-only. Invalid keys stop this loop with 501 before
  its first change. Earlier changes remain.

Review the source of each collection and preserve authorization in the
surrounding hooks. A row filter cannot establish who may see the data.

## Run cleanup when the handler exits

Run the [cleanup test](../internal/flows/cleanup_test.go) from the repository root.

```sh
go test -count=1 -run '^TestCleanupRunsAtHandlerExit$' ./internal/flows
```

Expect the test to pass. It compares the status and order of calls on
POST and DELETE, including a return inside a loop. It also checks that
cleanup still runs on a Ruby exception.

For `defer resource.Close()` or `defer release(resource)`, the resource must
be a variable declared inside the handler. The second form requires a
local function. Implement the `defer` hook by capturing the current value
and returning a callable that takes no arguments. For example, use
`->(_env, state) { file = state.fetch(:file); -> { file.close } }`.
Check the actual call yourself. Only use this for cleanup that does not
write a response or recover a panic.

The generated handler invokes the hook when it reaches the statement.
It runs the returned callables in reverse order at handler exit, before
returning to the wrapper. It ignores their return values. A non-callable
result stops the handler with 501 and runs earlier cleanup. Exceptions
propagate after cleanup. If cleanup raises, the last exception wins.

## Release a resource only after acquiring it

Run the [cancellation test](../internal/flows/acquire_test.go) from the repository root.

```sh
go test ./internal/flows -run '^TestSelectRegistersOnlyAnAcquiredResource$' -count=1
```

Expect a passing test. It compares the status and cleanup order of four POST
and DELETE requests. Only one case is ready on each request. The test also
checks that Rack releases the resource when a later hook raises an exception.

Shifter recognizes a two-case Go `select`, in either order. One case sends
`struct{}{}` to a `chan struct{}` variable and only defers a function that
receives from that same channel. The other waits for `<-r.Context().Done()`
and only returns. Check that the channel and request stay the same throughout.

1. Implement the `acquire` hook for the whole selection. Handle synchronization,
   cancellation and the choice when both cases are ready in the host application.
   Rack does not infer cancellation from request data.
2. On success, return a callable that releases the resource. The handler
   continues. The callable runs once on exit in reverse order with other
   deferred calls. If acquisition raises before returning, the hook is
   responsible for any release.
3. On cancellation, return `:cancelled`. Supply the response in the separate
   `finish` hook at the bare return. The handler skips later work and registers
   no release. Any other non-callable result stops the handler with 501.

## Compare a call result or query value

Run the [query test](../internal/flows/string_test.go) from the repository root.

```sh
go test ./internal/flows -run '^TestDirectStringAndQueryGuards$' -count=1
```

Expect the test to pass. It compares Go and Rack status codes for 22 GET
requests and checks that early rejection skips the query read.

For a direct comparison with a constant string, use the hook specified
by the plan. The generated code performs the comparison, including `!=`.

- `string` calls a local function or method returning a string. Implement
  the call, including any effects, and return its string result.
- `query` reads `r.URL.Query().Get("mode")` with a fixed nonempty key.
  Return the **raw** query string at this point in the handler. Use
  `->(env, _) { env.fetch("QUERY_STRING") }` only if no earlier code
  changed it. The generated code decodes percent escapes and plus signs,
  skips pairs with invalid escapes or literal semicolons, and compares
  the first matching value. Missing keys give an empty string. With the
  default settings of Go 1.26 and 1.27, a query with more than 10,000
  parts also gives an empty string. The limit counts empty parts. Custom
  `GODEBUG=urlmaxqueryparams` settings are unsupported.

These two hooks take the place of the previous `predicate` for supported
calls. Returning a boolean or any other non-string value gives 501.
Recheck existing bindings when regenerating a project.

## Call a local function and scan digits

Run the [local function test](../internal/flows/local_test.go) from the repository root.

```sh
go test ./internal/flows -run '^TestLocalCallsAndDigitScan$' -count=1
```

Expect a passing test. It compares the order of calls, status and body
for seven requests. The body includes a byte offset after a multibyte character.

- For a local `func(string) (string, bool)`, the `lookup` hook returns
  a callable. Port its body and captured data, including any effects.
  Each `lookup_value` step calls it with the reported constant string
  `lookup.argument` and expects `[string, true]` or `[string, false]`.
  The declaration and every call must be direct statements in the handler.
  Calls use `:=` with two fresh names or one fresh name and `_`.
  A body that directly uses the writer or request, declares a nested
  function, loops or communicates over channels is excluded.
- For `for i < len(s) && s[i] >= '0' && s[i] <= '9' { i++ }` at the
  same level, the `digits` hook supplies `[string, start]`. Pass the
  original bytes of the Go string or byte slice. The starting Go `int`
  must be between zero and the byte count, inclusive. Rack advances
  the offset over ASCII digits only.
- In a later hook, read `ShiftedFlows.value(state, key)` with the
  `lookup_value` or `digits` step key. It returns the original pair or
  the ending byte offset. Apply later changes yourself. Results last
  until handler exit. Invalid hook results stop the request with 501.

## Return a value and an error to a wrapper

```sh
go test ./internal/flows -run '^TestWrappedResults$' -count=1
```

This compares 12 requests in Go and Rack. Two registrations use the same
handler but pass different boolean options. Check the response and when
the cursor closes, including on an early return.

- A local wrapper that returns `http.HandlerFunc` can take a local handler
  and a constant boolean. The handler takes a writer, a request and one
  extra argument and returns `(any, error)`. For a plan with `result_option`,
  implement `around` as `(env, state, inner, option)`. Apply the policy,
  supply the extra input in shared state, and turn the result of
  `inner.call` into a Rack response. The option is passed unchanged even
  when the handler simply returns another call. No policy is inferred.
- The `result` hook covers the entire marked span, including the return.
  Supply `ShiftedFlows::Result.new(value, error)`. A direct return of the
  error just checked against nil can forward it without another hook.
  A positional literal of a local error type can become
  `ShiftedFlows::Failure` with its `type` and `fields`. Only simple
  constants in up to eight string, boolean or signed 32-bit-range
  `int` fields qualify. Implement the error's meaning in the wrapper.
- A `cursor` hook runs once per `Next()` check on a local result from
  `Query` or `QueryContext`. Return true to run the body, false to exit.
  Implement the query, row reads, counter updates, cleanup and error
  checks at their marked positions. An invalid result or cursor value
  stops execution with 501. No database connection is generated here.

## Limits

Only ordinary Go registrations with one local handler and at most one
local wrapper are considered. Shifter can keep `if`, `else if`, `else`
and `return`. It can compare the request method with a string or a
standard Go constant such as `http.MethodGet`. It can check the result
of the preceding assignment against nil, a boolean or a string. More complex
conditions need a predicate hook. A plan requires a result wrapper, a supported loop, a
supported `select` or a branch with a supported comparison, local function
call, early return check, display call or fixed reply.

Other loops, deferred calls, nested functions and `select` statements are
excluded, as are `switch`, goroutines and branches nested more than 24 levels.
Review skipped entries under
`parts.flows.report.issues`. For those routes, supply a complete handler.
There is no standalone flows command or reverse conversion.
