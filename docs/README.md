# Shifter guides

**English** · [日本語](README.ja.md) · [Project overview](../README.md)

Run commands from the repository root. [Try the first calculation](../README.md#try-it)
if you already have Go and Ruby.

## Choose a task

| I want to… | Start here |
| --- | --- |
| Set up the tools or run all checks | [Development and tests](development.md) |
| Check dependencies and module sizes | [Module boundaries](modules.md) |
| Translate a calculation and translate it back | [Go and Ruby functions](functions.md) |
| Compare responses at a numeric boundary | [GET APIs and Equivalence](http.md) |
| Generate a Go or Rails server | [Application translation](applications.md) |
| Compile all routes of a Rails API | [Rails API to Go](native.md) |
| Compile a Go HTTP API to Rails | [Go API to Rails](native-rails.md) |
| Keep the order of a Rails action's checks | [Rails actions in Go](rails-flows.md) |
| Read a Rails request inside a Go hook | [Path values and JSON filters](rails-inputs.md) |
| Generate a server and reusable libraries together | [Editable projects](projects.md) |
| Connect my own HTTP handlers | [Routes](routes.md) |
| Reuse a fixed reply in Go or Rack | [HTTP responses](responses.md) |
| Preserve branches while replacing hooks | [Go handler control flow](flows.md) |
| Render a JSON document in Go | [Jbuilder views](views.md) |
| Pass a URL value to a later hook | [Go path inputs](path-inputs.md) |
| Trace a handler to its database calls | [Go handlers and SQL](sql-links.md) |
| Keep only permitted JSON fields | [Rails request parameters](parameters.md) |
| Load related rows | [Rails associations](associations.md) |
| Read one row by primary key | [SQLite records](records.md) |
| Move a model scope or a SELECT statement | [SQLite queries](queries.md) |
| Try a database write in a transaction | [SQLite writes](mutations.md) |
| See how these pieces fit together | [Run the lamp demo](../demo/README.md) · [Inspect its results](demo.md) |

## Check your results

Inspect the report before generating files. Review the code, then compare
responses and stored data on an isolated test database. A route match alone
tells you nothing about who can access it or what it returns.

[Public evaluations in Japanese](../EVALUATIONS.md) · [Contribution rules](../AGENTS.md)
