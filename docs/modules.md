# Check module boundaries

**English** · [日本語](modules.ja.md) · [Guides](README.md)

Run these commands in a Git checkout with the [development tools](development.md).
Keep a local copy of the base branch. No application checkout is needed.

```sh
make report-modules
make lint-modules BASE=origin/main
go run ./cmd/modcheck -json
```

The first command lists modules and all items over the limits. The second
checks for regressions. The last prints the file and function sizes, imports,
callers and cyclic edges as JSON. Use it to compare a refactor before and after.

## Start with one module

Use the exact name from the table. Quote Ruby names that contain angle brackets.

```sh
make report-modules FOCUS=internal/routes
go run ./cmd/modcheck -focus internal/routes -json
```

Read the listed files and the contracts of direct dependencies first. The
report also lists direct callers to test after an interface change. The
reachable counts follow imports in each direction. They include each known
module once, excluding the starting module. JSON lists all these names.
The file size for a Ruby class includes the whole file that contains it.
Checks against a base always cover the entire project.

## Read the table

- **LINES** counts physical lines. Go rows cover a package. Ruby rows cover
  a class, a module or the top-level script. Spans can overlap.
- **INCL** adds measured source files and generator templates referenced by
  `//go:embed`. Each file counts once per Go package, even if two patterns
  match it or the package already includes its Go source. For Ruby rows
  the number equals LINES. Use the focused report to see which files were
  added. JSON exposes `with_embedded` and the extra paths in `embedded`.
- **DEFS** counts Go declarations or Ruby methods. **GROUPS** counts sets of
  definitions connected by references, ignoring direction. Shared instance
  variables also connect Ruby methods. Several groups can suggest unrelated
  jobs. A single shared type can also hide separate jobs.
- **OUT** counts distinct direct dependencies in the project. **IN** counts
  the modules that depend on this one. A high IN makes contract tests
  especially useful. Neither IN nor GROUPS alone determines a good design.

The checker reads Go and Ruby sources at the root and under `cmd/` and
`internal/`. It skips Go tests and counts only lines in `.go.txt` and
`.rb.txt` templates. It uses Go imports, local names and simple Ruby constants
in the same directory. It can miss dynamic calls, nested or reopened Ruby
classes and references that need external types. It matches embed patterns against the measured
files of each revision, including directory and wildcard patterns. An inner
`go.mod` blocks matches from an outer package. It does
not check build tags, verify that every pattern matches a file or infer
runtime calls across languages. It never runs inspected source.

## Check a change

The same analyzer reads the merge base and the current tree, including new
files visible to Git. CI rejects a new edge in a dependency cycle. It also
rejects growth above **800 lines per module (both LINES and INCL)**, **500 per file**, **100 per named function** or
**8 direct dependencies per module**. Existing excesses may stay level or
shrink. A renamed item starts with no allowance. Missing history and parse
errors fail the check.

Choose one responsibility, specify its inputs and outputs, and test it alone.
Then rerun the checks and test the callers. A shorter file can still leave
the reader chasing changes across several modules. See the
[contribution rules](../AGENTS.md) before publishing.
