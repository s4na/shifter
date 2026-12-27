# Move web routes between Rails and Go

**English** · [日本語](routes.ja.md) · [Guides](README.md)

Extract routes from an existing app and use them to dispatch requests in
another language. Supply a handler for every translated route or startup
fails. You remain responsible for authentication, database access, controller
logic, views and middleware.

## Inspect before generating files

Follow the [setup guide](development.md). Expanding Rails declarations
requires Prism and Action Pack 8.1. Shifter does not start the source app.
Keep inputs and generated files local and outside version control.

```sh
go run ./cmd/shifter routes to-go testdata/rails
go run ./cmd/shifter routes to-rails testdata/http-go
```

Pass the Rails root or the directory containing the Go package that registers
routes. Omit the destination to print a JSON report.

- `routes` includes the HTTP method, path, original target, file and line.
  Rails defaults include each value and whether it is a symbol. `:key` captures
  one segment and a trailing `*key` captures multiple segments.
- `issues` flags unsupported declarations and possible ordering problems.
  Any issue stops normal generation. After review, use `routes --partial to-go`
  or `routes --partial to-rails` to generate a subset. Missing constraints or
  routes can direct requests to a different handler. Verify permissions and
  responses against the original app before exposure.

## Select production routes

For original Rails input, put `--production` immediately after `routes`,
`app`, `project` or `native`, as in `shifter routes --production to-go INPUT`.
Put it before `--partial` when using both. This neither boots the application
nor consults the converter's environment.

For route declarations inside `if`, `unless`, `else` or a trailing condition,
the reader treats `Rails.env.production?` as true and
`Rails.env.development?` and `Rails.env.test?` as false. It inspects only the
selected branch. Compound tests, custom environments, `elsif` and unsupported
declarations in the selected branch still need review. The selection stays
in `routes.json` as `production: true`. Omit the option on a return trip.
Without this flag, environment tests in the original source need review.

When expanding Rails routes Shifter reads the optional
`config/initializers/inflections.rb` as text. Use literal English
`irregular` and `acronym` rules in an `ActiveSupport::Inflector.inflections`
block. Other initializer code in that file stops route generation.
[Native conversion](native.md) uses the same rules for controllers, models
and foreign keys. Shifter never loads the initializer.

## Read a Go route table

Use `--table` when a Go package stores routes in a slice of structs with
Rails-style paths. Pass the exact package variable name. Shifter reads only
its initializer. It does not combine those rows with `Handle` or `HandleFunc`
registrations.

```sh
tab=$(mktemp -d)
mkdir "$tab/pkg"
cat > "$tab/pkg/table.go" <<'GO'
package web
type Rule struct { Method, Path, Target, Action string }
var Guide = []Rule{
    {Method: "GET", Path: "/reports/~:tag(.:format)", Target: "reports", Action: "show"},
    {Method: "HEAD", Path: "/reports/~:tag(.:format)", Target: "metadata"},
}
GO
go run ./cmd/shifter routes --table Guide to-rails "$tab/pkg"
go run ./cmd/shifter routes --table Guide to-rails "$tab/pkg" "$tab/rails"
go run ./cmd/shifter routes to-go "$tab/rails" "$tab/restored"
cmp "$tab/rails/routes.json" "$tab/restored/routes.json"
```

Expect two routes, no issues and a silent `cmp`. A GET for
`/reports/~west.xml` selects `reports` with `tag=west` and `format=xml`.
HEAD selects `metadata`. The first matching row for the method wins.
HEAD falls back to GET if no HEAD row matches.

- Write each row as a keyed struct literal. Use constant strings for
  `Method`, `Path` (or `Pattern`) and `Target` (or `Endpoint`). Standard
  method constants such as `http.MethodGet` also work. An optional `Action`
  reaches the resolver separately as `route["action"]` in Rails and
  `r.Action` in Go. Include it in your lookup when targets repeat.
- End the path with `(.:format)` to allow an extension. A fixed prefix before
  `:name` can contain ASCII letters, digits, underscores, hyphens, tildes and
  `@`. Reserve `controller` and `action` for Rails.
- Dynamic values, extra fields in a row and direct assignments to these
  routes appear in `issues`. Inspect them before using
  `routes --partial --table Guide to-rails`. Only the initial rows can be
  translated. Check writes through aliases, custom priorities, defaults,
  middleware and access controls separately.

## Generate a router

```sh
out=$(mktemp -d)
go run ./cmd/shifter routes to-go testdata/rails "$out/shifted"
go run ./cmd/shifter routes to-rails testdata/http-go "$out/rails"
go build -o "$out/router.a" "$out/shifted/router.go"
ruby -c "$out/rails/config/routes.rb"
go test -count=1 -run '^TestRouter' ./cmd/shifter
```

Each new directory contains source and `routes.json` with two routes in
this example. Registrations are written directly into the source. Startup
does not read the JSON. The [integration tests](../cmd/shifter/routes_test.go)
send requests through the generated routers.

## Translate back

Use an untouched output directory as the input. Continue in the same shell
with `out` from the previous step.

```sh
go run ./cmd/shifter routes to-rails "$out/shifted" "$out/restored-rails"
go run ./cmd/shifter routes to-go "$out/rails" "$out/restored-go"
cmp "$out/shifted/routes.json" "$out/restored-rails/routes.json"
cmp "$out/rails/routes.json" "$out/restored-go/routes.json"
```

Both `cmp` calls are silent and exit **0**. The report preserves registration
order, methods, paths, original targets and locations, supported defaults and
issues. If there were issues, the reverse conversion needs `--partial` too.
The original source layout and handler code cannot be recovered.

The same version of Shifter regenerates the router from the report and checks
both source and JSON byte for byte. The generated source ends with the SHA-256
of the full JSON, including issues. Edited files, extra files, links or old
formats stop the conversion. Regenerate from the source application in those
cases. This checks consistency only. Never run output from an unknown source.

## Preserve Rails defaults

For `GET /bins/west`, `zone` takes the path value `west` and `format` defaults
to `json`. Query string values do not override either one.

```ruby
get "bins/:zone", to: "bins#show", defaults: { zone: "north", format: :json }
```

In Go, read both as strings with `r.PathValue("zone")` and `r.PathValue("format")`.
After translating back to Rails, string and symbol defaults retain their types.
For `GET /bins/west.xml`, the extension sets `format` to `xml` instead of the
default. The captured `zone` still holds `west`.

Both `defaults:` options and `defaults` blocks are supported. Use symbol keys
other than `controller` and `action`. Start keys and symbol values with an ASCII
letter or underscore, then use ASCII letters, digits or underscores. String
values must contain a non-whitespace character and no control characters.
Unsupported defaults appear in `issues`. Partial generation skips routes from
that declaration.

## Check dots and extensions

The report records how the original route interprets dots in `path_style`.

| Value | How the generated router handles dots |
| --- | --- |
| `rails` | Rails added an optional `(.:format)`. A single segment like `a.b.c` cannot fill `:id`. A trailing `*path` captures `a.b` and sets `format` to `c`. |
| `rails-no-format` | The Rails route has no optional extension, as with `format: false`. A dot still prevents a match on a regular `:id`, while `*path` keeps the whole value. |
| `go` | A wildcard such as `{id}` keeps `a.b.c` as a single value through Rails and back. |

An endpoint can restrict one or more whole parameters to ASCII digits with
`constraints: { band: /\d+/, id: /[0-9]+/ }`. The report lists their names
in `digits`. Both routers check the encoded path, so leading zeros survive
and a percent-encoded digit does not match. Other regular expressions,
constraints on a missing segment and numeric constraints on resources need
review. A literal prefix such as `~:id` is supported on an unconstrained
parameter. The prefix is required and is excluded from its value.

A literal Rails constraint such as `constraints: { format: :json }` on a
route or scope sets `extension` to `json` if the suffix is optional.
For `/bins/:id`, both `/bins/7` and `/bins/7.json` match. A different
suffix such as `.xml` lets the next route try. The constraint does not
set a default. A trailing wildcard can absorb a nonmatching suffix.
Use one string or symbol containing ASCII letters, digits or underscores.
Shifter flags request-level constraints, including a format constraint
on a route without a suffix, for review.

The router splits off the extension before decoding path values, so `a%2Eb.xml`
can yield `id` = `a.b` and `format` = `xml`. The route only supplies the value.
The handler chooses the response type. For example, a generated `head :ok`
response may use a different `Content-Type` if Rails selects it from an
extension or the `Accept` header. Reports without `path_style` preserve the
old behavior. Regenerate from the original source to use the new rules.

Run the [request tests](../internal/routes/router/formats_test.go) with synthetic data.

```sh
go test -count=1 -run '^TestPathStyles$' ./internal/routes/router
```

## Return a constant Rack response

A GET route can point to a lambda with one required parameter. Its only
statement must be a literal Rack response, for example
`->(_) { [200, { "content-type" => "application/json" }, ["[]"]] }`.
Use a status between 200 and 599 except 204, 205 and 304. The only header
must be `content-type` with one of `application/json`,
`text/plain; charset=utf-8` or `text/html; charset=utf-8`. The body is
an array of fixed UTF-8 strings. Shifter joins them without parsing JSON.
It never evaluates the lambda. The router records a target such as
`rack:0`. Use [app](applications.md) or [project](projects.md) for the reply.

With `scope format: false, constraints: { token: %r{[^/]+} }`, a single
`:token` segment can include dots. The route uses the same `go` path style
as a Go wildcard. The parser recognizes that literal spelling only. It
does not run source regular expressions or combine this rule with a
different kind of capture.

```sh
go test ./internal/app -run '^TestConstantRackRoundTrip$' -count=1
```

Expect `ok`. The [round trip](../internal/app/rack_test.go) compares
seven requests across Rails, Go and the restored Rails application.
It includes HEAD requests and path values with dots.

## Redirect a Rails GET route

A route can send a visitor to a new path without calling a controller.
For example, Shifter records these destinations as `redirect:301:/latest`
and `redirect:307:/pages/:slug`.

```ruby
get "old", to: redirect("/latest")
get "read/:slug", to: redirect(status: 307) { |p, r| "#{r.script_name}/pages/#{p[:slug]}" }
```

The router alone only records the target. [app](applications.md) and
[project](projects.md) generate the response as `rails_redirect` when
`Gemfile.lock` pins the same [supported Rails versions](../internal/app/railsinput/health.go)
as the health check. We tested Rails 8.1.4.1 with the default UTF-8 charset.
Other or missing versions leave the route unimplemented because older
versions can return an HTML body. Set
`SHIFTER_ORIGIN` to the trusted public origin of the original request, for
example `https://example.invalid`, on both generated servers. Use a single
HTTP(S) origin with no trailing slash, base path or default port. The
servers ignore forwarding headers and the incoming host when redirecting.
A missing origin or an unsupported value gives 501 without a Location.

For GET and HEAD, the Location uses the configured origin and the new
path, dropping the incoming query. The body is empty. Status defaults
to 301. Numeric 302, 303, 307 and 308 are also accepted. Use one or more
fixed segments with ASCII letters, digits, `_`, `-` or `~`. The block form
above can append one captured segment with the same character set after
decoding. For other values the generated handlers return 501.
This assumes root deployment, standard Rails routing and no pending flash
changes. Custom middleware, controller redirects and other blocks are out
of scope.

### Redirect a collection without reading a member ID

A collection can have a fixed path even when individual records use a
custom ID constraint. For example, this GET does not need a ticket number.

```ruby
resources :tickets, only: :show, constraints: { id: TicketRules::NUMBER, format: /text|rss/ } do
  collection do
    get "window", to: redirect("/entrance")
  end
end
```

Shifter records one route with `extensions: ["text", "rss"]`. GET and
HEAD match `/tickets/window`, `/tickets/window.text` and `/tickets/window.rss`.
Other suffixes, including `.RSS`, fall through to the next route. Review
`issues` for the parent and each omitted sibling. Use `--partial` only
after checking for conflicts and access controls.

The reader looks for the first declaration in a single `collection`
block under `resources`. It requires a fixed GET and destination, a
constant reference for the ID constraint and no path parameters except
the optional format. The format list must contain 2 to 16 distinct words,
each with up to 64 ASCII letters, digits or underscores. It reads these
words without evaluating the constant or the source regexp. A competing
route, a dynamic sibling or another constraint can prevent extraction.
Only an outer `scope` with a fixed path or format settings is supported.
Shifter skips shallow nesting, custom path names and member actions that
could match the same path, including `get :show, on: :member`.
If an escaped path or destination contains invalid UTF-8, Shifter reports
the declaration and continues with the next route.

```sh
go test -count=1 ./internal/app -run '^TestCollectionRedirectRoundTrip$'
```

Expect `ok`. The [synthetic test](../internal/app/collection_redirect_test.go)
tries 16 GET and HEAD requests with two different ID rules. It compares
the original Rails responses with Go and restored Rails, including the
fallback route, status, Location and body.

## Connect Go handlers

Add `router.go` as a separate package. Pass a resolver to `shifted.Bind`.
Here `handlers` is a `map[string]http.Handler` that includes authentication.
Read the path value with `r.PathValue("n")`.

```go
router, err := shifted.Bind(func(r shifted.Route) (http.Handler, error) {
    return handlers[r.Target], nil
})
```

Check the error at startup. Dispatch follows Rails declaration order and gives
explicit HEAD routes priority over GET.

## Connect Rails handlers

Review the generated `config/routes.rb` before adding it to the destination.
Set the resolver before loading routes. Here `handlers` maps handler names
to Rack apps that include authentication.

```ruby
Rails.application.config.x.shifted_resolver = lambda do |route|
  handlers.fetch(route.fetch("target"))
end
```

For anonymous functions or repeated names, use the file, line, method and
path to identify the handler. The Rack environment stores path values in
`action_dispatch.request.path_parameters`.

## Find registrations in a Go function that returns a router

Shifter follows a call such as `build()` or `s.build()` when `main` ends
with `http.ListenAndServe(addr, build())`. It also follows a direct call
in the `Handler` field of a new `http.Server` when the next and final
statement calls that server's `ListenAndServe()`. Either call to
`ListenAndServe` can appear inside `log.Fatal`. Other server fields are
limited to the address, read, write and idle timeouts, and header limits.
Specify these values without function calls.

The function or method must take no arguments, create a fresh router with
`mux := http.NewServeMux()`, call only `mux.Handle` or `mux.HandleFunc`
to register handlers and return `mux` as `http.Handler` or `*http.ServeMux`.
The router cannot escape through a handler or another argument.

If another call passes a separate router from the same function to a helper,
Shifter lists the server's registrations once and flags the other call for
review. The [application converter](applications.md) checks each handler
separately. It can translate a direct handler while leaving one that uses
unknown middleware unimplemented. Review all issues before using partial output.

## Go startup and root paths

A top-level `if err != nil { panic(err) }` in `main` can abort startup before
registration. For a single entry point with no preceding registrations,
deferred calls or goroutines, the reader lists the routes reached on
successful startup. It does not translate the initialization or error path.
Early returns, shadowed functions and guards after registration still need
review.

For a package-level `http.Handle` or `http.HandleFunc` pattern like
`GET /{piece...}`, the Rails route accepts `/` and supplies an empty string
for the capture. The report marks this with `empty_tail: true`. This rule
does not apply to custom routers or a wildcard below a fixed path.

## Supported routes

- For Rails, Shifter parses `config/routes.rb` with Prism and expands literal
  declarations with an isolated Action Dispatch router. Supported declarations
  include standard `resources`, `resource`, `namespace`, `scope`, `member` and
  `collection`. Custom inflections, API-only settings, named URL helpers, mount
  points and general regular expression constraints are outside this support.
  The reader recognizes numeric parameters, the whole-segment form above and the limited
  [collection format list](#redirect-a-collection-without-reading-a-member-id).
- For Go, Shifter reads `HandleFunc` and `Handle` in one package under the
  current build settings. It follows direct registration calls, constant string
  concatenation and loops over fixed slices. It assumes routers defined in
  the package match in registration order. External dependencies and dynamic
  calls are not followed.
- Fixed segments can contain ASCII letters, digits, periods, hyphens,
  underscores and tildes. Variables occupy a whole segment except for the
  prefixes supported by Rails declarations and `--table`. Trailing slashes, other empty wildcard matches,
  encoding, 405 responses and path normalization may differ.
- Some declarations may be missing from the report entirely. Check actual
  startup registrations, conflicts with existing routes, access controls and
  handler behavior separately. See [public evaluation scope in Japanese](../EVALUATIONS.md).
