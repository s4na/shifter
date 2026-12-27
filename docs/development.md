# Set up Shifter and run the checks

**English** · [日本語](development.ja.md) · [Guides](README.md)

Use 64-bit Go 1.26 or later and Ruby 3.3 or later. Run commands from the repository root.
The [function example](functions.md) uses Ruby’s Ripper parser and works without Rails.

## Set up web and database examples

Install the following gems in an isolated Ruby environment. This step downloads
packages. Railties brings in Action Pack. Ruby also needs Prism for parsing Rails code.

```sh
gem install 'railties:~> 8.1.0' 'activerecord:~> 8.1.0' 'sqlite3:~> 2.0' 'json:~> 3.3.2' 'jbuilder:2.15.1' --no-document
```

The [lamp demo](../demo/README.md) and [generated Go server](applications.md)
use cgo and a C compiler to build the Go SQLite driver. Each guide explains
when the driver is downloaded. The main Go module has no driver dependency.

## Choose a command

| Input | Command | Output |
| --- | --- | --- |
| A function source file | `to-ruby` or `to-go` | Translated source on standard output |
| A numeric GET API directory | `to-rails` or `to-go` | Files in a new directory |
| A Rails app | `app to-go` | A report or a Go server |
| A server before conversion | [`native --audit`](native.md#find-blockers-before-writing-files) | A JSON report of generation blockers |
| A Rails schema | [`schema to-sqlite`](native.md#translate-just-the-schema) | A script for a new database |
| A Rails API | [`native to-go`](native.md) | A Go server with generated actions for every route |
| A Go ServeMux | [`native to-rails`](native-rails.md) | A Rails API with the handlers and their dependencies |
| A Go HTTP package | `app to-rails` | A report or a Rails API |
| Rails Jbuilder | [`views to-go`](views.md) | A report or a Go JSON renderer |
| Rails Strong Parameters | `params to-go` | A report or a Go filter for JSON requests |
| Rails association reads | `associations to-go` | A report or Go code for SQLite |
| Rails HTTP responses | [`responses to-go`](responses.md#reuse-a-rails-reply-in-go) | A report or Go responses to call individually |
| Go HTTP responses | [`responses to-rails`](responses.md) | A report or Rack responses to call individually |
| Rails or Go project | [`project`](projects.md) followed by `to-go` or `to-rails` | A report or an editable server with libraries |
| SQLite writes in Go (one way) | `mutations to-rails` | A report or a Ruby adapter |
| Route declarations, a schema or a set of queries | `routes`, `records` or `queries` followed by `to-go` or `to-rails` | A report or code for the selected part |

Use `go run ./cmd/shifter` before the command. For `app`, `views`, `params`, `associations`, `routes`, `records`,
`mutations`, `responses`, `project` and `queries`, give the input alone to print a JSON report. A successful inspection
exits **0** even if `issues` contains warnings. Check the report before continuing.

Add a directory that does not exist to generate files. Issues normally stop
generation. To accept a partial result after review, put `--partial` immediately
after the command name and include a destination. Skipping a route may change
which handler receives a request. Review the [routing limits](routes.md) first.
The CLI exits **1** on errors and prints diagnostics to standard error.

## Run the checks

Use trusted synthetic fixtures. Fetch the latest `origin/main` and run a
focused test for the behavior you changed. For example, use
`go test -run '^TestRoundTrip$' .` for function conversions. The offline
`make lint BASE=origin/main` checks both languages of the guides and
compares [module sizes and dependencies](modules.md) with the common base.
It needs Git, Make, Go and Ruby.

Group related code, tests and guides in one PR and push the reviewed
commits together. Drafts wait until ready for review. A new revision
cancels older runs of the same workflow on that PR. Markdown changes
alone trigger the guide check. Conversion changes run the tests and
demos on both Ruby versions. The full Go vet and build steps run once.

Use GitHub Actions for the full suite. To investigate a failure, select
the relevant commands below. Retry only the failed jobs after a temporary
runner problem.

Before running the suite, fetch the SQLite driver used by the [Rails API test](native.md). CI reuses that download for the demos.

```sh
(cd demo/go && go mod download github.com/mattn/go-sqlite3)
go test -count=1 -v ./...
go vet ./...
go build ./...
make lint BASE=origin/main
```

[Function tests](functions.md) cover Go → Ruby → Go and Ruby → Go → Ruby.
[HTTP tests](http.md) cover Go → Rails → Go and Rails → Go → Rails.
Each starts with an independent handwritten example and compares all three
stages with expected results. To reproduce a demo failure, follow the [demo guide](../demo/README.md).

## Check that tests catch missing validation

Install the gems and fetch the SQLite driver as shown above. The HTML
mutation builds a generated server offline. CI runs these checks once on
Ruby 3.3, after the conversion suite has built the driver. The command first checks the detector on a temporary Go module.
It checks the package and test names against an independent list and rejects
duplicate edits, even when two changes use the same test. It also
disables the inventory, duplicate edit, survivor, assertion-message, exact test name and abnormal-exit checks one at
a time in temporary copies of the detector. Every change must trigger the
expected test failure.

```sh
make check-mutations
```

Each selected test must pass before the check changes one condition in a
temporary copy. Go reads that copy with `-overlay` and leaves the checkout
untouched. The checks cover numeric path parameters, an `action_name`
override, a prefixed path parameter that conflicts with a write, the shared
size limit for embedded templates and side effects in a parse error guard.
Other cases hide a failed action in the audit and empty the schema file.
Two more remove checks for missing keywords and unsupported case patterns.
The HTML checks allow a POST, drop available views from the audit and
disable escaping, one change per run.
The Go audit checks detect leaked compiler state, missing method references
and failures classified as unchecked. Other cases drop array copies,
disable HTML escaping in redirects and return zero on integer overflow.
Two more force evaluation of an array with a constant length and lose the
array type of a standard library result.
Module checks cover routing defaults, nested or unreadable dependencies,
initializers, shadowed names, adapter collisions, helper diagnostics and
the different meanings of a plus in paths and queries.
Rails checks cover incomplete includes, controller inheritance, browser
responses and calls through other methods. Attribute checks cover declaration
overrides, thread accessor conflicts and private calls through an alias.
Other changes drop an index, ignore an indexed writer or accept ambiguous
or dynamic partials. Scope checks remove an excluded class, accept incomplete
evidence or bypass the strict command-line check.

Expect `killed` for each case. This means the expected assertion failed.
`survived` means the test still passed. An `invalid_` result means the
source no longer matches exactly once, the baseline failed or the test
could not confirm the expected failure. Missing or skipped tests, crashes
and build errors count as invalid. Any survivor or invalid result fails
the command. To cover another regression, add a replacement, test name
and expected failure to [the list of mutations](../scripts/check_mutations.rb).
Add the package and test name to `complete_inventory?` in the same file.

## Protect the application

Analysis reads the input locally without starting the app. Generated code
can contain SQL, names and values from the source. Keep input, output and
reports private. Review generated files before running them. Use isolated
fixtures and read-only connections for reads. Test [writes](mutations.md)
inside a transaction on a disposable database and check the values again after rollback.

Follow the [contribution rules](../AGENTS.md). Check both languages by hand
and rerun any changed examples. A successful build alone cannot establish
that a request had the intended effect.
