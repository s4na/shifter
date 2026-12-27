# Move a Rails action to Go in steps

**English** · [日本語](rails-flows.ja.md) · [Guides](README.md)

A [partial project](projects.md) can preserve the order of a controller's
branches and some [fixed replies](responses.md). You supply the other work
as Go functions called hooks. Each incomplete route returns **501** until
you attach its handler.

## Compare two connected routes

Install the [development tools](development.md) and run this command from
the repository root. It uses only the [bundled controller](../demo/action_flow/controller.rb)
and a temporary directory. It opens no listening port.

```sh
ruby demo/action_flow.rb
```

Expect a report of **0 of 2** routes translated in full. Both need your
code. The [demo](../demo/action_flow.rb) copies the [handwritten hooks](../demo/action_flow/bindings.go.txt)
into the generated project and registers `show()` and `index()` in the
`actions` list in `handlers.go`. The last line should read
`16 requests and 32 follow-up requests matched Rails`.

The [test](../demo/action_flow/check.go.txt) sends GET and HEAD through
the generated router. Guests get 403. For members, the path supplies the
ID even when the query says `?id=unused`.

| Member request | First response | Message on the next GET to `/items` |
| --- | --- | --- |
| `/items/absent` | 302 from `rescue Missing` | `notice` with `Missing.` |
| `/items/blocked` | 302 from the first branch | `alert` with `Blocked.` |
| `/items/summary` | 202 with a JSON body hook | None |
| `/items/detail` | 200 with a [Jbuilder view](../demo/action_flow/app/views/items/show.json.jbuilder) | None |

HEAD returns no body. Each case makes two more requests to `/items`
in the same session. The second one must have no message. The test compares
status, Content-Type, Location and body for all 48 responses. Rails uses
its session cookie. Go uses one in-memory session per case. Supply your
own authorization checks, record lookup and session storage before use.

## Try a permission check

Install the [development tools](development.md). From the repository root,
make a small controller. The membership test and the login callback need
hooks. Shifter only reads these files.

```sh
out=$(mktemp -d)
mkdir -p "$out/src/config"
cat > "$out/src/config/routes.rb" <<'RUBY'
Rails.application.routes.draw do
  get "notes", to: "notes#show"
end
RUBY
cat > "$out/src/controller.rb" <<'RUBY'
class NotesController < ActionController::Base
  before_action :require_login
  def show
    return render(plain: "blocked", status: :forbidden) unless member?
    render plain: "read"
  end
end
RUBY
go run ./cmd/shifter project --partial to-go "$out/src" "$out/app"
```

Open `$out/app/shifter-project.json`. Under `parts.flows.report.flows`,
one action has one binding and two hooks. The `predicate` key
`controller.rb:4:64` points to `member?`. Keys contain the file, line and
byte column, starting at 1. The end position is exclusive. Check them
again after each source change.

In the same shell, use test roles to exercise both checks.

```sh
cat > "$out/app/hooks_test.go" <<'GO'
package main

import (
    "net/http"
    "net/http/httptest"
    "strconv"
    "testing"

    "example.invalid/translated/parts/callbacks"
    "example.invalid/translated/parts/flows"
)

func TestAccess(t *testing.T) {
    key := flows.Binding{"GET", "/notes", "notes#show"}
    for role, want := range map[string]int{
        "missing": 501, "anonymous": 401, "visitor": 403, "member": 200,
    } {
        hooks := flows.Hooks{
            Around: callbacks.Bind(key[2], callbacks.Hooks[flows.State]{
                Before: map[string]func(*http.Request, flows.State) callbacks.Decision{
                    "require_login": func(*http.Request, flows.State) callbacks.Decision {
                        if role == "anonymous" {
                            deny := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(401) }
                            return callbacks.Decision{Stop: deny}
                        }
                        return callbacks.Decision{Continue: true}
                    },
                },
            }),
            Steps: map[string]flows.Hook{
                "controller.rb:4:64": func(*http.Request, flows.State) flows.Outcome {
                    return flows.Outcome{Choice: strconv.FormatBool(role == "member")}
                },
            },
        }
        if role == "missing" {
            hooks.Steps = nil
        }
        w := httptest.NewRecorder()
        flows.Bind(key, hooks).ServeHTTP(w, httptest.NewRequest("GET", "/notes", nil))
        if w.Code != want {
            t.Fatalf("%s got %d, want %d", role, w.Code, want)
        }
    }
}
GO
(cd "$out/app" && go test -v -run '^TestAccess$' .)
```

Expect `TestAccess` to pass. A missing hook blocks the whole action with
501. The wrapper rejects an anonymous caller with 401. A visitor gets 403
and a member gets 200. These test roles are local values. In your own
handler, check the authenticated identity and permissions on the server.

## Check callback order

`parts.callbacks.report.chains` groups unfinished routes by controller and
action. Check the order, source locations and guards in `steps`. Each chain's
`issues` are zero-based indexes into the same report's `issues` list.
Unresolved declarations can change or remove any listed registration.

- Shifter follows named `before_action`, `around_action`, `after_action`,
  prepends, appends and static skips. It applies `only` and `except`.
  Registering a method again for the same kind replaces the earlier entry.
  It also reads parent classes and simple `ActiveSupport::Concern` inclusion blocks.
- `converted` counts targets with fully resolved declarations and at least
  one remaining step or a supported rescue block. If zero, there is no `parts/callbacks` package.
  Dynamic settings, unknown class effects and callbacks defined as blocks
  prevent a target from running.
- Pass a reviewed `controller#action` to `callbacks.Bind` as above.
  Implement the methods yourself. `Before` must return either a continuation
  or a response. `Around` calls the next step synchronously once or returns
  its own response. `After` runs in reverse order on the way back out,
  unless a `Before` stopped the chain. Supply pure functions returning a
  boolean and an error in `Conditions` for named `if` and `unless` guards.
- An unknown target, a missing hook or a condition error produces 501.
  Review authentication, initialization, exceptions, middleware and built-in
  framework behavior separately. No route is enabled automatically.

### Check headers and map errors

```sh
go test ./internal/callbacks -run '^TestInheritedHeaderAndRescue$' -count=1
```

The test compares Rails with generated Go for five requests, including
a missing header, an empty value and failures before and during the action.

- A single `skip_before_action` can use `if` or `unless` with a lambda such as
  `-> { request.has_header?("HTTP_X_BADGE") }` for an unguarded method.
  Check how the server and proxy map `X-` headers to Rack keys before setting
  `HeaderPresence: true`. An empty value counts as present. An ambiguous
  spelling with underscores returns 501. Supply the authentication logic yourself.
- One inherited or local `rescue_from` can list exception constants and render
  a fixed JSON object with simple ASCII strings and a numeric 400–599 status.
  Map every listed name to a Go error in `Exceptions` before binding.
  Call `callbacks.Raise(err)` synchronously inside a hook or the action,
  before it returns the HTTP handler. Never call it in a goroutine or in
  the returned handler. It stops the chain, including pending after actions.
  A match via `errors.Is` returns the declared response. Unmapped errors
  return 501 and unrelated panics propagate. Raising after an inner handler
  returns also gives 501. Earlier side effects may already have occurred.

## Connect a reviewed route

Each entry describes one action. Several routes can share it. `bindings`
lists each original method, path pattern and target. Use the exact triple
in code. Do not take keys or redirect origins from a request.

For the example above, write a function `noteHooks(target string) flows.Hooks`
that checks real permissions on each request. Use `target` in the call to
`callbacks.Bind`. In `manualHandlers` in `handlers.go`, replace the empty
`actions` list with these lines.

```go
key := Binding{"GET", "/notes", "notes#show"}
actions := []FlowBinding{{Key: key, Hooks: noteHooks(key.Target)}}
```

The server calls `flows.Bind` at startup and uses the same key to select
the handler. The router supplies path values and allows HEAD for GET.
Register each alias separately. Repeating an action key or using it in
both `actions` and the [manual handler map](projects.md#connect-the-remaining-handlers)
returns **501** for that key without running either handler.

## Read the plan and supply hooks

`Around` is required even when the controller shows no callbacks. Review
inherited behavior, authorization, middleware, exceptions and transactions.
Return an early handler to stop or call `next()` to evaluate the action
once. Wrap the returned handler as needed. A fresh `State` map is shared
by hooks on one request.

Cover every other hook, including branches the current request may never take.
You can [share format and origin settings](#share-format-selection-and-a-redirect-origin).
For the rest use `Steps` or, for hooks with a path value or parameter filter,
[`WithInputs`](rails-inputs.md). For a terminal `render`, check for a
[generated view](#render-a-json-response) or a [body hook](#supply-json-or-text).
Use one registration per key. Return `Outcome{Stop: handler}` for a terminal
response or set only `Choice` as shown below. If the operation fails,
you can [select a rescue clause](#select-a-rescue-clause).

| Hook | What to supply |
| --- | --- |
| `predicate` | Evaluate the original condition and return `"true"` or `"false"`. Shifter applies `unless` itself. |
| `run` | Perform the statement and return `"continue"`. |
| `finish` | Use `Stop` for the final operation and its response, including implicit rendering. |
| `format` | Negotiate the request format and return one listed name, such as `"json"`. |
| `head_format` | Supply `"html"`, `"json"` or `"text"` for this reply. |
| `origin` | Supply the trusted origin for a redirect. |
| `segment` | Supply one authorized route value using ASCII letters, digits, underscores or hyphens. |
| `flash` | Register [message storage](#save-a-message-for-the-next-request) in `WithFlash`. |

The report marks `params`, [filter calls](parameters.md) and possible
reads inside hooks. Check the original code. A method name alone
cannot tell you which records to load. Keep reads, writes, error handling
and parameter checks in their original order.

## Share format selection and a redirect origin

For a reviewed action, set `hooks.StandardFormats = true` to fill every
`format` and `head_format` hook. Set `hooks.RedirectOrigin = "https://example.invalid"`
to fill every `origin` hook with the same trusted HTTP(S) origin. Supply no
path, credentials, query or fragment. A port must be between 1 and 65535.
Never use request headers to set the origin.
These fields appear only when the generated project includes the corresponding
support. Use either option or both. Remove the matching entries from `Steps`.
A duplicate, unused option or missing hook stops the request with **501**
before callbacks. Keep `Around`, authorization, route arguments, flash storage
and the other hooks for every branch.

The generated selector runs when `Around` calls `next`, before action steps.

1. It checks the router's extension or default, then the `format` query
   parameter, then the top-level `format` parameter in the body. When needed,
   it reads up to 1 MiB of a JSON object or URL-encoded form, plus one byte
   to detect overflow. The action can still read the original body.
2. Otherwise, it reads one `Accept` header in order. Supported formats are
   HTML, JSON, plain text, YAML and Turbo Stream. Check that the original
   application uses the matching MIME registrations. A generated `head`
   that sets Content-Type requires HTML, JSON or plain text. Without a header
   or with a browser list such as `application/json, */*`, the selector checks
   for an extension on the original escaped path. For a wildcard route with
   `format: false`, `/bundle/item.json` selects JSON here, while an explicit
   `Accept: text/plain` takes priority. With no extension it uses HTML.
   A bare `*/*` selects the first declared `respond_to` branch. The report
   records this choice as `wildcard`. A standalone `head` uses HTML for `*/*`.
3. The action picks the first requested format it supports. An unreadable
   preference list stops the action before its first step. If no branch matches,
   the action stops at that branch. Both cases return **501**. If a nested
   `respond_to` selects a different format, the action returns **501** before
   entering the inner branch. Earlier operations may already have run.
   Keep manual hooks
   for custom formats, weighted preferences, XHR defaults or requests whose
   parameters or body were already consumed or changed.

Run the [comparison](../cmd/shifter/rails_flows_test.go) on the bundled
synthetic controller.

```sh
go test -count=1 ./cmd/shifter -run '^TestRailsFlow(PreservesOrderAndReturns|NestedFormats)$'
```

Expect `ok`. The test compares 32 GET and POST requests with Rails, both
with manual hooks and with these options. It checks execution order, status,
Content-Type, Location and body.

## Redirect to a named route

Only `project --partial to-go` combines route names with response
candidates. Run this separate example from the repository root. It uses
a local test value in place of loading and authorizing a record.

```sh
out=$(mktemp -d)
mkdir -p "$out/src/config"
cat > "$out/src/config/routes.rb" <<'RUBY'
Rails.application.routes.draw do
  get "/go", to: "notes#go"
  get "/cards/:id", to: "cards#show", as: :card
end
RUBY
cat > "$out/src/controller.rb" <<'RUBY'
class NotesController < ApplicationController
  def go
    redirect_to card_path(@card), status: :see_other
  end
end
RUBY
go run ./cmd/shifter project --partial to-go "$out/src" "$out/app"
cat > "$out/app/redirect_test.go" <<'GO'
package main

import (
    "net/http"
    "net/http/httptest"
    "testing"

    "example.invalid/translated/parts/flows"
)

func TestMove(t *testing.T) {
    key := flows.Binding{"GET", "/go", "notes#go"}
    for value, status := range map[string]int{"item-7": 303, "a/b": 501} {
        h := flows.Bind(key, flows.Hooks{
            Around: func(_ *http.Request, s flows.State, next func() http.HandlerFunc) http.HandlerFunc {
                s["card"] = value
                return next()
            },
            Steps: map[string]flows.Hook{
                "controller.rb:3:27": func(_ *http.Request, s flows.State) flows.Outcome {
                    return flows.Outcome{Choice: s["card"].(string)}
                },
                "controller.rb:3:5": func(*http.Request, flows.State) flows.Outcome {
                    return flows.Outcome{Choice: "https://example.org"}
                },
            },
        })
        w := httptest.NewRecorder()
        h.ServeHTTP(w, httptest.NewRequest("GET", "/go", nil))
        expected := ""
        if status == 303 {
            expected = "https://example.org/cards/item-7"
        }
        if w.Code != status || w.Header().Get("Location") != expected {
            t.Fatal(w.Code, w.Header())
        }
    }
}
GO
(cd "$out/app" && go test -v -run '^TestMove$' .)
```

`TestMove` passes. The first value produces **303** with
`Location: https://example.org/cards/item-7`. A slash in the second
value gives **501** without a Location header.

Check the `helper`, original argument, route, and `review_declarations`
in the [response report](responses.md#reuse-a-rails-reply-in-go). A
standard `_path` or `_url` helper can use a fixed path or one whole
parameter. A parameter must come from a local variable, instance variable
or simple call without arguments. Supply the authorized `to_param` value
in the `segment` hook and configure the HTTP(S) origin in `origin`.
The segment runs first. If you call a `route_redirect` directly, pass
both `Segment` and `Origin` in `responses.Options`.

Use standard URL generation at the site root. Helpers with `self` are
accepted. If `default_url_options` only supplies a hash with `host`, `port`
or `protocol`, implement those choices in `origin`. Verify the origin for
both relative and absolute helpers. Check for overrides and changes
outside the inspected files. Route defaults, format constraints, query
strings, fragments, wildcards and multiple parameters are
out of scope. Segments named after URL options, such as `:host` or
`:anchor`, cannot supply a redirect value.
Review any omitted or dynamic route declarations before binding.

### Save a message for the next request

A named redirect in a controller derived from `ActionController::Base`
can carry one literal string in `notice:` or `alert:`. Check the `flash`
entry in the response report. Interpolation, computed messages, `flash:`
hashes and API-only controllers are outside this support.
Shifter skips this message when a controller, its parent or a local
mixin references `_flash_types`. Check external modules and any global
changes to the set of accepted messages yourself.

Register `WithFlash[site]` under the `flash` hook key, alongside the usual
origin and any segment hooks. Your function receives the request, shared
state and a `responses.Flash` with `Kind` and `Message`. Check your session
middleware and any custom flash behavior before connecting it. Save the
message for the next request by the same user and handle its expiry.
Shifter supplies no session store.

The flow checks the destination before calling the store. A missing
store prevents all hooks from running. A storage error returns 501
without redirecting. Earlier writes are not rolled back.

```sh
go test -count=1 ./cmd/shifter -run '^TestRailsFlashRedirects$'
```

Expect `ok`. The [Rails fixture](../cmd/shifter/rails_flash_test.go)
makes eight requests combining GET, HEAD, access levels and outcomes.
The [Go test](../cmd/shifter/testdata/rails_flash_test.go) checks the
response and compares the saved message with what Rails delivers on the
next request. It does not test a production session store.

## Render a JSON response

For a controller descended from `ActionController::Base`, a `finish`
hook can include `view.name` and `view.status`. It points to a generated
[Jbuilder view](views.md). A final `render :index, status: :accepted`
can select the view. An empty action, an action ending in an instance
variable assignment or a bare `format.json` can select it implicitly.
In that case the report marks `implicit`. Assignments still require hooks.
Direct access to status, headers or the response body can rule out both
view and fixed response candidates. Check indirect changes in helpers and callbacks yourself.

Confirm JSON negotiation, variant, layout and authorization before binding.
Set `WithViews[site]` to a function returning inputs, an optional resolver
and an error. Use the reviewed finish key. Do not also bind that key in
`Steps` or `WithInputs`. You can use only `Steps` for a custom response.
A missing input or resolver error produces 501 without partial JSON.
Review [the four bindings](../demo/view_actions/check.go.txt) and run the
synthetic comparison with Jbuilder installed.

```sh
ruby demo/view_actions.rb
```

Expect `16 Rails responses matched Go`. This compares status, content type
and parsed JSON for readers and guests. The demo supplies permission and
data hooks, calls the bound functions and also tests missing hooks and HEAD.
It leaves all four routes unbound in the server.

## Supply JSON or text

If a final `render json:` or `render plain:` uses a variable or call,
look for `body` on its `finish` hook. Check the expression at `body.source`,
the format in `body.kind` and `body.status`. The status must be fixed and
allow a body. Extra render options, conflicting media types and direct
changes to the response can rule out this shortcut.

If `body.header` is present, [supply the header and body together](#send-a-custom-header-with-the-body).
Otherwise, register a function in `WithBodies` under the **hook key**. It receives
the request, the shared state and [inputs for this step](rails-inputs.md).
Check permissions and supply the complete UTF-8 body as `[]byte`.
For JSON, preserve the application's serialization, including field
names and any omitted values. The handler sends the bytes as supplied,
sets the status and Content-Type and omits the body on HEAD.
It copies the body before validation, so `Around` can reuse the hook's
buffer after `next()` returns. This also applies to `WithHeaderBodies`.

An error, nil slice, invalid UTF-8 or malformed JSON returns 501. Use
`[]byte("")` for empty text. To select a rescue clause or return your own
error response, use `Steps` or `WithInputs` in place of `WithBodies`.

Compare the [controller](../cmd/shifter/rails_bodies_test.go) and
[Go hooks](../cmd/shifter/testdata/rails_bodies_test.go) from the repository root.

```sh
go test -count=1 ./cmd/shifter -run '^TestRailsDynamicResponseBodies$'
```

Expect `ok` after 26 requests covering GET, HEAD, POST, denied access,
path values and filtered parameters. The test also checks rejected hooks
and invalid bodies.

### Follow a final method call

If an action ends by calling another method on the same controller,
look for `body.call`. Check the call at `source` and the declaration at
`target`. Shifter follows one direct call to a method ending in a dynamic
JSON or text render. Both actions and private helpers can qualify. Keep
`Around` on the original action. A Ruby method call does not run the other
action's callbacks a second time.

Supply each hook in order, including any work before the call and inside
the helper. Use the final render's key for `WithBodies`. If the call takes
one literal boolean, `in.BoolArgument()` returns that value and `true`.
With no argument it returns `false, false`. Check for overrides, changes to
parameters and indirect effects. Use separate state keys for each method's
locals. The helper does not reuse the action's path and filter bindings.
Mixins, ambiguous definitions, dynamic arguments or earlier uses of the
argument can leave the entire call for manual review.

Compare the [controller](../cmd/shifter/rails_tail_test.go) and
[hooks](../cmd/shifter/testdata/rails_tail_test.go).

```sh
go test -count=1 ./cmd/shifter -run '^TestRailsTerminalCalls$'
```

Expect `ok` after 24 GET and HEAD requests covering early returns, both
boolean values and denied access. Removing a helper hook gives 501 before
any callback runs.

### Send a custom header with the body

Shifter can pair `response.set_header("X-Edition", edition)` with the
dynamic render immediately after it. The field name must be a literal
starting with `X-` or `x-`, followed by groups of ASCII letters or digits
separated by hyphens. Its value must be a local variable. Other direct
access to the response rules out this pairing.

Read `body.header.source` and review the field with your middleware and
proxy settings. Supply the original `Around` and all earlier hooks. A
multiple assignment is one `run` hook. Perform it once and keep the results
in the shared state. For the final render key, register only
`WithHeaderBodies`. Return a `flows.HeaderBody` with the exact reviewed
`Name`, the authorized `Value` and the complete `Body`, plus a nil error.
Never let the request choose the name. Use a nonempty printable ASCII
value without leading or trailing spaces. The handler validates the
header and body before sending either. A mismatch, invalid data or error
gives 501. HEAD retains the header.

Compare the [controller](../cmd/shifter/rails_header_body_test.go) and
[hooks](../cmd/shifter/testdata/rails_header_body_test.go).

```sh
go test -count=1 ./cmd/shifter -run '^TestRailsCustomHeaderBody$'
```

Expect `ok` after eight GET and HEAD requests. The test checks access,
execution order, status, header, Content-Type and body. It also checks
that missing hooks and invalid responses cannot send the custom header.

## Select a rescue clause

For a method with `rescue` clauses, read `rescues` in source order. Each
entry lists the exception class names, optional local variable, steps and
source key. Review class names and inheritance. In the hook for the failed
operation, map the error to the first matching clause. Use `Stop` to handle
an unmatched error. Shifter never loads Ruby classes or catches Go panics.

In the [sample controller](../cmd/shifter/rails_rescue_test.go), a lookup
can raise `Missing` or `Deleted`. The [Go hook](../cmd/shifter/testdata/rails_rescue_test.go)
stores the message needed by the next step in `s["problem"]` and returns
`flows.Outcome{Rescue: "controller.rb:8:3"}`. This skips the rest of the
action and runs only that clause with the same state. Use the key from
your own report. Combining `Rescue` with another result, picking an unknown
key or entering another clause from inside one returns 501.

```sh
go test -count=1 ./cmd/shifter -run '^TestRailsMethodRescue$'
```

Expect `ok` after the test compares status, Content-Type, body and event
order for ten requests. It also checks invalid results and a missing hook.

Shifter requires an operation hook in the protected body and explicit
class names on each clause. It skips nested rescue, `retry`, `else` on
rescue and `ensure`. If the action can select a format before failing,
check the resulting content type and supply the rescue response by hand.

## Check the limits

Shifter looks for one direct, public action without arguments. It handles
simple `if`, `unless`, early returns and a final `respond_to` with named
formats. Only terminal fixed responses can run automatically. Before
binding, check the [response report](responses.md) for `review_declarations`
and look for overrides, dynamic definitions and custom rendering.
Ambiguous matches, loops, nested rescue blocks, a reply followed by more work
and actions with no reusable branch, rescue clause, path value, filter
or reply can appear in `issues`.

Missing hooks cause 501 before any hook runs. An invalid result can also
produce 501 after earlier steps. Shifter does not roll back those effects.
Use isolated fixtures to compare allowed and denied requests, errors,
stored rows, event order, status, headers and body before serving traffic.
