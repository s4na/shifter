# Compile a Rails API to Go

**English** · [日本語](native.ja.md) · [Guides](README.md)

Use `native to-go` for the HTTP actions described below. Shifter reads the
routes, Ruby source and selected HTML templates as text. It emits Go functions
for the methods and binds every route. The server needs neither Ruby nor
a running copy of the original application. If a declaration cannot be
translated, the command exits with status 1 before writing the project.
Use [project](projects.md) to inspect partial coverage.

For original Rails input, put `--production` after `native` to [select production routes](routes.md#select-production-routes).

## Find blockers before writing files

After [setup](development.md), try a dry run from the repository root.

```sh
go run ./cmd/shifter native --audit to-go testdata/native
```

Expect JSON with `result` set to `generated`, five routes and exit 0.
Shifter attempts the normal conversion in memory. A failed conversion gives
`blocked` and exit 1. Add `--production` after `--audit` for production routes
or use `--audit to-rails` with a Go package. Keep the report private.

For Rails, the HTTP server can still leave out jobs, mailers, channels and
connections. `framework.skipped` lists classes by ancestry, including base
classes with no methods. Each entry gives the kind, file number, position
and number of directly declared methods. `framework.complete` is false when
a class is unindexed or parsing or inheritance errors leave the list incomplete. A missing list
is also inconclusive. This check covers Ruby classes under `app/`. It cannot
account for jobs defined by gems or runtime configuration.

To fail on any such exclusion, use this stricter check.

```sh
go run ./cmd/shifter native --audit --reject-skipped to-go testdata/native
```

Expect five routes, an empty list, `complete` set to true and exit 0.
Place `--production` after `--reject-skipped` if needed. The flag requires
an audit and [also works with Go input](native-rails.md#check-functions-without-routes).
For Rails, a skipped class or an incomplete list gives exit
1 even when `result` is `generated`. That field describes HTTP generation.
A complete, empty list cannot establish whole application coverage.

On failure Shifter checks independent declarations where possible.
`problems` gives the stage and reason. Source positions, when present, count
files in sorted order, lines and byte columns from one. Files are Ruby files
under `app/` or the selected Go package files. Route numbers also start at one.
`blocked_routes` marks direct failures. `unchecked_routes` lists
registrations that still need a complete check. A broken prerequisite
can hide other failures.

For Rails, `methods_checked` counts method bodies inspected in the second pass.
A problem lists directly affected route numbers in `routes`. It can also list
`candidate_routes` that depend on a class or might call a failing method.
Shifter follows calls with an implicit receiver or literal `self`, including
inherited methods. It skips blocks, lambdas and calls on other objects.
When an include cannot be resolved, Shifter still checks the controller's own
action signature, visibility and browser response requirements. A candidate
alone cannot establish a direct failure or show that the call runs.

For Go, `methods_checked` counts distinct local functions, methods and
standalone closures found directly in registration expressions, including
wrappers. With `--all-functions`, this count also includes the other named
functions and methods checked in the entry package. A method problem lists
the affected registrations in `routes` only for direct references.
One registration can have several problems. A shared failure at the same
position appears once. The check cannot follow every captured variable,
helper or startup dependency. When server generation fails, even a handler
with no direct failure stays in `unchecked_routes`.
A successful dry run says nothing about builds, tests or behavior.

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
  pinned driver and its dependency. Existing databases and stored rows are never migrated.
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
reads. Use either raw body reads or the JSON parameters below. Dynamic receiver types are
checked at request time. An unhandled failure or missing reply returns
500. Earlier effects outside a transaction can persist.

For controllers derived from `ActionController::Base`, install Action Pack.
Shifter checks method names against that framework. Use only GET and HEAD.
Every route to the same action must meet this rule. The compiler cannot
reproduce request forgery protection and rejects other verbs. GET can
still have side effects. Review callbacks and database operations.

- End every branch with a supported `render` or `head`, or leave the action
  empty or composed of assignments for implicit HTML rendering. Define the
  action even if it is empty. Rescue handlers need explicit responses.
- Use one `app/views/<controller>/<action>.html.erb` per implicit action.
  Competing formats, variants and locales stop generation. Use no layout,
  or a single static `app/views/layouts/application.html.erb` with exactly
  one `<%= yield %>` and an ancestor named `ApplicationController`.
- Use HTML text, escaped output such as `<%= @label %>`, `if`, `unless`,
  `else` and `each do |item|` on arrays or relations. Read one loaded
  column with `item.label`. Output values may be strings, symbols, integers,
  booleans or nil. Unsupported values and missing columns fail at runtime.
- A view can use `<%= render "cards/label" %>` to include static HTML from
  `app/views/cards/_label.html.erb`. Use a quoted path with a directory and
  no extension. Each part starts with a lowercase ASCII letter and can
  contain lowercase letters, digits and underscores. Use one UTF-8 file
  with no ERB tags. A competing template, extra arguments, overrides in
  view helpers or a redefinition of Action View can prevent generation.
  Keep view state such as `@view_renderer` out of controller assignments.
  General helpers, raw output and arbitrary Ruby expressions are unsupported.
- Request HTML with format `html`, an empty Accept header, `*/*` or
  `text/html`. A browser list containing `*/*` also selects HTML. Format
  parameters follow path, query, then unread JSON body precedence.
  Implicit views return 406 for other formats or unsupported Accept values
  without a format. An explicit `head` keeps its status when the media type
  cannot be inferred. Full negotiation, session handling, browser security
  headers and framework middleware are outside this translation.

An API controller can use `include` with named modules that start with
`extend ActiveSupport::Concern`. Shifter translates instance methods and
one optional `included` block with supported `before_action`,
`skip_before_action` and `rescue_from` calls. Dependencies run first.
Separate `include` calls keep their order. In `include A, B`, B runs first.
A concern already included by a parent or another dependency runs only
once. Generation stops for dynamic includes, cycles, conflicting methods,
class methods, constants declared inside a concern or concerns that no
API controller includes.

Plain Ruby classes can declare `attr_reader`, `attr_writer` and `attr_accessor`.
Use one or more literal strings or symbols. Names must start with a lowercase
ASCII letter or underscore and contain only ASCII letters, digits and
underscores. Public and private attributes can be inherited. A private
accessor accepts a bare call or literal `self`. Shifter rejects protected
attributes, duplicate methods in a class, conflicting thread accessors,
overridden declaration hooks and attributes on framework classes or modules.

Methods can mix positional and keyword parameters. Shifter distinguishes
a final positional hash from named arguments and evaluates defaults only
for missing values. Use explicit names. It rejects repeated parameter
names, variable argument lists and keyword expansion in application calls.
It also rejects custom exception constructors. Method-level `rescue` clauses
run in order until one matches. A bare clause catches `StandardError`.
Exception bindings, explicit `begin`, `retry`, `else` and `ensure` are outside
this subset.

A block can use positional parameters, numbered parameters like `_1` and
`_2`, or implicit `it` when the installed Ruby and Prism recognize it
(Ruby 3.4 or later). A block with several parameters can unpack one value
through `to_ary`. Multiple assignment supports local and instance variables,
nested groups and a final rest target.

For `case`, use conditions without a subject, or match a subject against
nil, booleans, integer, string, symbol and regular expression literals or
built-in scalar and collection classes. Conditions run left to right and
stop at the first match. Regular expressions use Go syntax with line anchors,
case folding for `/i` and a dot that matches newlines for `/m`. Escapes,
Unicode folding and unsupported constructs can still differ from Ruby.

Arrays support `select`, `reject`, `filter_map`, `flat_map`, `each_with_index`,
`all?`, `none?` and `to_h`. Use an explicit block for indexed iteration.
The two predicates also work without a block, and `to_h` accepts an array
of pairs. Keys can be nil, booleans, integers, strings or symbols.
Enumerator results and pattern arguments to predicates are unsupported.

Use `||=` and `&&=` with a local variable, an instance variable or a single
index such as `items[key]`. The receiver and index are each evaluated once.
The right side runs only when the left side is false or nil for `||=`, or
truthy for `&&=`. An array write can fill gaps with nil up to a new length
of 524,288. Larger extensions stop the request outside Ruby rescue.
A negative index before the start raises `IndexError` on a write.
Multiple indices, splats and writes to request parameters are unsupported.

For arrays, `items[index]` returns a single value and `items[start, length]`
returns a shallow copy. Negative starts count from the end. A slice that
starts at the end is empty. A start outside the array or a negative length
returns `nil`. The same rules apply to `slice` with integer arguments.

Models support simple primary keys, direct associations, one join,
ascending order on one field, selected reads and aggregates, transactions,
updates, inserts, upserts with explicit update columns and scoped deletes.
`insert` and `upsert` do not return rows. Integers are signed 64-bit. Patterns
use Go's regular expression syntax. Request bodies and service responses
are limited to 8 MiB per read.

On insert, the adapter fills standard creation and update timestamps
(`created_at`, `created_on`, `updated_at`, `updated_on`) unless supplied.
An `update!` or a conflicting upsert that changes stored values also
sets update timestamps. Use UTC on the database and the connection.
The adapter reads dates and times as strings. It does not implement
Rails time arithmetic or custom timestamp settings. A table with
`id: false` and a regular `id` column stops schema generation.

Review all behavior outside that subset separately. The compiler does
not translate boot configuration, middleware, initializers, sessions,
other views, background jobs, migrations or deployment settings. Custom
inflections, nested form fields, parameter wrapping, malformed
URLs, framework errors and database-specific coercions can differ.

## Translate just the schema

Run this even if the controllers cannot be translated. Shifter reads
`db/schema.rb` and the optional [inflection rules](routes.md#select-production-routes).
It writes only `schema.sql` to a new directory. A missing or unsupported
schema exits with status 1. No SQL runs.

```sh
out=$(mktemp -d)
go run ./cmd/shifter schema to-sqlite testdata/native-schema "$out/db"
```

Expect exit 0 and two table definitions in `$out/db/schema.sql`.
Use literal `ActiveRecord::Schema` declarations with no version or with
8.0 through 8.2. For FTS5 virtual tables use simple column names and at
most one final `tokenize=porter` option. Use an FTS5-enabled SQLite build.
For the generated Go app add `-tags sqlite_fts5` to both initialization
and server builds, including `go run`.

SQLite models can read and write ordinary JSON columns with scalar, array
and object values. Check for duplicate keys and malformed JSON. Avoid
whole-valued floats at the top level because SQLite can store them as
integers. JSON columns cannot be used as keys, automatic timestamps,
predicates, join columns, grouping or sort keys. MySQL JSON is unsupported.

## Create a disposable SQLite database

If `db/schema.rb` exists, Shifter also translates the supported schema
into `schema.sql` and embeds it in the Go program. Review the file first.
Unsupported declarations or constraints stop generation. The following
example uses a new, private directory. The download step can fetch the
SQLite driver. Use SQLite 3.33 or later with foreign keys enabled.

```sh
out=$(mktemp -d)
go run ./cmd/shifter native to-go testdata/native-schema "$out/api"
(cd "$out/api" && GOWORK=off go mod download github.com/mattn/go-sqlite3)
(cd "$out/api" && GOWORK=off GOPROXY=off go run . init-sqlite bins.db)
go test -run '^TestNativeSchema$' ./internal/native
```

Initialization exits with status 0 and leaves an empty database with
two tables. The test checks a separate copy for uniqueness, a foreign
key, a default and repeated requests. Use a private directory on a file
system that supports hard links.
Shifter publishes the closed database only if the path is new. It
refuses existing files, symbolic links and SQLite companion files
(`-wal`, `-shm`, `-journal`). To start the API in the same shell, run the
following command and stop it with Ctrl+C.

```sh
(cd "$out/api" && SHIFTER_DSN='file:bins.db?mode=rw&_foreign_keys=on&_txlock=immediate' GOWORK=off GOPROXY=off go run .)
```

This path supports a subset of literal table, column, index and foreign
key declarations. It never drops tables or copies existing rows, Rails
migration history or a live database. Writes to a database created this
way are real. A SQLite connection for an application with a generated
schema must have foreign keys enabled. SQL type support does not extend
the set of values supported by the model adapters.

A direct model can inherit through a simple abstract record base that
declares `primary_abstract_class` or `self.abstract_class = true`.
A namespace can wrap classes in several files. Unreferenced job, mailer
and channel classes in supported forms can coexist with the API.
Shifter checks their declarations but does not generate these services.
References to them from API code stop generation.

## Check a JSON write API

The example accepts a JSON object with a `stamp` key. The controller
uses `params.require(:stamp).permit(:shade)` to select a scalar value.
A request cannot set the primary key or the copy count through this
filter. Missing or empty required objects raise
`ActionController::ParameterMissing`. Use literal string or symbol keys.
The request must include the root key. Parameter wrapping, array values,
nested permit rules and combining raw reads with body parameters are
unsupported. Path parameters take priority over query values, which
take priority over the JSON body.

`create!` returns the inserted record with its generated key and defaults.
`destroy!` targets a single loaded record. Both require one integer primary
key matching the model. Rendering a record directly exposes its columns.
Use `slice` to select public fields. Custom record serialization is
unsupported. Use SQLite 3.35 or newer for `RETURNING`. Callbacks,
custom setters and model validations are outside this subset. Set a fixed
table or key with a literal assignment to `self.table_name` or
`self.primary_key`. Overrides of these methods stop conversion because the
generated SQL uses the registered table and key directly.

```sh
out=$(mktemp -d)
go run ./cmd/shifter native to-go testdata/native-crud "$out/api"
(cd "$out/api" && GOWORK=off go mod download github.com/mattn/go-sqlite3)
go test -run '^TestNativeCRUD$' ./internal/native
```

The test runs the same 13 requests against Rails and the generated Go
server. It checks the status, response body and all stored rows after
each request, including rejected fields and a repeated delete.
