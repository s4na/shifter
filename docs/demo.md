# Compare lamp responses and stored rows

**English** · [日本語](demo.ja.md) · [Guides](README.md)

[Run the demo](../demo/README.md) first. Each direction uses a handwritten
source and two generated apps. The [application converter](applications.md)
generates the handlers too. Each stage reads its own copy of the test data.
The demo checks the status, Content-Type, parsed JSON and ordered SQLite rows.

## What the six requests check

| GET path | Expected result |
| --- | --- |
| `/halls/east/lamps` | IDs 1 and 3 in order, with zero and null watts |
| `/halls/west/lamps` | Only ID 2 |
| `/halls/empty/lamps` | An empty array |
| `/lamps/2` | A 40-watt lamp |
| `/lamps/3` | A lamp with null watts |
| `/lamps/9` | Status 404 with `{"error":"missing"}` |

## Compare every pair of stages

For all demos with `--equiv`, use [Equivalence](https://github.com/s4na/equivalence/blob/main/docs/runtime.md)
with support for field pointers in `equiv traces --requirements`.
The requirements come from the test plan. Every response requires a
status and body, plus a media type in the full server and write demos.
Framework exception pages in the Rails write demo require only a status.
The write demos also require a SQLite observation after every request.

```sh
ruby demo/full.rb --equiv
```

For each direction the demo compares all three pairs. Expect six HTTP
matches and one SQLite match in each comparison. The demo then omits the
same evidence on both sides in three ways. It drops the SQLite observation,
the whole HTTP observation, then only the body of one HTTP response.
Each of these checks should return `unknown` (exit **2**). The demo itself
exits **0** when every result is as expected.

## Test individual layers and deliberate differences

`ruby demo/check.rb` connects the generated routes, records and queries with
handwritten handlers. It uses a shared SQLite fixture per direction.

Run this command from the repository root.

```sh
ruby demo/check.rb --equiv
```

The script sends 12 HTTP status and JSON results to `equiv traces`.
For each direction it also reads the stored rows through a separate
connection after checking Rails and again after checking Go. The first
comparison exits **0** and the two expected differences each exit **1**.
The demo itself exits **0** when all three results agree with this table.

| Test database | HTTP differences | SQLite differences |
| --- | ---: | ---: |
| Original rows | 0 / 12 | 0 / 2 |
| Add a lamp outside all requested halls and IDs | 0 / 12 | 1 / 2 |
| Also add the missing ID 9 | 1 / 12 | 1 / 2 |

After each insert, the script repeats requests only on the destination Rails
app. The last `GET /lamps/9` changes from 404 to 200. The comparison covers
the observed HTTP responses and rows. It cannot show the SQL executed or
changes rolled back in between.

## Connect the generated code

| Direction | List | Detail | Handwritten handlers |
| --- | --- | --- | --- |
| Rails → Go | `queries.Run` from the [scope](../demo/rails/app/models/lamp.rb) | `records.FindLamps` from the [schema](../demo/rails/db/schema.rb) | [Go](../demo/go/port_test.go) passes handlers to `shifted.Bind` |
| Go → Rails | `ShiftedQueries.fetch` from a [SELECT](../demo/go/app.go) | `ShiftedRecords::LampsRow` from the [table definition](../demo/go/schema.sql) | [Rails](../demo/port.rb) registers handlers with `shifted_resolver` |

The [test script](../demo/check.rb) creates one SQLite file per source schema.
The original and destination open that file read-only. Rails uses Rack and Go
uses `httptest`. The script checks status and JSON against handwritten
expectations and against the other implementation.

The demo uses numeric IDs. It does not test malformed URLs, authentication,
writes or schema changes.
