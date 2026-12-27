# Compile a Go HTTP API to Rails

**English** · [日本語](native-rails.ja.md) · [Guides](README.md)

Use `native to-rails` to turn a Go HTTP handler factory into a Rails API.
Shifter parses Go files without installing their modules or starting the
application. It writes Ruby methods and closures, route declarations, a
Rack entry point and runtime adapters. The result runs without Go.

Use [the dry run](native.md#find-blockers-before-writing-files) with
`native --audit to-rails` and the package directory to inspect startup
and registration problems, including the referenced handler declarations,
without creating a Rails project.

## Check functions without routes

By default Shifter starts at the selected HTTP factory and follows static
references. On success, `--audit` reports the counts of named functions
and methods in the entry package under `declarations`. The `skipped` list
locates declarations missing from the generated Ruby registrations. This
can include a separate `main` that hands off to the factory. Each entry gives
the kind, file number, line and byte column, starting at one. File numbers
follow the sorted Go files selected for the host build, excluding tests.

`complete` means that the source list matches the compiler index. Check
`skipped` separately. Put `--reject-skipped` after `--audit` for exit 1 on
either an incomplete list or any omission, even if HTTP generation succeeds.

To include all functions and methods in the selected package, try this
from the repository root after [setup](development.md).

```sh
go run ./cmd/shifter native --audit --reject-skipped --all-functions to-rails testdata/native-go
```

Expect three routes, three functions, two methods, no omissions and exit 0.
For a module, place `--package` and the relative entry path after
`--all-functions`. To write the project, remove `--audit --reject-skipped`
and append a new output directory. The manifest records `all_functions` as
`true`. If an additional function cannot be translated, the command exits
with status 1 before writing the project. The option adds no HTTP routes,
does not convert every imported package and cannot establish runtime behavior.

## Try three routes

Start in the repository root with the [development tools](development.md).
The download command fetches the pinned SQLite driver for the Go fixture
if needed. The generated Rails app uses the sqlite3 gem.

```sh
out=$(mktemp -d)
go run ./cmd/shifter native to-rails testdata/native-go "$out/api"
cat "$out/api/shifter-native.json"
(cd testdata/native-go && GOWORK=off go mod download github.com/mattn/go-sqlite3)
go test -run '^TestNativeRails$' ./internal/gorails
```

Expect `{"format":"shifter-native-v1","target":"to-rails","routes":3}`.
The test generates a separate copy. It sends the same 11 requests to
the Go fixture and the resulting Rails app. It checks status and body,
including a denied request, malformed JSON, integer overflow and a
SQLite read. The following command tries one route without a database.

```sh
(cd "$out/api" && ruby -rrack/mock -r./config/environment -e 'puts Rack::MockRequest.new(Rails.application).get("/squares/8", "HTTP_HOST" => "localhost").body')
```

Expect `{"area":64}`. No server is left running. For a local listener,
review the output and install the generated Gemfile in isolation. With
Rackup and Puma available, run `bundle exec rackup --host 127.0.0.1`
inside the output and stop it with Ctrl+C. Installing gems needs network
access. Keep all inputs and outputs private.

## Check the entry point

By default, use one Go package selected by the host build context. A factory with
no arguments creates one ServeMux and returns it directly. A simple
`main` can also register handlers and pass the mux to `ListenAndServe`.
A separate `main` must end with a direct call to `ListenAndServe`,
optionally inside `log.Fatal`.

- Use constant method and path patterns. The compiler also recognizes
  expressions such as `http.MethodGet + " /paint/{pigment}"`.
- A helper function or method can take the new `*http.ServeMux` as
  its only argument. A factory can also create a struct whose only
  field holds the mux, as in `e := &Easel{mux: http.NewServeMux()}`.
  Methods on that value can register routes on the field and call
  other registration methods without arguments. Return `e.mux`.
- Call each helper once, in order, with no conditions or startup
  mutations. Each helper must contain only registrations or calls to
  other helpers. A handler can pass through nested wrappers if each
  wrapper simply returns a closure, optionally converted with
  `http.HandlerFunc`. Keep captured arguments immutable.

A root wildcard such as `GET /{piece...}` also accepts `/`, with an empty capture.
Ambiguous patterns, custom routers, server aliases, context callbacks
and multiple database fields on the factory receiver are unsupported.
Unverified handoffs and unsupported declarations fail with status 1.
Use a new output directory outside the source.

Check `config/routes.rb`, `lib/actions.rb` and `routes.json`. At runtime
the generated program checks the order and names of all registrations
before dispatch. Each request gets fresh state. Test the effects of
authentication, early returns, database commits and service failures.
An unsupported runtime operation can return 500. Earlier writes outside
a transaction may persist. Successful generation does not prove that
the original program or the output is correct.

## Include helpers from the same module

Use `--package` to select the server relative to a Go module root. Keep
the input unchanged during analysis. Run this example in the repository
root with the development tools installed.

```sh
go run ./cmd/shifter native --audit --package . to-rails testdata/native-go
```

Expect `generated` and three routes. Use `.` at the module root or a clean
relative directory such as `cmd/paint`. To generate the project, remove
`--audit` and append a fresh output directory. Only this mode reads local
helper packages. It never downloads modules or follows replacements.

- Use a plain `go.mod` (up to 1 MiB) with an unquoted module path starting
  with a dotted host and one explicit Go version of 1.22 or later.
  Earlier defaults can change method-based routing. Avoid `godebug`,
  nested modules, symlinks, vendor trees and overlapping requirements.
  Check workspaces and environment overrides separately.
- Call an exported function directly through a package name or alias.
  The function must be self-contained. It may use local variables and
  supported standard functions, but cannot depend on globals, other local
  functions or writes through arguments. The module mode rejects package
  initializers, global variable initializers and embedded assets. Helper
  packages may import only selected standard libraries.
- The reader allows 4,096 entries and 256 Go source candidates totaling
  at most 8 MiB per directory. It considers up to 16 directly imported
  local packages and 256 distinct helper candidates.
- If generation fails, the audit can still check a helper in isolation.
  `helpers_checked` counts distinct helpers checked at direct calls from
  the inspected declarations. With `--all-functions`, this includes helpers
  called only from declarations without a route.
  A failing helper is reported at its call site in the entry
  package. `dependency_issues` counts checks that blocked linking or
  initialization. Multiple files can have issues in the same package.
  An absent field means zero in this diagnostic pass.

## Serve embedded text

A `main` that registers its own handlers may start by configuring
`log/slog` with the default JSON handler on standard error. It may then
parse a single package-level `embed.FS` with `text/template.ParseFS`.
Use the same literal `directory/*` in the embed directive and the call,
then check the returned error with `if err != nil { panic(err) }`.
Other initialization effects are unsupported.

- Use up to 128 regular UTF-8 files totaling at most 1 MiB. Keep them
  directly in one directory. Use ASCII letters, digits, underscores and
  hyphens, with single dots between name components. Links and nested
  directories are rejected.
- Call `ExecuteTemplate` with a literal base filename. Only plain text
  and direct exported string fields such as `{{.Ink}}` on a named struct
  value are supported. Pointers and promoted fields are rejected. Shifter
  parses the template without running it. The generated code contains
  its text. Treat it as private. Text fields have no HTML or shell escaping.
- A wrapper can embed `http.ResponseWriter` directly. The generated code
  delegates writes through the wrapper and stops rendering on a write error.
  For `io.WriteString`, Shifter checks the receiver and signature, including
  local aliases for basic argument and result types. It rejects aliases for
  writer types and other embedded fields in reachable structs
  when it cannot rule out a promoted string writer.
  It derives `RemoteAddr` from Rack's peer address and optional peer port.
  A missing port can change the outcome of `net.SplitHostPort`.
- Use `slog.Info` or `slog.Error` with literal keys and scalar values.
  Use a local `time.Now()` result only as input to `time.Since`. Timestamps
  and elapsed times will vary. For `github.com/distribution/reference`
  v0.6.0 the adapter checks name syntax only. Discard the first result of
  `ParseNormalizedNamed` and compare the error with `nil`. Digest support
  assumes SHA-256, SHA-384 and SHA-512 are available.
- Just before the listener, the port may come from a literal `os.Getenv`
  key with a decimal fallback for an empty value. Rack controls the
  listening address. Configure its port separately.

Run `go test -run '^TestTemplateServer$' ./internal/gorails` to compare
three synthetic requests in Go and Rails. The test checks the response
and structured logs without opening a listening socket.

## Supply test dependencies

The generated server builds the factory receiver from its fields. Supply
each string field in a nonempty environment variable named
`SHIFTER_FIELD_` followed by the exact Go field name. For example,
a field named `baseURL` reads `SHIFTER_FIELD_baseURL`. A missing value
stops request handling. Keep credentials out of the source and logs.

- Use a disposable SQLite file with the schema already in place. Set
  `SHIFTER_DATABASE` to its path. A writable connection allows mutations.
  To test MySQL instead, install the mysql2 gem, set `SHIFTER_DRIVER=mysql`,
  `SHIFTER_DATABASE`, `SHIFTER_DB_HOST`, `SHIFTER_DB_USER`, and optionally
  `SHIFTER_DB_PASSWORD` and `SHIFTER_DB_PORT` (default 3306).
- Supply Redis via `SHIFTER_REDIS_URL`. List each allowed HTTP, Redis
  and MySQL destination as a comma-separated `host:port` pair in
  `SHIFTER_NETWORK`. Use only isolated test services. HTTP redirects
  are not followed. External response bodies are limited to 4 MiB.
- Database and network adapters cover a subset of database/sql,
  Redis GET and SET, and net/http. Check SQL dialects, key constraints,
  deadlines, external call order and retries separately. The compiler
  does not migrate the database, configuration or startup side effects.

## URL and text operations

The generated code supports `net/url` query and path escaping and unescaping.
Only query decoding turns a plus into a space. Test errors against nil or
use `Error()`. Go-specific error types are unsupported. The `strings`
helpers include `Cut`, `TrimLeft`, `ReplaceAll` (up to 8 MiB of output)
and `EqualFold`. The generated folding table depends on the Unicode
version of the Go toolchain used to build Shifter.

## Arrays, integers and redirects

- For fixed arrays, use decimal literal lengths and literal keys. A value
  can have up to 4,096 slots after expanding nested arrays and struct fields,
  with a depth limit of 32. A pointer or slice takes one slot. Assignments
  copy the array, retaining references inside it. Slicing, array conversions,
  array keys in maps and taking `len` or `range` on array pointers are unsupported.
  For a constant array length, `len` and index-only loops skip evaluation
  of the array expression. Nested built-ins with uncertain constant status
  can stop translation.
- `strconv.ParseInt` accepts base 0 (including Go prefixes and separators)
  or 2–36, and widths 1–64 or 0 for 64 bits. Overflow returns the nearest
  limit and an error. Check the error against nil or call `Error()`.
  Unicode versions can affect its text. Inspecting `NumError` fields and
  matching error categories are unsupported. `strconv.FormatInt` accepts
  bases 2–36.
- `http.Redirect` supports 301, 302, 303, 307 and 308 with relative paths,
  absolute paths or lowercase HTTP(S) schemes and simple ASCII hosts.
  The generated server sets the Location header without following it.
  Unsupported values, including network-path references, credentials,
  IPv6 hosts, spaces, control characters, backslashes or malformed percent
  escapes, can fail at runtime with HTTP 500.

## Limits

The generated server reads at most 8 MiB of request data at a time.
Repeated reads of a single `io.LimitReader` share one byte allowance.
The JSON decoder buffers the bounded input at the first `Decode` and
returns one value per call. If a body exceeds `http.MaxBytesReader`'s
limit, decoding fails even when the first value fits. A streaming Go
decoder can return that value before reporting the error.

The compiler handles a subset of Go statements, structs, slices, maps,
closures, multiple returns, deferred calls, JSON tags and package calls.
For supported `for` loops, closures capture a fresh variable on each
iteration when the loop declares it with `:=` (Go 1.22 and later).
Assignments to variables declared outside the loop keep sharing them.
The compiler does not read an older language version from the input module.
The default integer width is 64 bits. Only supported types are checked.
Type assertions, pointer identity, slice aliasing, formatting, duplicate
headers, invalid URLs and error responses can differ. Custom routers,
package initialization, mutable package state, concurrency, WebSockets
and arbitrary middleware are outside this scope. For a partial
translation see [editable projects](projects.md).
