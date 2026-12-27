# Shifter

**English** · [日本語](README.ja.md)

A Go program adds 2 to a number, then multiplies the answer by 3.
Can we teach Ruby the same trick?

Shifter rewrites small programs in another language.
You can move calculations between Go and Ruby, or parts of a web app
between Go and Rails. The tests try the same inputs before and after each move.

## Try it

Use a 64-bit machine with Go 1.26 or later and Ruby 3.3 or later.
Run these commands from the project folder. This example needs no Rails or database.

```sh
out=$(mktemp -d)
go run ./cmd/shifter to-ruby testdata/go/numbers.go > "$out/numbers.rb"
cat "$out/numbers.rb"
ruby -r "$out/numbers.rb" -e 'puts scale(5)'
```

You’ll see the new Ruby code and then **21**.
The [Go version](testdata/go/numbers.go) starts with 5, adds 2 to get 7
and multiplies by 3. Ruby gives the same answer for this input.

## What next?

- [Translate back](docs/functions.md) and check six numbers at every step.
- [Try a web request](docs/http.md) and find a change that makes the answers differ.
- [Run the lamp demo](demo/README.md) to compare what two apps read from SQLite.
- [Generate a server](docs/applications.md) in Go or Rails.
- [Move an app in parts](docs/projects.md) and see which routes still need work.
- [See what worked on public apps](EVALUATIONS.md) (in Japanese).
- [Try a SQLite write](docs/mutations.md) and roll it back.
- [Browse all guides](docs/README.md) for setup, supported features and tests.

Check the generated code before running it. Keep your app, reports and
generated files private. A match only tells you about the cases you tried.
