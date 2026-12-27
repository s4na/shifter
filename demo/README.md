# Try the lamp demo

**English** · [日本語](README.ja.md) · [Guides](../docs/README.md)

Can Go and Rails find the same lamps in a hall? This demo moves routes,
records and queries in both directions. The destination HTTP handlers
are handwritten. To generate the handlers too, see [application translation](../docs/applications.md).

## Prepare

Follow the [setup guide](../docs/development.md). Use cgo and a C compiler.
If the SQLite driver for the [demo module](go/go.mod) is missing, download
it from the repository root.

```sh
(cd demo/go && go mod download github.com/mattn/go-sqlite3)
```

## Run the checks

Run the demo from the repository root. It works offline after setup and
does not start a server.

```sh
ruby demo/check.rb
```

Expect `6 GET cases passed in each direction`. The script exits **0** and
removes the temporary source, SQLite files and responses. There is no
server to stop.

[Inspect the six requests and compare stored rows with Equivalence](../docs/demo.md).
