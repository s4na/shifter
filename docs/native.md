# Compile a Rails API to Go

**English** · [日本語](native.ja.md) · [Guides](README.md)

Use `native to-go` for an API whose actions fit the subset below. Shifter
reads the routes and Ruby files under `app/` as text. It emits Go functions
for the methods and binds every route. The server needs neither Ruby nor
a running copy of the original application. If a declaration cannot be
translated, the command exits with status 1 before writing the project.
Use [project](projects.md) to inspect partial coverage.

## Try five routes

Set up [Go, Ruby, Rails and a C compiler](development.md). Run this example
from the repository root. The download step fetches the pinned SQLite driver
if needed. The tests run offline using a temporary database and loopback
services. Keep the output directory outside the source tree.

```sh
out=$(mktemp -d)
go run ./cmd/shifter native to-go testdata/native "$out/api"
cat "$out/api/shifter-native.json"
(cd "$out/api" && GOWORK=off go mod download github.com/mattn/go-sqlite3)
go test -run '^TestNativeAPI$' ./internal/native
```

Expect `{"format":"shifter-native-v1","target":"to-go","routes":5}` and
a passing test. The test generates a fresh copy. It checks the same 13
cases in Rails and Go, including refused writes and rollback. Two more
Go requests exercise a cache miss and a hit after a denied connection.
Read `actions.go` for the translated functions and `shifted/routes.json`
for the routes. An existing output directory is refused.

To try just the clock, start the generated server in this shell.

```sh
(cd "$out/api" && GOWORK=off GOPROXY=off go run .)
```

In another shell, run the following command. Expect `{"hour":2}`. Stop
the server with Ctrl+C.

```sh
curl -fsS 'http://127.0.0.1:8080/clock?minute=125'
```

## Review before running

Use a trusted fixture, a clean environment and disposable data. Generated
code contains source literals and can read environment variables. Never
publish it or give it production credentials. Generation does not connect
to any services. At runtime the server binds to `127.0.0.1:8080` unless
`SHIFTER_ADDR` is set.

- Set `SHIFTER_DSN` only for a test database with an existing schema.
  Supplying a writable connection enables writes. SQLite is the default.
  Use `_txlock=immediate` for write transactions. For MySQL, build with
  `-tags mysql` and set `SHIFTER_DRIVER=mysql`. The build may download the
  pinned driver and its dependency. No schema or data is migrated.
- Redis and plain HTTP calls require an explicit comma-separated list of
  allowed `host:port` pairs in `SHIFTER_NETWORK`. Use isolated test hosts.
  Supply the translated application's URL variables separately. Redis
  supports GET and SETEX. HTTP supports POST with no redirect following.
  This list does not control database connections.
- Inspect the router, inherited filters, error paths, SQL and response
  bodies. Test denial, repeated updates, stored values and service failures.
  Generation and a successful build cannot prove equivalent behavior.

## Scope

The compiler accepts static routes, constant Rack replies and public
zero-argument actions derived from `ActionController::API`. It supports
a subset of before filters and skips, rescue handlers, JSON and plain
responses, flat query and path values, request headers and bounded body
reads. Use explicit reads for JSON bodies. Dynamic receiver types are
checked at request time. An unhandled failure or missing reply returns
500. Earlier effects outside a transaction can persist.

Models support simple primary keys, direct associations, one join,
ascending order on one field, selected reads and aggregates, transactions,
updates, inserts, upserts with explicit update columns and scoped deletes.
Insert methods do not return rows. Integers are signed 64-bit. Patterns
use Go's regular expression syntax. Request bodies and service responses
are limited to 8 MiB per read.

Review all behavior outside that subset separately. The compiler does
not translate boot configuration, middleware, initializers, sessions,
views, background jobs, migrations or deployment settings. Custom
inflections, nested parameters, automatic JSON parameter parsing, malformed
URLs, framework errors and database-specific coercions can differ.
