# Move SQLite writes from Go to Rails

**English** · [日本語](mutations.ja.md) · [Guides](README.md)

`shifter mutations to-rails` finds `Exec` and `ExecContext` in a single Go package.
Omit the destination to print a JSON report with supported statements and issues.
The converter does not start the app, connect to a database or execute SQL.

The generated Ruby code requires `allow_write: true` on every call and open
transactions in both Active Record and SQLite. Review the SQL and argument
order first. Test with synthetic data on a separate SQLite database.

## Inspect the input

Follow the [setup guide](development.md), then run this from the repository root.

```sh
out=$(mktemp -d)
mkdir "$out/storage"
cat > "$out/storage/write.go" <<'GO'
package storage

import "database/sql"

func Rename(tx *sql.Tx, label string, bin, id int64) (sql.Result, error) {
    const sql = "UPDATE trays SET label = ? WHERE bin = ? AND id = ?"
    return tx.Exec(sql, label, bin, id)
}
GO
go run ./cmd/shifter mutations to-rails "$out/storage"
```

Expect one entry named `Rename` under `mutations`. Its `args` are `label`,
`bin` and `id` in that order. Names come from the Go function, with suffixes
such as `_2` for duplicates. Recheck each name against its file, line and SQL
after regeneration. Keep both reports and output private. They may contain
application names and literal values from SQL.

Issues normally block generation. After reviewing them, you can use
`mutations --partial to-rails` for just the supported statements. Supply any
missing steps required by the original operation before calling the adapter.

## Check rollback

Specify a new directory. It will contain the report in `mutations.json`
and the adapter in `shifted_mutations.rb`.

```sh
go run ./cmd/shifter mutations to-rails "$out/storage" "$out/rails"
ruby -c "$out/rails/shifted_mutations.rb"
ruby -r "$out/rails/shifted_mutations.rb" - <<'RUBY'
ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: ":memory:")
db = ActiveRecord::Base.connection
db.execute("CREATE TABLE trays (id INTEGER PRIMARY KEY, bin INTEGER, label TEXT)")
db.execute("INSERT INTO trays VALUES (1, 2, 'ink')")
db.transaction do
  count = ShiftedMutations.apply("Rename", "paper", 2, 1, allow_write: true)
  raise "unexpected count" unless count == 1
  raise "update failed" unless db.select_value("SELECT label FROM trays") == "paper"
  raise ActiveRecord::Rollback
end
raise "rollback failed" unless db.select_value("SELECT label FROM trays") == "ink"
puts "rollback OK"
RUBY
go test -count=1 ./internal/mutations
go test -count=1 -run '^TestMutationConversion$' ./cmd/shifter
```

`apply` returns the SQLite change count. A predicate can match multiple rows
and need not contain a primary key. Check the count and raise an exception to
roll back the entire transaction if it differs from what you expect. Handle
database exceptions outside the transaction.

## Supported statements

- The scanner reads Go files for the current build, excluding tests. It uses
  method names and cannot establish the receiver type, execution path or
  behavior of a custom wrapper.
- Use a single SQL statement known from package constants. Table and column
  names must be unquoted letters, digits or underscores, with no leading
  digit. Some reserved words are excluded.
- `INSERT INTO` requires an explicit column list and one row of `VALUES`.
  `UPDATE` accepts assignments of the form `column = value`. Values may be
  anonymous `?` parameters, nonnegative decimal integers, single-quoted
  strings or `NULL`. Each statement requires at least one `?`.
- `UPDATE` and `DELETE FROM` require at least one `column = ?` in `WHERE`.
  Combine conditions with `AND`. Additional comparisons can use `=`, `<`,
  `<=`, `>` and `>=`.
- Dynamic SQL, argument expansion, named or numbered parameters, comments,
  multiple statements, subqueries, functions, `OR` and `RETURNING` are unsupported.

## What the caller must provide

- Restrict access to the database file and its directory. Set `allow_write`
  in the caller. Never let the request select the statement or grant permission.
- Supply authentication, authorization, tenant checks, computed values,
  transaction boundaries, ordering, exception handling and jobs. SQL runs on
  the Active Record connection and bypasses model validations and callbacks.
  Review database constraints, triggers and cascading deletes.
- Pass the original values in `args` order, including constants and computed
  expressions. Omit the `ExecContext` context. Use signed 64-bit integers, finite
  floats, booleans, UTF-8 or US-ASCII strings, binary strings with `.b` or `nil`.
- The adapter does not return `LastInsertId` or the changed records.
  See the [evaluation scope](../EVALUATIONS.md).
