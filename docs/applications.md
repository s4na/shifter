# Generate a Go or Rails HTTP server

**English** · [日本語](applications.ja.md) · [Guides](README.md)

`shifter app` matches routes to actions, models and the schema. For each route
it can follow end to end, it generates the handler, including SQL execution and
the response. Conversion does not start the source app or connect to a database.

Use [editable projects](projects.md) to export libraries with the server.

For original Rails input, put `--production` after `app` to [select production routes](routes.md#select-production-routes).

## Generate a Go server from Rails

Follow the [setup guide](development.md). Building the SQLite server requires
cgo and a C compiler. Go fetches the SQLite driver on the first build if it
is missing. Run the following commands from the repository root.

```sh
out=$(mktemp -d)
go build -o "$out/shifter" ./cmd/shifter
"$out/shifter" app to-go demo/rails
"$out/shifter" app to-go demo/rails "$out/server"
ruby -rsqlite3 -e '
  db = SQLite3::Database.new(ARGV.fetch(0))
  db.execute_batch(File.read("demo/go/schema.sql"))
  db.execute("INSERT INTO lamps VALUES (?, ?, ?)", [1, "east", 60])
' "$out/sample.db"
(cd "$out/server" && SHIFTER_DB="$out/sample.db" PORT=3000 go run .)
```

Wait for `127.0.0.1:3000`. In a second terminal, request the list, one record
and a missing record. Expect statuses **200**, **200** and **404** in that order.

```sh
curl -i http://127.0.0.1:3000/halls/east/lamps
curl -i http://127.0.0.1:3000/lamps/1
curl -i http://127.0.0.1:3000/lamps/2
```

Stop the server with Ctrl+C in the first terminal.

The generated Go module includes `main.go` and `shifted/router.go`.
It opens the existing SQLite file read-only and listens on the loopback address.
For tests, pass a read-only connection to `Handler(db)` directly.
Apps without database queries do not require `SHIFTER_DB`.

## Inspect coverage

Omit the destination to print a JSON report. `routes` lists detected routes,
`endpoints` lists the ones with translated handlers, and `issues` records
unsupported behavior. Use a new directory for generation. It will include the
same report in `shifter.json`. Keep the output local. SQL and responses can
contain sensitive data.

- Shifter follows GET routes in `config/routes.rb` to `app/controllers`
  (or `controller.rb` for small examples). Supported responses include
  `render plain:`, static `render json:` and `head`.
- With `db/schema.rb` and `app/models`, supported tables can use `all`,
  `where` with hashes or simple comparisons, `where.not`, `order`, `limit`,
  `offset`, simple scopes, `first`, `take` and `find_by`. Path values become
  SQL parameters. Responses can include records as JSON, column selection with
  `only` or `except`, and a static 404 branch for a missing record.
- A single applicable `before_action` may load records in a private method.
  See the [write demo](../demo/writes/app/controllers/bulbs_controller.rb).
  Use a named method without parameters on the same controller. Restrict
  it with literal `only` or `except` action names. Assign the query to one
  instance variable and use it in the action. A GET loader can return a
  fixed JSON object with status 404 using `unless @record`. Update and
  delete loaders must use `find` on the captured primary key. Creation
  does not accept an active loader.
- Authorization, other active callbacks, custom serialization, arbitrary inheritance or
  DSLs and other views fall outside this translation. Issues stop generation
  by default. `app --partial to-go` implements recognized endpoints and
  returns 501 for known routes with unsupported handlers. It cannot protect
  routes the scanner missed.
- The sample accepts `/lamps/1.json` with `id` set to `1` and `format` to
  `json`. See [dots and extensions](routes.md#check-dots-and-extensions).
  A generated `head` response can have a different `Content-Type` when
  Rails chooses the type from the extension or `Accept` header.
  Invalid paths, application settings, middleware and database error details
  can also differ.
  Review the generated files and check responses and access controls on isolated
  test data before use.

## Look up one record and return a JSON 404

A GET action can call `find` with a path parameter on a model whose primary
key is an integer named `id`. For example, a matching row gives a JSON object
with its label and status 200. If the record is missing, the action returns
the fixed JSON object below with status 404.

```ruby
def show
  item = Item.find(params[:id])
  render json: item, only: :label
rescue ActiveRecord::RecordNotFound
  render json: { error: "missing" }, status: :not_found
end
```

Use a local variable, an instance variable for that record, or put the call
directly in `render json:`. Column selection with `only` or `except` is optional.
The rescue can cover the whole method or a single explicit `begin` block. It
must catch only `ActiveRecord::RecordNotFound` and render a fixed JSON object.
Additional effects, a loader callback, a rescue variable, other exception
handlers, `else`, `ensure` and an implicit error response are unsupported.

## List records under a parent

A Rails GET can check for a parent, return a fixed JSON object with status
404 if absent and list children through a plain `has_many` otherwise.
An existing parent with no matching children returns an empty array.
See the [two actions](../demo/related/app/controllers/books_controller.rb).
One checks the parent in the action. The other uses a private loader.

```sh
ruby demo/full.rb --related
```

Expect `9 GET cases and SQLite rows passed at all 3 stages`. The test
includes an orphan, a parent without children, a missing ID and filters.
Add `--equiv` to compare all stage pairs with Equivalence.

Use `find_by(id: params[:shelf_id])` with a captured integer key and a
literal association name. The child class can declare the matching
`belongs_to`. Keep conventional table and foreign key names. The first
argument binds the parent lookup and the returned ID binds the child
query. The two reads are separate. Shifter does not add a transaction.
Check concurrent updates separately. Association options, custom scopes
on these models, indirect joins and writes through the relationship are
outside this support.

## Read records through a Jbuilder template

For an `ActionController::Base` action, assign the relation to one instance
variable and call `render formats: [:json], layout: false`. Use a list or a
single record with a static 404 branch. See the
[example controller](../demo/view_app/app/controllers/lamps_controller.rb).

Shifter can follow a single unambiguous `.json.jbuilder` view with direct
attribute reads. It supports `json.extract!`, renamed keys, `json.array!`
blocks and a single level of partials. The generated server selects the
required columns and writes their JSON keys. Use default Jbuilder settings.
Helpers, computed fields, caching, competing templates, implicit rendering
and custom lookup paths are outside this contract. For more shapes, see the
[standalone renderer](views.md).

```sh
ruby demo/full.rb --views
```

The demo adds the controller and templates to a temporary copy of the Rails
example. Six GETs check status, media type, JSON and database contents in
Rails, Go and Rails again. The tests check parsed JSON, including a renamed
field and a missing record. They do not check key order or whitespace.
Append `--equiv` for the [trace checks](demo.md).

With [Equivalence](https://github.com/s4na/equivalence) on your path, check
the source of each JSON field and reproduce the generated handlers. The
example uses the conventional Rails directory layout. Use trusted local
executables for these checks.

```sh
work=$(mktemp -d)
mkdir "$work/input"
cp -R demo/rails/. "$work/input/"
cp -R demo/view_app/. "$work/input/"
go build -o "$work/shifter" ./cmd/shifter
equiv trace-rails --root "$work/input" \
  --endpoint 'GET /halls/:hall/lamps' --endpoint 'GET /lamps/:id' \
  --json "$work/paths.json"
"$work/shifter" app to-go "$work/input" "$work/go"
equiv inspect-shifter --root "$work/go" --source "$work/input" \
  --shifter "$work/shifter" --ruby "$(ruby -rrbconfig -e 'print RbConfig.ruby')" \
  --json "$work/bindings.json"
```

Expect `traced` for both endpoints and `candidates 2` for the generated
Go app. Look for `power` coming from `watts` in `paths.json` and
`reproduced_from_source` set to `true` in `bindings.json`. These are static
checks. Run the demo above to compare responses and stored rows.

## Check the standard Rails health action

Shifter reports a fixed GET route to `rails/health#show` as `rails_health`.
It accepts an optional extension or `format: false`. The only supported
route default is `format` set to `html` or `json`. The action comes from
Rails, so Shifter checks `Gemfile.lock` for matching `railties` and
`actionpack` versions. The test uses Rails 8.1.4.1 from RubyGems. The reader also
accepts two [Rails 8.2.0.alpha revisions](../internal/app/railsinput/health.go)
checked by source inspection only. Earlier 8.1 versions can send different
`Vary` headers.

Use Rails 8.1.4.1 and run this test from the repository root.

```sh
go test -count=1 -run '^TestRailsHealthRoundTrip$' ./internal/app
```

Expect `ok`. The test fixes the clock and compares the status, body,
`Content-Type` and `Vary` of 14 requests in a synthetic Rails app, the
generated Go server and the restored Rails app. It also checks five requests
that Go rejects with **501**.

- Send GET or HEAD without a body. The extension takes priority over the
  route default, then a single `format` query value, then `Accept`.
  An absent `Accept`, `*/*` or `text/html` selects a green HTML page.
  `application/json` selects JSON with `status` set to `up` and a UTC
  timestamp to the second. HEAD omits the body. `Accept: text/plain`
  gives **406** with the standard error response.
- During negotiation Go returns **501** for mixed or weighted media types
  and requests with `X-Requested-With`. It also rejects unsupported formats.
  The restored app calls Rails directly and can respond differently.
- This assumes a running app with standard settings. Shifter checks Ruby
  files under `app`, `config` and `lib`, plus `Gemfile` and `config.ru`,
  for signs of controller, format or time zone changes. Review dynamic
  patches, middleware, authorization and conditional requests separately.
  Go does not reproduce boot failures or the Rails **500** response on
  exceptions. This action checks neither the database nor other services.

## Create, update and delete records

The [write demo](../demo/writes/app/controllers/bulbs_controller.rb) has six
routes. Set up the [SQLite driver](../demo/README.md) and run the following
commands from the project root.

```sh
go run ./cmd/shifter app to-go demo/writes
ruby demo/changes.rb
```

Both generated servers reject writes with **503** by default. The demo
checks this before enabling writes against disposable databases. It runs
22 successive requests in the source Rails app, the generated Go server
and the restored Rails API. A separate connection reads the stored rows
after every request, including failures caused by a duplicate label or a
missing parameter. For framework exceptions only the status and rows are
compared. All other cases also check Content-Type and the parsed JSON
or empty body. With [Equivalence](demo.md#compare-every-pair-of-stages)
you can compare all three pairs with mandatory HTTP and SQLite observations.

```sh
ruby demo/changes.rb --equiv
```

Review the generated code, schema, constraints and access controls first.
To enable writes, set `SHIFTER_WRITE=1` in the server environment and point
`SHIFTER_DB` at an existing isolated copy. When embedding in Go, use
`HandlerWithWrites(db)` with SQLite foreign keys enabled. `Handler(db)`
always rejects writes. The generated server runs one transaction per write.

- Use an API controller and a plain model with an integer primary key
  named `id`. Supported calls are `create!`, `find(params[:id])` followed
  by `update!`, and `destroy!` or `destroy`. Return the record as JSON
  or use `head :no_content`. Deletion supports only the empty response.
- Send a JSON object with an explicit root, at most 1 MiB and no query
  string. Use [Strong Parameters](parameters.md) with `require` and
  `permit` or `expect`, inline or in a private method. Permit only scalar
  columns and exclude the primary key. Send values matching the column
  types. Implicit casts, automatic wrapping, malformed payloads, default
  values and error bodies may differ.
- For required text, use `validates :label, presence: true` on the model.
  Create with `new` followed by `if record.save`, or find by id and use
  `if record.update(attributes)`. Render the record with 201 on creation
  or 200 on update. In the else branch render that record's `errors` as
  JSON with 422. The report lists these columns in `write.required_strings`.
  On update, the server checks omitted fields against the stored row in
  the same transaction. An absent row produces 404 before a parameter
  error for a well-formed JSON object. A blank value leaves the row unchanged.
  The demo covers null, empty, omitted and whitespace-only values.
  Use the standard English messages and no defaults on required fields
  for creation. Custom messages and conditional validators are unsupported.
- Other model validations, automatic timestamps, callbacks, optimistic locking,
  scoped lookups, tenant checks and transactions spanning multiple writes
  are unsupported. Check triggers and cascading deletes separately.

## Generate a Rails API from Go

Use the same sample database and shell as above. This example runs Rackup
with Puma. Bundler downloads any missing gems.

```sh
"$out/shifter" app to-rails demo/go
"$out/shifter" app to-rails demo/go "$out/api"
(cd "$out/api" && bundle install && SHIFTER_DB="$out/sample.db" bundle exec rackup -s puma -o 127.0.0.1 -p 3000)
```

Stop the Go server before starting Rails. Try the same three requests and
stop Rails with Ctrl+C. Each action in `app/controllers/shifted_controller.rb`
opens SQLite read-only and binds the captured path values.

- Shifter looks for direct registrations with `net/http` in one package.
  It handles fixed text, empty responses, JSON, single records and lists
  read with `database/sql`, and simple JSON response helpers. A zero-byte
  write keeps the supplied media type. Without one, both generated servers
  leave it unset. A 204 or 304 with an explicit `Content-Type` needs manual
  review because Rack does not allow the header on these responses.
- It matches the order of `Scan` destinations to JSON tags. Supported fields
  include strings, 64-bit integers, booleans, floating-point numbers and
  pointers to these types. SQLite values must have compatible types. Type
  conversion edge cases, custom serialization, JSON key order and other
  database drivers may behave differently.
- When `main` sets up logging, reads settings with `os.Getenv` or parses
  templates before a direct `http.ListenAndServe(address, nil)`, partial
  conversion can still bind independent named functions passed to
  `http.HandleFunc`. Review startup separately. The report keeps an
  initialization issue even if all handlers are translated. A handler
  built from a template or other captured state stays unimplemented.
- Middleware, unknown calls, and additional headers are unsupported.
  Use `app --partial to-rails` to request a partial translation. Review
  external wrappers and initialization in other packages separately.

## Return a Go struct as JSON

Pass a fully initialized anonymous struct to `json.NewEncoder(w).Encode`.
Use exported fields with constant strings, integers or booleans. One string
field may call `time.Now().UTC().Format(time.RFC3339)`. Both generated
servers read the clock on each request. The report lists fields in declaration
order under `json_object` and marks the clock with `utc: true`.

Use simple JSON names made of ASCII letters, digits, underscores, periods
and hyphens. Skipping a field with `-`, duplicate names, tag options,
embedded fields and named struct types need manual review. Request handling
before the response, including custom format negotiation, must still be
supported for the whole handler to be translated.

With the [development environment](development.md), run the
[example](../internal/app/json_object_test.go) from the repository root.

```sh
go test -count=1 -run '^TestGoJSONObjectRoundTrip$' ./internal/app
```

Expect `ok`. The test holds the clock fixed and compares the status,
media type and exact body for two requests in Go, Rails and restored Go.

## Register the same local Go handler on several routes

Use `:=` to assign a function literal to a local variable. You can pass
that variable directly to `HandleFunc` for one or more routes. Each
pattern needs an HTTP method. Shifter checks the whole handler just as
it would for an inline function.

Keep the variable local to the registration function. Reassigning it,
making an alias, taking its address or passing it to a wrapper leaves
the registrations in that function for manual review.

Run the [example](../internal/app/local_handler_test.go) from the repository root.

```sh
go test -count=1 -run '^TestLocalHandlerRoundTrip$' ./internal/app
```

Expect a passing test. It compares four requests across Go, Rails and
the restored Go server, including two routes that share one handler.

## Calculate a JSON reply from a path value

Run the [meter example](../internal/app/calculation_test.go) with the
[development tools](development.md). It sends 13 requests in process.

```sh
go test ./internal/app -run '^TestArithmeticRoundTrip$' -count=1
```

Expect `ok`. The test compares the status, headers and body returned by Go,
the generated Rails API and the restored Go server. The examples include
a range error and a comparison after signed overflow.

For a GET handler, parse a single `r.PathValue` with `strconv.ParseInt`
in base 10 and check its error immediately. Supply a width of 8, 16, 32 or
64 bits. On failure, send an error or a status and return. On success,
encode a map with string keys and integer or boolean results. Each field
must use the parsed value. A helper may take that value as its only
`int64` argument and return one expression.

- Use addition, subtraction, multiplication and at most one final comparison.
  Each operation wraps at 64 bits, including in Ruby.
- Use up to 32 keys made of ASCII letters, digits, dots, underscores and
  hyphens. Each expression can use up to 63 operands and operators combined.
- Changing the input width or an operator changes the [Equivalence report](https://github.com/s4na/equivalence/blob/main/docs/shifter.md).
  A plan comparison alone cannot establish matching responses.

## Check numeric path values before a Go query

Try this [Go handler](../internal/app/testdata/typed/app.go). It checks
two numbers and binds them in the opposite order. The test uses a
temporary SQLite file and sends requests to Rails without a listener.

```sh
go run ./cmd/shifter app to-rails internal/app/testdata/typed
go test -count=1 -run '^TestGoPathChecksRunBeforeTheQuery$' ./internal/app
```

Expect one endpoint, no issues and a passing test. In the report,
`path_checks` lists the guards in request order. The `args` list follows
SQL bind order, with `go_int64` for the checked numbers. The sample
returns 400 for an invalid area and 422 for an invalid ID. The first
failure stops the request before the query runs.

- Start the handler with one or more declarations like
  `id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)`.
  Check each named segment once. Each declaration needs an immediate
  `if err != nil` with a fixed `http.Error`, `http.NotFound` or error
  status and a return.
- Use each number in the single-record or list query that follows.
  You can also pass the original path string in another SQL position.
  Other bases, ignored errors, custom checks and intervening operations
  require manual review. For partial projects, see [path readers](path-inputs.md).
- Compare the status, media type and body. Rails can add default headers
  such as `X-Content-Type-Options: nosniff` to JSON responses.

## Try SQLite writes from Go

After [preparing the demo](../demo/README.md), run this example from the
repository root. The [source API](../demo/go/commands/app.go) has six
handlers. The demo uses fresh databases and opens no network listener.

```sh
go run ./cmd/shifter app to-rails demo/go/commands
ruby demo/commands.rb
```

Expect six endpoints and no issues. The demo sends 25 requests to each
of the original Go API, the generated Rails app and the restored Go server.
It compares status, media type, body and committed rows after every request.
With Equivalence on your path, compare all three pairs as well.

```sh
ruby demo/commands.rb --equiv
```

- Both generated servers reject writes with **503** by default. For an
  isolated copy of the database, set `SHIFTER_DB` and `SHIFTER_WRITE=1`.
  When embedding the restored Go router, use `HandlerWithWrites(db)`
  with foreign keys enabled. Keep access checks outside the router.
- Use a direct POST, PUT, PATCH or DELETE registration. One `*sql.DB` call
  to `Exec` or `ExecContext(r.Context(), ...)` binds path values (`r.PathValue`) and JSON fields
  to a [supported statement](mutations.md). SQLite commits the single
  statement. Rails uses the Rack handlers in `config/commands.rb`.
- Check `err != nil`, send a constant `http.Error`, `http.NotFound` or
  error status, and return. A `RowsAffected()` check may handle zero rows
  separately. Without that check, even a missing row can be a success.
  End with a 2xx `WriteHeader` call.
- For a JSON body, declare a zero-value struct with `var`. Decode it using
  `json.NewDecoder(r.Body)` and check the error in an `if` initializer.
  A local decoder may call `DisallowUnknownFields()`. Return on error before
  writing. Use exported `string`, `bool`, `int` or `int64` fields, or pointers
  to them, on a 64-bit system. Missing or null fields use the zero value
  or SQL NULL for pointers. Simple JSON tags and `omitempty` are supported.
  There is no support for custom decoders, nested fields or validation hooks.
- Send one UTF-8 JSON object of at most 1 MiB with distinct keys. Generated
  servers reject larger bodies and additional values even when the original
  decoder accepts them. Ruby uses the json gem (3.3.2 or later in 3.x).
  Duplicate keys, malformed input, deeply nested unknown fields and
  middleware that reads the request body can give different results.
- Generated IDs, additional effects and explicit transactions
  are outside this example. Check triggers, foreign keys and concurrency
  against your schema separately. Route matching and escaped paths can
  differ between Go and Rails.

## Translate a generated application back

Use fresh directories and the same version of Shifter for both steps.

```sh
work=$(mktemp -d)
go build -o "$work/shifter" ./cmd/shifter
"$work/shifter" app to-go demo/rails "$work/go"
"$work/shifter" app to-rails "$work/go" "$work/back-in-rails"
"$work/shifter" app to-rails demo/go "$work/rails"
"$work/shifter" app to-go "$work/rails" "$work/back-in-go"
```

Shifter rebuilds the expected files from the versioned `shifter.json` plan
and checks every byte against the generated directory. Added files (including
`Gemfile.lock`), missing files, edits or symlinks stop the return trip. Keep a
clean copy before building or editing. The report and digest check consistency
only. Review the source of the files before running any code. The result is
new code for the supported behavior. Comments, the original file layout and
customizations are outside its scope.

[Run both trips](../demo/README.md) to check all three stages.
