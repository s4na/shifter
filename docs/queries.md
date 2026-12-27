# Translate a SQLite query

**English** · [日本語](queries.ja.md) · [Guides](README.md)

`queries` translates one read operation at a time. Rails scopes become Go
code using `database/sql`. Constant SELECT statements in Go become Ruby code
that uses an Active Record connection. Conversion runs neither the app nor
the SQL.

## Inspect the queries

Follow the [setup guide](development.md). Supply the Rails root containing
`app/models` or the Go package directory containing the SQL calls.

```sh
out=$(mktemp -d)
mkdir -p "$out/shop/app/models" "$out/storage"
cat > "$out/shop/app/models/shelf.rb" <<'RUBY'
class Shelf < ActiveRecord::Base
  scope :available, ->(area) { where(area: area).order(:id) }
end
RUBY
cat > "$out/storage/find.go" <<'GO'
package storage
import "database/sql"
func Lookup(db *sql.DB, id int64) (string, error) {
    var area string
    err := db.QueryRow("SELECT area FROM shelves WHERE id = ?", id).Scan(&area)
    return area, err
}
GO
go run ./cmd/shifter queries to-go "$out/shop"
go run ./cmd/shifter queries to-rails "$out/storage"
```

Each example reports one query. Entries in `queries` include an identifier
based on the function or scope, source file and line, SQL, argument names in
binding order and whether the call returns a single row. Keep the report
private. It can reveal SQL constants and business names.

Entries in `issues` stop generation. If only the supported subset is useful,
review the report before using an option such as `queries --partial to-go`.

## Use the generated queries

```sh
go run ./cmd/shifter queries to-go "$out/shop" "$out/queries"
go run ./cmd/shifter queries to-rails "$out/storage" "$out/rails"
go build -o "$out/queries.a" "$out/queries/queries.go"
ruby -c "$out/rails/shifted_queries.rb"
go test -count=1 ./internal/queries
```

The caller supplies authentication, tenant restrictions, extra conditions,
transaction boundaries, argument calculations and post-processing. Review
the original conditions and output on trusted inputs. Test with a restricted
read-only SQLite connection. Fix the query name in application code so
requests cannot choose arbitrary queries.

- In Go, call `queries.Run(ctx, db, "shelf_available", map[string]any{"area": "west"})`.
  Pass a `*sql.DB` or `*sql.Tx`. The result is `*sql.Rows` and an error. Use
  non-null scalar values matching their stored representations. Repeated
  references to a parameter bind its value again. Verify column order and
  types when scanning. Check `rows.Err()` and `rows.Close()` after reading.
- In Ruby, load `shifted_queries.rb` and call `ShiftedQueries.fetch("Lookup", 12)`.
  For `QueryRow`, an outer SELECT with `LIMIT 1` returns the first row’s values
  as an array, or `nil` when absent. `Query` returns an array of rows. Supply
  the values in Go call order, including results of expressions and constants.
  Multiple queries in a function receive numbered identifiers.

## Rails query support

- Use top-level models with standard English table inflections. Each model
  must directly inherit `ActiveRecord::Base` or an abstract `ApplicationRecord`
  that directly inherits it. The scanner skips models whose parent cannot be
  verified in `app/models`, or whose model or parent restricts columns with
  settings such as `ignored_columns` or `only_columns`.
- Scopes can chain simple `where`, `where.not` and `order` calls in a lambda.
- For integer, string and Boolean literals in hash conditions, the column type
  must match `db/schema.rb`. Implicit coercion to a different type is unsupported.
  Hash conditions on columns using `normalizes` in the model or its parent are
  skipped. Sorting alone can use the stored values.
- Associations, joins, dynamic conditions, custom conversions, array expansion
  and implicit filters are unsupported. Modules or settings may add conditions
  the scanner cannot see.

## Go query support

The scanner looks for `Query`, `QueryRow` and their `Context` variants by name.
It resolves package constants and accepts one SELECT with anonymous `?`
placeholders. It excludes dynamic SQL, argument slice expansion, multiple
statements, comments and unsupported functions. It does not establish SQL
validity, receiver type or whether execution reaches a call.

See [the queries evaluated in public apps, in Japanese](../EVALUATIONS.md).
