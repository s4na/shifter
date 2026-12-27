# Migrate an application in parts

**English** · [日本語](projects.ja.md) · [Guides](README.md)

Use `project` to create an editable server and a library for each supported
part. Use [app](applications.md) for a reversible server. An edited project
cannot be reversed automatically.

For original Rails input, put `--production` after `project` to [select production routes](routes.md#select-production-routes).

## Try both directions

Start with the [development tools](development.md) and a C compiler. The
first build can download the Go SQLite driver. Review generated code before
running it. These examples use the synthetic lamp apps.

```sh
out=$(mktemp -d)
go build -o "$out/shifter" ./cmd/shifter
"$out/shifter" project to-go demo/rails
"$out/shifter" project to-go demo/rails "$out/server"
(cd "$out/server" && go build ./...)
"$out/shifter" project --schema demo/go/schema.sql to-rails demo/go "$out/api"
(cd "$out/api" && ruby -r ./parts -e 'puts ShiftedRecords, ShiftedQueries')
```

Expect two translated handlers in each direction. The Go build checks the
server and the libraries under `parts/`. The last command prints
`ShiftedRecords` and `ShiftedQueries`. The [server guide](applications.md)
explains how to supply a disposable database and run the server.

## Reproduce the files before editing

Install a version of [Equivalence](https://github.com/s4na/equivalence/blob/main/docs/shifter.md)
that supports `reproduce-shifter-project`. Put `equiv` on your path.
Run these commands from the repository root with a trusted Ruby interpreter
and the [demo setup](../demo/README.md).

```sh
out=$(mktemp -d)
go build -o "$out/shifter" ./cmd/shifter
"$out/shifter" project --partial to-go demo/action_flow "$out/server"
equiv reproduce-shifter-project --shifter "$out/shifter" \
  --ruby "$(ruby -rrbconfig -e 'puts RbConfig.ruby')" \
  --root "$out/server" --source demo/action_flow --json "$out/files.json"
```

Expect **0 of 2** routes translated in full, then `reproduced 19`.
Equivalence regenerated the same 19 files. Editing, adding or deleting
a file gives `unknown 0` with exit code 2. Neither command runs the source
application. Keep all output outside the input tree and private.

Both routes still need authorization, data and session handling. Follow
[the connected example](rails-flows.md#compare-two-connected-routes)
to supply the missing code and compare the responses.

## Check whether each route has a handler

Use a version of Equivalence that reports `flow_routes`. Add
`--require-endpoints` to the previous command. Expect
`unknown 19 endpoints 0/2 flow_routes 2 remaining 0` and exit code 2.
All 19 files matched. Both routes have a plan for the order of operations.
Each still needs handwritten code, even though `remaining` is zero.
Try an API that saves records.

```sh
out=$(mktemp -d)
go build -o "$out/shifter" ./cmd/shifter
"$out/shifter" project to-go demo/writes "$out/server"
equiv reproduce-shifter-project --shifter "$out/shifter" \
  --ruby "$(ruby -rrbconfig -e 'puts RbConfig.ruby')" \
  --root "$out/server" --source demo/writes \
  --require-endpoints --json "$out/coverage.json"
```

Expect `reproduced 12 endpoints 6/6` and exit code 0. Equivalence matched
all 12 files and checked the handler assignments for all six registered
routes. Manual slots or unresolved application issues give `unknown`.
Read `coverage` in the JSON report as follows.

- `manual` counts all registrations that still need code. If the project
  contains flow plans, `flow_routes` counts manual registrations matched
  to one plan and `remaining` counts those without a unique match.
- If multiple routes use the same pattern, Equivalence reports how many
  patterns and registrations are ambiguous. It leaves those registrations
  out of `flow_routes` and returns `unknown`. Inconsistent route tables
  can prevent counting altogether.

This check cannot tell whether Shifter found every source route or whether
the handlers behave the same. Follow the [write demo](applications.md#create-update-and-delete-records)
to compare HTTP responses and committed rows at all three stages.

## Read the report first

With no output directory, the command prints JSON. Inspect
`application.routes`, `application.endpoints` and `application.issues` together.
Only endpoints have a complete handler. Each entry in `parts` lists the
converted count, issue count and report for one layer. The same issue may
affect several layers. Do not add these counts together.

- For Rails, point to the app root. Shifter checks for the standard schema,
  models and controllers. It can produce [records](records.md),
  [queries](queries.md), [association reads](associations.md) and
  [input filters](parameters.md).
  If the server report has issues, Shifter also looks for [individual
  responses](responses.md#reuse-a-rails-reply-in-go) in the controllers.
  Import `example.invalid/translated/parts/responses` and choose a response
  in your handler only after preserving the original conditions and effects.
  For incomplete routes, check `parts.flows` for [Rails action plans](rails-flows.md).
  Inspect `parts.callbacks` for inherited registrations, their order and unresolved declarations.
  They can keep the order of branches while you implement the missing steps.
- With `app/views`, Shifter also checks [Jbuilder JSON views](views.md).
- For Go, point to the HTTP package. Put `--sql-root DIR` before `to-rails`
  to select a different package for standalone queries and
  [writes](mutations.md). Add `--schema FILE` to supply SQLite definitions
  in a regular file. With `--sql-root`, you can also
  [trace calls to SQL operations](sql-links.md), build arguments from
  path inputs and locate references to returned fields. Connect each
  operation explicitly.
  If the server report has issues, Shifter also looks for [individual
  responses](responses.md) in the HTTP package, unless you use `--table`.
  Some responses may belong to routes that already work. Use them only
  after porting the surrounding checks and effects. No response is
  attached to a route automatically. For branching handlers, inspect
  [the control flow and required hooks](flows.md) before binding them.
  You can reuse [path values and integer conversions](path-inputs.md)
  in later hooks, including a reviewed database call.
- For a named Go [route table](routes.md), use `--table NAME`. This replaces
  registration discovery. Every entry needs an explicit implementation.
- Shifter skips absent optional inputs. An available layer with no usable
  operation has no library. Its diagnostics stay in the report.

## Connect the remaining handlers

Give a fresh destination to save the server, `parts/` and
`shifter-project.json`. The report contains source details. Keep the whole
directory private. An error exits **1**. Inspection exits **0** even with
issues. Generation stops on issues unless you put `--partial` after `project`.
Partial output can contain zero translated handlers. At least one route is
required. Omitted route declarations may change which handler runs. Check
registration order before using partial output.

An unresolved route returns **501** until you provide its implementation.
Bind by the original HTTP verb, path pattern and target in the report.

- In Go, use `handlers.go`. Add a `Binding` and an `http.Handler` to
  `handlers`, or [register the action's hooks](rails-flows.md#connect-a-reviewed-route)
  in `actions` if Shifter generated `parts/flows`. Use one registration per route.
  Libraries can be imported from `example.invalid/translated/parts/` followed
  by the layer name.
- In Rails, add a Rack application under the three-element key in
  `config/handlers.rb`. Load `parts.rb` from the project root to use the
  generated libraries, if present. Set up the Active Record connection and
  transaction explicitly.

Supply authorization, middleware, error handling and side effects yourself
for these routes. Libraries are independent operations. Never connect one
directly to a public route without checking the original conditions.
Compare responses and stored data with isolated fixtures before deployment.
