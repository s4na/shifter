# Read existing SQLite records in another language

**English** · [日本語](records.ja.md) · [Guides](README.md)

`records` turns a Rails schema into Go structs and primary key lookups.
From SQLite table definitions, including those used in Go apps, it generates
Active Record models. Translation does not open the database or execute
the input SQL or Ruby.

Supply the schema as a regular file. Symbolic links are rejected.

## Try a small table

Follow the [setup guide](development.md). Parsing a Rails schema requires Go
and Ruby’s Prism. SQLite definitions also require Active Record. The scanner
skips tables whose columns conflict with names reserved by the installed
version, such as `save`. Tests of the generated models use sqlite3.

```sh
out=$(mktemp -d)
cat > "$out/schema.rb" <<'RUBY'
ActiveRecord::Schema.define do
  create_table "trays" do |t|
    t.string "label", null: false
    t.integer "capacity"
  end
end
RUBY
echo 'CREATE TABLE trays (id INTEGER PRIMARY KEY, label TEXT NOT NULL, capacity INTEGER);' > "$out/schema.sql"
go run ./cmd/shifter records to-go "$out/schema.rb" "$out/records"
go run ./cmd/shifter records to-rails "$out/schema.sql" "$out/models"
go build -o "$out/records.a" "$out/records/records.go"
ruby -c "$out/models/shifted_records.rb"
go test -count=1 ./internal/records
```

Each direction produces source for one table and a `records.json` report.
For an existing app, pass a schema file describing the final database state.
Omit the destination to inspect tables, primary keys, columns, types, nullability
and issues as JSON. For Rails, `defaults` lists the names of explicitly
declared columns with a `default:` option. Shifter does not read the value
into the report or run expressions to compute it.
Unsupported declarations stop generation. After review,
`records --partial to-go` or `records --partial to-rails` can generate a subset.
Keep both inputs and outputs private.

## Look up a key in Go

The generated `records.FindTrays(ctx, db, 12)` returns a `records.TraysRow`
and an error. Pass a `*sql.DB`, `*sql.Conn` or `*sql.Tx` from your SQLite driver.
The key is bound through a placeholder. Missing rows produce `sql.ErrNoRows`.

Nullable columns use pointers. Dates and timestamps use stored strings.
JSON and binary UUIDs use byte slices. Custom type conversions stay in the
source application.

## Look up a key in Rails

Load the generated file and call `ShiftedRecords::TraysRow.find(12)` on the
existing connection. The model sets the table and primary key explicitly and
disables single-table inheritance.

Loaded records return true from `readonly?`. **Use a read-only database
connection.** Class methods can still perform bulk updates. Match the SQLite
connection’s `journal_mode` to the existing file.

## Limits

The caller controls authorization and tenant filtering in both directions.
Associations, default scopes, callbacks, migrations, writes and data transfer
are outside the generated code. Composite keys, missing primary keys, virtual
tables and unknown column types are unsupported. Only SQLite is supported.
See [public evaluation scope in Japanese](../EVALUATIONS.md).
