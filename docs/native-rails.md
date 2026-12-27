# Compile a Go HTTP API to Rails

**English** · [日本語](native-rails.ja.md) · [Guides](README.md)

Use `native to-rails` to turn a Go HTTP handler factory into a Rails API.
Shifter parses Go files without installing their modules or starting the
application. It writes Ruby methods and closures, route declarations, a
Rack entry point and runtime adapters. The result runs without Go.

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

Use a single Go package selected by the host build context. The compiler
expects literal method and path registrations on one ServeMux, with no
conditional registration, ambiguous patterns or startup mutations. A
zero-argument factory can return the mux directly. A wrapper can return
a handler closure. A simple main can register handlers and pass its mux
to ListenAndServe. A separate main must finish with a direct call to
ListenAndServe, optionally inside log.Fatal. Server aliases, context
callbacks and multiple database fields on the receiver are unsupported.
Unverified handoffs and unsupported declarations fail with status 1.
Use a new output directory outside the source.

Check `config/routes.rb`, `lib/actions.rb` and `routes.json`. At runtime
the generated program checks the order and names of all registrations
before dispatch. Each request gets fresh state. Test the effects of
authentication, early returns, database commits and service failures.
An unsupported runtime operation can return 500. Earlier writes outside
a transaction may persist. Successful generation does not prove that
the original program or the output is correct.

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
