# Reuse a Go response in Rack

**English** · [日本語](responses.ja.md) · [Guides](README.md)

Keep the access checks and branch logic in your own handler. Use
`responses to-rails` to turn a fixed reply into a Rack callable you can
invoke after those checks. Shifter does not attach it to a route.

## Try two replies

Use [Go and Ruby](development.md) from the repository root. The example
uses Ruby’s JSON library and needs no server. The input and output stay
in a temporary directory.

```sh
out=$(mktemp -d)
mkdir "$out/src"
cat > "$out/src/web.go" <<'GO'
package web
import (
    "io"
    "net/http"
)
func install(m *http.ServeMux) {
    m.HandleFunc("GET /sample", show)
}
func show(w http.ResponseWriter, r *http.Request) {
    if r.Header.Get("Accept") != "text/plain" {
        http.Error(w, "Need plain text", http.StatusNotAcceptable)
        return
    }
    io.WriteString(w, "Sample")
}
GO
go run ./cmd/shifter responses to-rails "$out/src"
go run ./cmd/shifter responses to-rails "$out/src" "$out/lib"
ruby - "$out/lib" <<'RUBY'
require File.expand_path("responses.rb", ARGV.fetch(0))
reject = ShiftedResponses.fetch("web.go:11:9")
show = ShiftedResponses.fetch("web.go:14:5")
app = lambda do |env|
  next reject.call(env) unless env["HTTP_ACCEPT"] == "text/plain"
  show.call(env)
end
p ["text/html", "text/plain"].map { |type|
  app.call("REQUEST_METHOD" => "GET", "HTTP_ACCEPT" => type).first
}
RUBY
```

Expect two responses, no issues and `[406, 200]`. The Ruby code makes the
choice. Each callable returns the status, headers and body. HEAD omits the
body. A missing key raises `KeyError`.

## Review the report

Pass the directory of one Go package that registers handlers. Without an
output directory, the command prints JSON. Inspection exits 0 even with
issues. The report and generated code can contain paths and reply text.
Keep both private.

- `responses` lists each reply once. Its `key` gives the source file, line
  and column. Review these keys again after changes. Choose keys in trusted
  code. Never take a key from a request.
- `bindings` lists possible registrations for that reply. A local function
  may wrap the handler (`wrapped: true`). Inspect that function and preserve
  its behavior, including any checks before it calls the handler.
- `issues` lists skipped registrations, unsupported replies and effects to
  handle yourself. After review, use `responses --partial to-rails` with a
  new destination to generate despite issues. Generation fails if there
  are no supported replies. Errors exit 1.

A new directory contains the report in `responses.json` and the standalone
`responses.rb` library. Test both allowed and denied requests before linking
your handler to [a route](routes.md) or [a project](projects.md).

## What carries over

Shifter scans local HTTP handlers in ordinary Go registrations, including
a single local wrapper. It looks for a direct call before a bare return
or as the last statement of a handler. It supports a fixed status, one
UTF-8 string written with `Write([]byte(...))`, `io.WriteString`,
`fmt.Fprint` or `fmt.Fprintln`, and constant calls to `http.Error`,
`http.NotFound` or `http.Redirect`. Redirects require a local path starting
with one slash. A direct `Content-Type` setting or status before a text
write can carry over. Empty text has no inferred media type.
Explicit media types on 204 and 304 responses require review.
Shifter reports untranslated writes even when cleanup follows the write or
another branch has a supported response. It follows nested blocks and ignores branches
that already returned. It skips loops, switches, select statements and
labeled statements, reporting uses of the response writer there. If the paths reaching a write disagree on the status
or media type, the scan leaves that write for review.

Review the whole handler even when there are no issues. The scan cannot
tell which branches run or prove that nothing else wrote to the response.
Keep authentication, authorization, cookies, other headers, database
operations and middleware in your code. Dynamic replies, streams, route
tables and reverse translation are outside this command’s scope.
