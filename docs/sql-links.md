# Trace Go handlers to SQL operations

**English** · [日本語](sql-links.ja.md) · [Guides](README.md)

When [porting Go branches](flows.md), you can see which database calls
a hook may need. A [project](projects.md) with an explicit `--sql-root`
matches handlers to [queries](queries.md) and [writes](mutations.md).
A small set of reads also has a Ruby helper. You decide where to use it.
Shifter never connects a route or opens a database during inspection.

## Try a read after an access check

From the repository root, use the [development tools](development.md)
and a temporary SQLite database. This test uses a preview header.
Port the actual access rules before connecting a real handler.

```sh
out=$(mktemp -d)
mkdir "$out/web" "$out/inventory"
echo "module example.invalid/desk" > "$out/go.mod"
cat > "$out/inventory/db.go" <<'GO'
package inventory
import (
    "context"
    "database/sql"
)
type Store struct{ db *sql.DB }
func (s *Store) Label(ctx context.Context, area, id int64) (string, error) {
    var title string
    err := s.db.QueryRowContext(ctx, "SELECT title FROM samples WHERE id = ? AND area = ?", id, area).Scan(&title)
    return title, err
}
GO
cat > "$out/web/web.go" <<'GO'
package web
import (
    "fmt"
    "net/http"
    "strconv"
    "example.invalid/desk/inventory"
)
type server struct{ db *inventory.Store }
func preview(next func(http.ResponseWriter, *http.Request, int64)) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        if r.Header.Get("X-Preview") != "yes" { w.WriteHeader(403); return }
        next(w, r, 4)
    }
}
func (s server) show(w http.ResponseWriter, r *http.Request, area int64) {
    id, err := strconv.ParseInt(r.PathValue("slot"), 10, 64)
    if err != nil { http.Error(w, "Invalid", 400); return }
    title, err := s.db.Label(r.Context(), area, id)
    if err != nil { http.NotFound(w, r); return }
    fmt.Fprint(w, title)
}
func (s server) install(m *http.ServeMux) {
    m.HandleFunc("GET /sample/{slot}", preview(s.show))
}
GO
go run ./cmd/shifter project --partial --sql-root "$out/inventory" to-rails "$out/web" "$out/api"
ruby - "$out/api" <<'RUBY'
require File.expand_path("parts.rb", ARGV.fetch(0))
ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: ":memory:")
db = ActiveRecord::Base.connection
db.execute("CREATE TABLE samples(id INTEGER PRIMARY KEY, area INTEGER, title TEXT)")
binding = ["GET", "/sample/:slot", "preview(s.show)"]
key = "web.go:18:5"
supply = {2 => ->(env, state) { state.fetch(:area) }}
hooks = {
  "web.go:23:40" => lambda do |env, state, inner|
    next [403, {}, []] unless env["HTTP_X_PREVIEW"] == "yes"
    state[:area] = 4
    inner.call
  end,
  "web.go:16:5" => ShiftedPaths.hook(binding, "web.go:16:16"),
  key => ShiftedArguments.read(binding, "web.go:18:19", "db.go:9:12", provide: supply) do |env, state, lookup|
    lookup.call
  end,
  "web.go:20:5" => lambda do |env, state|
    [200, {"content-type" => "text/plain; charset=utf-8"}, [state.fetch(key).fetch("title")]]
  end
}
env = {"REQUEST_METHOD" => "GET", "HTTP_X_PREVIEW" => "yes",
       "action_dispatch.request.path_parameters" => {slot: "7"}}
app = ShiftedFlows.bind(binding, hooks)
p [ShiftedFlows.bind(binding).call(env).first,
   app.call(env.except("HTTP_X_PREVIEW")).first, app.call(env).first]
db.execute("INSERT INTO samples VALUES(7, 4, 'Sky')")
p app.call(env).values_at(0, 2)
RUBY
```

Expect zero complete endpoints. The first line from Ruby is
`[501, 403, 404]` for missing hooks, denied access and a missing row.
The next line is `[200, ["Sky"]]` after inserting the row.

## Review the calls

Keep `shifter-project.json` private. Look at `parts.sql_links.report`
when a Go project has branch plans and a separate SQL package.

- `links` pairs each route binding and hook with a part's `layer` and
  `name`. Follow `calls` from the handler to the SQL package, directly
  or through one local helper. Each call gives its location, definition
  and any visible assignment targets. The last definition and `statement`
  are relative to the SQL package. Earlier locations use the HTTP package.
- `inputs` follows SQL bind order. `parameter` starts at 1 in the SQL
  function, including a context argument. Inspect `scope` and `from`
  together. A path is a source reference, never a runtime value.
  A computed or untracked value can appear as `?`.
- `reads` lists scalar reads. `records` lists reads into a struct when
  available. `converted` counts both. A route may have several.
  `issues` flags cases such as deeper calls or missing statements.
  Check the original source for other behavior, including aliasing,
  deferred work, authorization, updates and transactions.

Matching requires the same local Go module, a plain unquoted module
path in `go.mod` and an exact import. Shifter does not load dependencies,
resolve build tags, follow arbitrary calls or prove that a call runs.
A missing link does not show that the handler has no database effects.
Named route tables are excluded.

## Connect a reviewed read

A scalar read requires a direct assignment of a value and an error, with a
nil test on the error. The method must take the request context, pass
each scalar input once to `QueryRowContext`, scan one value and return
it with the error. Inputs and results must be `int64` or UTF-8 strings.
Multi-row queries, writes and methods with extra statements stay manual.

1. Review the exact binding, hook span, query, bind order and result names.
   Never get a key from a request. Port the access checks in the outer hook.
2. Supply a block to `ShiftedReads.hook`. Implement database selection,
   context, cancellation and any wrapper behavior here. A true
   `custom_receiver` means a Go type embeds a database and may override
   its methods. Leave the hook missing until that logic is ready.
3. Return the result of one synchronous `lookup.call` with values in SQL
   order. It calls the named `ShiftedQueries` operation. The hook stores a
   hash in `state[key]` with the value and error under the reported names.
   Review the error branch. A missing row, NULL, type mismatch or database
   query error supplies an error and the scalar's zero value. Go driver
   conversions and exact error types may differ. If the error path has
   a [shared response](flows.md#share-one-error-response), it receives
   this same error. Review the mapping before sharing the response.
4. Test denied access, missing rows, database failures and success before
   [binding the route](flows.md). A missing block, skipped lookup or
   missing connection leaves the request at 501. Bad arguments, repeated
   or late lookups raise an exception. Earlier effects are not rolled back.

## Build SQL arguments from the path

Look for `parts.sql_args.report.plans`. Each plan covers a direct call
to the SQL package. Its `slots` follow SQL order, starting at 1. In the
example above, Go takes the area before the ID. SQL takes the ID first.
The first slot has a `path` pointing to the [path reader](path-inputs.md).
The second needs the area supplied by the access check.

1. Compare the route `binding`, handler `call`, SQL `statement`, operation
   and every argument with the source. Pass the three reviewed keys to
   `ShiftedArguments.prepare`. It returns no function for an unknown key
   or a missing resolver for an inline form or extra path value. Supply
   that resolver as a block with the same arguments as a path reader.
2. For `inline` slots, the function calls the readers in Go argument
   order. Other path slots reuse the value saved by an earlier reader.
   Shifter follows a fresh local declared with `:=` if it sees no
   reassignment or address taken. Review any other calculations, side
   effects or short circuits. Keep the original evaluation order.
3. Call the function with `env`, request `state` and a hash giving
   exactly the remaining SQL positions. Omit the hash when all slots
   have a path. The result is a list of arguments. You still control
   authorization, database selection, the call itself and transactions.

Missing or invalid path values, extra or missing positions and parse
errors raise exceptions before the arguments are returned. If the Go
code intentionally ignores an error, implement that behavior by hand.

## Connect the arguments and the read together

If the plan has `read`, use `ShiftedArguments.read` as in the example
above. One query must match one hook, and the path input types must
match the arguments. Writes are excluded. The result and error follow
the corresponding read hook.

1. Pass the reviewed `binding`, `call` and `statement` and bind the returned
   function under that plan's `hook`. If a local supplies a saved input,
   bind its [path hook](path-inputs.md) at the original position too.
2. In `provide:`, map only SQL positions without a `path` to functions of
   `env` and `state`. Use values established by your access checks. For
   inline form or extra path reads, pass a path resolver Proc as `resolve:`.
   These functions run in Go argument order. Keep them free of side effects.
3. For custom columns, supply `scanners:` as in the record example below.
   Implement database selection and wrapper behavior in the block.
   Call `lookup.call` once with no arguments. It uses the values in SQL order.

A missing required function or block leaves the hook unbound and the
flow returns 501 before starting. Missing path data, failed parses and
type mismatches stop with 501 before the database block. Any earlier
Go branch checking a parse error still runs first.

## Follow a returned row

A link may have a `row` when a method returns a single scanned record
and its error. Inspect `scan` and any local `helper` in the SQL package.
The `columns` list shows the position of each Scan argument. A `field`
means the source passed a direct address such as `&item.Title`.
Other destinations keep their position only.

In the HTTP handler, follow `target` and its later `uses` to the relevant
hooks. A `column` links a field reference to a unique Scan position.
Verify aliases, method calls, NULL handling and driver conversions
before using a value. Only the entries in `records` have a record hook.

## Read a record with a custom column

Try the [sample Go packages](../internal/sqllinks/records_test.go) with
the [Ruby hooks](../internal/sqllinks/record_runtime_test.go) on temporary SQLite.

```sh
go test -count=1 -run '^TestRecordRequiresAReviewedReceiverAndAllScanners$' ./internal/sqllinks
```

Expect a passing test. The example supplies an area after checking access,
reads an ID from the path and converts the second column with a custom
scanner. A missing scanner leaves the flow at 501 before any hook runs.

1. Find the entry in `parts.sql_links.report.records`. Check `binding`,
   `hook`, the query and its caller. Review the access checks, database
   wrapper and failure branch as for a scalar read.
2. Call `ShiftedReads.record(binding, key, scanners: scanners)` with a
   block that calls `lookup` once. Use the hook key from the report.
   Inspect `columns` in Scan order. The hook handles UTF-8 strings and
   signed 64-bit integers directly. The input must already have the
   required type. A Go `int` assumes a 64-bit platform.
3. Supply a hash keyed by the one-based positions marked `custom`.
   These wrap one field address, such as `unit{&item.Level}`. For each
   position, give `:zero` a function that returns a fresh initial value
   and `:scan` a function taking the raw column, including NULL as `nil`.
   Return `[value, nil]` on success or `[value, error]` with a
   `StandardError` on failure. Omit `scanners:` if there are no custom
   columns. Keep the hook unbound until all conversions are ready.
4. In later hooks, use `state.fetch(key).fetch("item").fetch("Label")`
   for the example's label. Replace the result and field names with yours.
   Only scanned fields are present. A failed scan preserves assignments
   through the failing column and leaves later fields at their initial
   values. The error goes to the original branch. Verify exact driver
   conversions and error behavior before connecting the route.
