# Reuse an HTTP response in Go or Rack

**English** · [日本語](responses.ja.md) · [Guides](README.md)

Keep the access checks and branch logic in your own handler.

## Reuse a Rails reply in Go

Follow the [Rails setup](development.md), then run this from the repository
root. The test supplies the result of a membership check.

```sh
out=$(mktemp -d)
cat > "$out/controller.rb" <<'RUBY'
class NotesController < ApplicationController
  def show
    return head :forbidden unless member?
    render plain: "A note"
  end
end
RUBY
go run ./cmd/shifter responses to-go "$out"
go run ./cmd/shifter responses to-go "$out" "$out/lib"
cat > "$out/lib/example_test.go" <<'GO'
package responses

import (
    "net/http/httptest"
    "testing"
)

func TestAccess(t *testing.T) {
    deny, err := Handler("controller.rb:3:12", Options{HeadFormat: "html"})
    if err != nil { t.Fatal(err) }
    show, err := Handler("controller.rb:4:5", Options{})
    if err != nil { t.Fatal(err) }
    for _, member := range []bool{false, true} {
        w := httptest.NewRecorder()
        r := httptest.NewRequest("GET", "/notes", nil)
        if member { show(w, r) } else { deny(w, r) }
        t.Log(w.Code, w.Body.String())
    }
}
GO
(cd "$out/lib" && go test -v responses.go example_test.go)
```

Expect two replies, no issues, then **403** with an empty body and
**200** with `A note`. Both the membership decision and the choice of key
belong to the caller. Never let a request choose a key. Review keys after
editing the input.

- Shifter reads `controller.rb` and `app/controllers` without loading
  the app. It looks for direct calls in public controller methods without
  parameters. Explicit `public def` and changes like `public :show` count.
  The last visibility setting for a method wins. Shifter can follow calls
  inside branches and simple `respond_to` or `self.respond_to` blocks.
  Calls on another receiver are skipped. Reopened classes, direct
  `alias` or `undef` declarations, and known response overrides require
  manual review. The scan checks local parents and included modules only
  when their definitions are among the controller inputs.
  Each reported `key` identifies the file, line and byte column.
  Review the controller and action. A call site can be unreachable.
- A known override excludes the controller. Other unfamiliar declarations
  leave response candidates marked `review_declarations`. Check `issues`
  for the first such file and line per affected controller, including
  local parents or modules. Review all custom declarations and use
  `--partial` only if the original response methods still apply.
- A `respond_to` branch may set the media type before rendering. Shifter
  keeps plain text in `text`, JSON in `json` and redirects in `html`.
  Check `issues` for other combinations and implement them by hand.
- `head` needs a constant status. Pass the selected format as
  `HeadFormat` (`html`, `json` or `text`) except for 204, 205 and 304.
  `render plain:` accepts a fixed UTF-8 string. `render json:` accepts
  literal values and sends a top-level string as is. HEAD omits the body.
- `redirect_to` accepts a fixed root-relative path with ASCII letters,
  digits, underscores, hyphens and single slashes. Use status 301, 302,
  303, 307 or 308. Set `Origin` to a trusted HTTP(S) origin such as
  `https://example.org`, never a request header. `Handler` returns an
  error for missing context or an unknown key.
- Check `issues` for dynamic values, unsupported options and unknown
  destinations. Inspection exits 0 even with issues. After review, use
  `responses --partial to-go` with a fresh destination to generate all supported replies.
  Generation fails if there are no supported replies. Errors exit 1.

Keep `responses.json` and `responses.go` private. The scan cannot determine
which calls run. Supply authentication, authorization, callbacks, validation,
writes, cookies and other headers yourself. Check custom renderers,
serializers and inherited methods before use. A [project](projects.md) can
include the library under `parts/responses` without calling it automatically.
Projects can also match [named redirects](rails-flows.md#redirect-to-a-named-route)
against route declarations. Standalone `responses to-go` leaves those in `issues`.
For a reply with a [flash message](rails-flows.md#save-a-message-for-the-next-request),
`Handler` returns an error. Use `PrepareFlash(key, options, save)` once
per authorized request. It validates the target and calls `save` with
the message before returning the handler.

## Reuse a Go reply in Rack

Use `responses to-rails` to turn a supported reply into a Rack callable you can
invoke after access checks. Shifter does not attach it to a route.

### Try two replies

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

### Review the report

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

### Reuse a JSON body

For [anonymous Go structs](applications.md#return-a-go-struct-as-json),
the report distinguishes two cases. Both preserve the order of fields
and the final newline. A supported UTC timestamp is read on every call.

- `json_object` exposes a Rack callable through `ShiftedResponses.fetch(key)`.
- `json_body` means an earlier use of the writer may have changed the
  response. The report uses `status: 0` for an unknown status. This is
  never sent to a client. After reviewing `issues`, use `--partial` and
  call `ShiftedResponses.json_body(key)` to get only the bytes produced
  by the encoder. Supply the original conditions, earlier writes, HTTP
  status, headers and HEAD behavior yourself. `fetch` raises `KeyError`
  and generated flows never select this body automatically.

Try the [example](../internal/responses/json_object_test.go) from the
repository root. It needs Go and Ruby. Expect `ok`.

```sh
go test -count=1 -run '^TestJSONObjectAndUnresolvedWriter$' ./internal/responses
```

### What carries over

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

For `if !check(w, input) { return }`, Shifter can keep a fixed reply
after the check. It looks for one direct use of the writer in the helper,
in a call followed immediately by `return false` in the same block.
The name `false` must refer to the built-in constant. Named results,
nested functions, deferred calls, goroutines, labels and jump statements
in the helper rule this out. Earlier writer effects still apply on success.
A helper that computes a header or cookie value can already have sent a
response. Shifter skips a later reply if the value uses the writer.
The refusal stays in `issues`. Implement the check
and refusal yourself, or use the [project hook](flows.md#handle-a-check-and-an-early-return-together)
to supply both.

Review the whole handler even when there are no issues. The scan cannot
tell which branches run or prove that nothing else wrote to the response.
Keep authentication, authorization, cookies, other headers, database
operations and middleware in your code. Other dynamic replies, streams, route
tables and reverse translation are outside this command’s scope.
