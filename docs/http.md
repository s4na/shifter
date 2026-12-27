# Translate a GET API between Go and Rails

**English** · [日本語](http.ja.md) · [Guides](README.md)

Follow the [setup guide](development.md) for Railties and Action Pack.
For endpoints that read a database, see [application translation](applications.md).

## Test both APIs

```sh
go test -count=1 -v -run '^TestHTTPRoundTrip$' ./cmd/shifter
```

Go calls the router with `httptest`. Rails receives requests through
`Rack::MockRequest`. No HTTP server or database is required. Both round trips
check 11 statuses and bodies before translation, after translation and after
translating back. The comparison ignores a trailing newline. Look for
`11 cases OK` at every stage.

| Sample request | Status | Body |
| --- | --- | --- |
| `GET /scale/-3` | 200 | `{"value":-3}` |
| `GET /step/4` | 200 | `{"active":false}` |
| `GET /step/5` | 200 | `{"active":true}` |
| `GET /scale/2147483648` | 400 | `invalid number` |
| `GET /step/5x` | 400 | `invalid number` |

## Generate the files

Pass the input directory and a new output directory. Shifter refuses to write
to an existing destination.

```sh
out=$(mktemp -d)
go run ./cmd/shifter to-rails testdata/http-go "$out/rails"
go run ./cmd/shifter to-go "$out/rails" "$out/restored-go"

go run ./cmd/shifter to-go testdata/rails "$out/go"
go run ./cmd/shifter to-rails "$out/go" "$out/restored-rails"
```

## Supported APIs

Use the structure in [Go’s main.go](../testdata/http-go/main.go),
[the Rails routes](../testdata/rails/config/routes.rb) and
[the controller](../testdata/rails/app/controllers/numbers_controller.rb).

- `GET /name/:n` accepts a signed 32-bit decimal integer. Keep the calculation
  within the signed 64-bit range.
- You can change the path name, JSON key and arithmetic or comparison on `n`.
  Return one integer or Boolean in a JSON object. Start path names with a
  lowercase ASCII letter, then use lowercase ASCII letters, digits or underscores.
- Frameworks may treat invalid input differently. For `GET /scale/.5` Rails
  finds no route and returns 404. Go tries to parse an integer and returns 400.
- Keep the validation and registration order shown in the examples. A mismatch
  between a route and its handler or an unsupported handler statement causes an error.
- In Go, `ToRails(mainGo)` returns a map of file names to contents.
  `FromRails(routes, controller)` produces the contents of `main.go`.
- The CLI reads only the three files linked above. Other files, database access,
  middleware and app settings stay behind. The generated Go `main` only registers routes.

## Find a difference with Equivalence

Install `equiv` using the [Equivalence guide](https://github.com/s4na/equivalence/blob/main/docs/compare.md).
In the same shell as the generation step, run the following comparisons.

```sh
compare_api() {
  equiv compare --left "$1" --right "$2" --endpoint 'GET /scale/:n' --endpoint 'GET /step/:n'
}
compare_api testdata/http-go "$out/rails"
compare_api "$out/rails" "$out/restored-go"
compare_api testdata/rails "$out/go"
compare_api "$out/go" "$out/restored-rails"
```

Each pair reports `equivalent` on both routes and exits **0**.
The static result covers the supported integer range. Use the HTTP tests to
check invalid requests.

Now change only a copy of the restored Go code.

```sh
mkdir "$out/changed"
sed 's/n >= 5/n > 5/' "$out/restored-go/main.go" > "$out/changed/main.go"
compare_api "$out/rails" "$out/changed"
```

The `/step` result shows `different` and the input `5`. The command exits **1**.
