# Read Rails associations in Go

**English** · [日本語](associations.ja.md) · [Guides](README.md)

`shifter associations to-go` reads `app/models` and `db/schema.rb`. It maps
a saved row’s key to a SQLite query for related rows. It neither loads your
application nor connects to a database.

## Try a bookshelf

Follow the [setup guide](development.md). Run these commands from the
repository root. The first invocation prints a report. Expect two associations,
`Shelf#books` and `Book#shelf`. The second writes `associations.go` and
`associations.json` to a fresh directory.

```sh
out=$(mktemp -d)
mkdir -p "$out/api/db" "$out/api/app/models"
cat > "$out/api/db/schema.rb" <<'RUBY'
ActiveRecord::Schema.define do
  create_table "shelves" do |t|
    t.string "code"
  end
  create_table "books" do |t|
    t.integer "shelf_id"
    t.boolean "listed"
    t.string "title"
  end
end
RUBY
cat > "$out/api/app/models/library.rb" <<'RUBY'
class Shelf < ActiveRecord::Base
  has_many :books, -> { where(listed: true).order(title: :asc) }
end

class Book < ActiveRecord::Base
  belongs_to :shelf, optional: true
end
RUBY
go run ./cmd/shifter associations to-go "$out/api"
go run ./cmd/shifter associations to-go "$out/api" "$out/reads"
go build "$out/reads/associations.go"
go test -count=1 ./internal/associations
```

Check the report before generating code. It includes the source location,
`owner_table`, `owner_key`, `target_table`, `target_key`, `key_type` and SQL.
`omitted` lists options outside the read, such as `dependent` or `touch`.
Schema issues and unsupported associations normally stop generation. After
review, use `associations --partial to-go` to generate only supported reads.
Keep the report and generated code private.

## Read related rows

Use a read-only SQLite connection and check access to the owner and related
rows in your application. Choose the association in code. Pass the persisted
`owner_key` value from an authorized row. For `Shelf#books` this is the shelf’s
`id`. The query also checks `listed` and sorts by title.

```go
rows, err := associations.Lookup(ctx, db, "Shelf#books", int64(7))
if err != nil {
    return err
}
defer rows.Close()
for rows.Next() {
    var id, shelfID int64
    var listed bool
    var title sql.NullString
    if err := rows.Scan(&id, &shelfID, &listed, &title); err != nil {
        return err
    }
    // Use the selected book here.
}
return rows.Err()
```

`Lookup` accepts a `*sql.DB`, `*sql.Conn` or `*sql.Tx`. It returns `*sql.Rows`
in the database's column order. For `Book#shelf` pass the book’s `shelf_id`.
A nil key yields no rows. Use signed integers, strings or byte slices for
integer, text or binary keys respectively. The adapter expects UUIDs as bytes.
Use your database driver to read and convert stored values.

## Supported declarations

- `belongs_to` and `has_one` read at most one row. `has_many` can read several.
  Shifter checks keys against the [schema](records.md). It supports literal
  `class_name`, `foreign_key` and `primary_key` options and can infer a key from
  a direct inverse `belongs_to`. Use standard Rails inflections.
- Use a direct declaration in a model inheriting from `ActiveRecord::Base`
  or an abstract `ApplicationRecord`. An `ActiveSupport::Concern` with a
  literal `included` block can be resolved for a single known owner.
- A parameterless lambda can chain `where` or `where.not` with a literal
  hash, `order` with symbols or a direction hash and a positive `limit`.
  Without an order, SQLite can choose any matching row.
- Polymorphic links, join tables, `through`, dynamic conditions, detected
  default scopes and incompatible keys are unsupported. Shifter cannot see
  every change made by initializers, gems or runtime method definitions.
- The generated code reads stored columns. It does not reproduce model
  instances, callbacks, association caches, custom serialization, authorization,
  tenant filters outside the declaration, validations or writes. Check those
  separately before using the results. See the [evaluation scope](../EVALUATIONS.md).
