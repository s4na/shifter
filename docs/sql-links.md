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
func (s *Store) Label(ctx context.Context, id int64) (string, error) {
    var title string
    err := s.db.QueryRowContext(ctx, "SELECT title FROM samples WHERE id = ?", id).Scan(&title)
    return title, err
}
GO
cat > "$out/web/web.go" <<'GO'
package web
import (
    "fmt"
    "net/http"
    "example.invalid/desk/inventory"
)
type server struct{ db *inventory.Store }
func preview(next func(http.ResponseWriter, *http.Request, int64)) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        if r.Header.Get("X-Preview") != "yes" { w.WriteHeader(403); return }
        next(w, r, 4)
    }
}
func (s server) show(w http.ResponseWriter, r *http.Request, id int64) {
    title, err := s.db.Label(r.Context(), id)
    if err != nil { http.NotFound(w, r); return }
    fmt.Fprint(w, title)
}
func (s server) install(m *http.ServeMux) {
    m.HandleFunc("GET /sample", preview(s.show))
}
GO
go run ./cmd/shifter project --partial --sql-root "$out/inventory" to-rails "$out/web" "$out/api"
ruby - "$out/api" <<'RUBY'
require File.expand_path("parts.rb", ARGV.fetch(0))
ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: ":memory:")
db = ActiveRecord::Base.connection
db.execute("CREATE TABLE samples(id INTEGER PRIMARY KEY, title TEXT)")
binding = ["GET", "/sample", "preview(s.show)"]
key = "web.go:15:5"
hooks = {
  "web.go:20:33" => lambda do |env, state, inner|
    next [403, {}, []] unless env["HTTP_X_PREVIEW"] == "yes"
    state[:id] = 4
    inner.call
  end,
  key => ShiftedReads.hook(binding, key) do |env, state, lookup|
    lookup.call(state.fetch(:id))
  end,
  "web.go:17:5" => lambda do |env, state|
    [200, {"content-type" => "text/plain; charset=utf-8"}, [state.fetch(key).fetch("title")]]
  end
}
env = {"REQUEST_METHOD" => "GET", "HTTP_X_PREVIEW" => "yes"}
app = ShiftedFlows.bind(binding, hooks)
p [ShiftedFlows.bind(binding).call(env).first,
   app.call(env.except("HTTP_X_PREVIEW")).first, app.call(env).first]
db.execute("INSERT INTO samples VALUES(4, 'Sky')")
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
- `reads` lists the helpers counted by `converted`. A route may have
  several. `issues` flags cases such as deeper calls or missing statements.
  Check the original source for other behavior, including aliasing,
  deferred work, authorization, updates and transactions.

Matching requires the same local Go module, a plain unquoted module
path in `go.mod` and an exact import. Shifter does not load dependencies,
resolve build tags, follow arbitrary calls or prove that a call runs.
A missing link does not show that the handler has no database effects.
Named route tables are excluded.

## Connect a reviewed read

A helper requires a direct assignment of a value and an error, with a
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
