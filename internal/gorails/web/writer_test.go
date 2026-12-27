package web

import (
	"testing"

	"github.com/s4na/shifter/internal/gorails/compiler"
	"github.com/s4na/shifter/internal/gorails/program"
	"github.com/s4na/shifter/internal/gorails/values"
)

func TestEmbeddedResponseWriter(t *testing.T) {
	// The outer wrapper promotes methods from its embedded interface. The
	// inner wrapper replaces itself on each write, including library calls.
	code, err := compiler.Compile(map[string]string{"stamp.go": `package main
import ("encoding/json"; "fmt"; "io"; "net/http")
type Cover struct{ http.ResponseWriter }
type Paper struct{ http.ResponseWriter }
func (p *Paper) WriteString(text string) (int,error){return p.Write([]byte("ptr"+text))}
type Fold struct{ http.ResponseWriter }
func (f Fold) WriteString(text string){ f.Write([]byte("wrong")) }
type Word = string
type More = Word
type Code = int
type Status = error
type Other string
type Card struct{ http.ResponseWriter }
func (t Card) WriteString(text Other) (int,error){return t.Write([]byte("wrong"))}
type Tag struct{ http.ResponseWriter }
func (t Tag) WriteString(text More) (Code,Status){return t.Write([]byte("tag"+text))}
type Stamp struct{ http.ResponseWriter; Count int }
func (s Stamp) Header() http.Header {
 s.Count = 100
 h := s.ResponseWriter.Header()
 h.Set("X-Stamp", "round")
 return h
}
func (s *Stamp) WriteHeader(code int) { s.ResponseWriter.WriteHeader(code + 1) }
func (s *Stamp) Write(p []byte) (int, error) {
 *s = Stamp{s.ResponseWriter, s.Count + 1}
 return s.ResponseWriter.Write(p)
}
func (s *Stamp) WriteString(text string) (int, error) {
 return s.ResponseWriter.Write([]byte("@" + text))
}
func draw(w http.ResponseWriter) int {
 s := &Stamp{ResponseWriter:w}
 var out http.ResponseWriter = &Cover{s}
 http.Error(out, "empty", 400)
 fmt.Fprint(out, "a")
 fmt.Fprintln(out, "b", 3)
 fmt.Fprintf(out, "%s=%d", "n", 4)
 io.WriteString(out, "雪")
 json.NewEncoder(out).Encode(7)
 io.WriteString(s, "end")
 io.WriteString(Paper{w}, "-a")
 io.WriteString(&Paper{w}, "-b")
 io.WriteString(Fold{w}, "-c")
 io.WriteString(Tag{w}, "-d")
 io.WriteString(&Tag{w}, "-e")
 io.WriteString(Card{w},"-z")
 return s.Count
}
func mount() { http.HandleFunc("GET /stamp", func(w http.ResponseWriter, r *http.Request){ draw(w) }) }`})
	if err != nil {
		t.Fatal(err)
	}
	checkWeb(t, string(values.Files()["values_json.rb"])+string(program.Files()["functions.rb"])+code+`
app = ShiftedProgram.new
response = ShiftedProgram::Response.new(nil, ShiftedProgram::Headers.new, StringIO.new("".b), nil)
app.call(app.call(response, "Header"), "Set", "Content-Length", "1")
count = app.global("draw").call(response)
raise [response, count].inspect unless response.status == 401 && count == 6
expected = {"X-Stamp" => ["round"], "Content-Type" => ["text/plain; charset=utf-8"],
            "X-Content-Type-Options" => ["nosniff"]}
raise response.sent.inspect unless response.sent == expected
raise response.body.string.inspect unless response.body.string == "empty\nab 3\nn=4雪7\n@end-aptr-b-ctag-dtag-e-z".b

blocked = ShiftedProgram::Response.new(204, ShiftedProgram::Headers.new, StringIO.new("".b), nil)
stamp = app.new_reference("Stamp", app.literal("Stamp", [["ResponseWriter", blocked]]))
encoder = app.invoke("json", "NewEncoder", stamp)
err = app.external_value("http", "ErrBodyNotAllowed")
2.times { raise unless app.call(encoder, "Encode", 1).equal?(err) }
raise unless app.get(stamp, "Count") == 1 && blocked.body.string.empty?
`)
}

func TestOnlyEmbeddedResponseWriterPromotesMethods(t *testing.T) {
	checkWeb(t, `
class ShiftedProgram
  def initialize_types
    @types["Named"] = [["ResponseWriter", "http.ResponseWriter", nil, false]]
    @types["Opaque"] = [["ResponseWriter", "@external:other.ResponseWriter", nil, true]]
  end
end
app = ShiftedProgram.new
target = ShiftedProgram::Response.new(nil, ShiftedProgram::Headers.new, StringIO.new("".b), nil)
%w[Named Opaque].each do |owner|
  wrapper = app.literal(owner, [["ResponseWriter", target]])
  begin
    app.call(wrapper, "Write", "x".b)
    raise "unexpected forwarding"
  rescue ShiftedProgram::Unsupported
  end
end
raise unless target.body.string.empty? && !target.status
`)
}
