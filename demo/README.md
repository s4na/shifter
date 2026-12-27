# Try the lamp demo

**English** · [日本語](README.ja.md) · [Guides](../docs/README.md)

Can Go and Rails find the same lamps in a hall? Start from either app.
Shifter generates the other app, including HTTP handlers, then converts it
back. All three versions must give the expected answers.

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
ruby demo/full.rb
```

Expect `6 GET cases and SQLite rows passed at all 3 stages`. The script exits **0** and
removes the temporary source, SQLite files and responses. There is no
server to stop.

[Inspect the six requests and compare stored rows with Equivalence](../docs/demo.md).
