# Translate functions between Go and Ruby

**English** · [日本語](functions.ja.md) · [Guides](README.md)

Follow the [setup guide](development.md). For this example Go and Ruby are enough.
Shifter uses Ripper to parse Ruby. Conversion reads the source without executing it.

## Run both round trips

```sh
go test -v -count=1 -run '^TestRoundTrip$' .
```

The tests start with the handwritten [Go functions](../testdata/go/numbers.go)
and [Ruby methods](../testdata/ruby/numbers.rb). Each version is translated into
the other language and back. Look for `6 cases OK` at each of the three stages
in both directions.

The inputs are −3, 0, 4, 5, 9 and 10. For example, at 5, `scale` returns 21,
`active` returns `true` and `price` returns 10. These checks only cover the inputs tested.

## Read the generated source

Save both directions in a temporary directory. Each conversion prints the
translated source to standard output. The last command displays the restored files.

```sh
out=$(mktemp -d)
go run ./cmd/shifter to-ruby testdata/go/numbers.go > "$out/numbers.rb"
go run ./cmd/shifter to-go "$out/numbers.rb" > "$out/restored.go"

go run ./cmd/shifter to-go testdata/ruby/numbers.rb > "$out/numbers.go"
go run ./cmd/shifter to-ruby "$out/numbers.go" > "$out/restored.rb"
cat "$out/restored.go" "$out/restored.rb"
```

In Go, import `github.com/s4na/shifter` and pass the source as `[]byte` to
`ToRuby` or `ToGo`. Both return the translated `[]byte` and an error.

## Supported functions

- Use functions in Go’s `package main` or top-level methods in Ruby.
  Start names with a lowercase ASCII letter and avoid keywords in both languages.
- Take one integer and return an integer or a Boolean. Use `int` and `bool` in Go.
- Use decimal integers, addition, subtraction, multiplication, comparisons,
  `!`, `&&`, `||` and a single `if`/`else` with a return value in each branch.
- Keep inputs and intermediate results within the range of Go’s `int`.
  Shifter does not detect overflow.
- Unsupported expressions raise errors. These include calls, assignments,
  division and remainder. The last two can differ for negative numbers.
  Formatting and comments are discarded.
