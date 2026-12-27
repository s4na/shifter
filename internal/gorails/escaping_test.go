package gorails

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const textFixture = `package example
import ("net/http"; enc "net/url"; "strings")
func routes() http.Handler {
 m:=http.NewServeMux()
 m.HandleFunc("GET /text",func(w http.ResponseWriter, r *http.Request){
  a,_:=decoded(r.URL.RawQuery)
  _,_,b,c:=parts(a,":","-")
  w.Write([]byte(b+c))
 })
 return m
}
func decoded(text string) (string,string) {
 return result(enc.QueryUnescape(text)),result(enc.PathUnescape(text))
}
func result(s string,err error) string {
 if err!=nil {return s+"error:"+err.Error()}
 return s
}
func encoded(text string) (string,string) {
 return enc.QueryEscape(text),enc.PathEscape(text)
}
func separated(a,b string,found bool) string {
 if found { return a+"|"+b }
 return a
}
func parts(text,needle,sub string) (string,bool,string,string) {
 q,p:=encoded(text)
 return separated(strings.Cut(text,needle)),strings.EqualFold(text,needle),
  strings.ReplaceAll(text,needle,sub),strings.TrimLeft(text,needle)+q+p
}
`

// Hex keeps the examples independent of JSON's handling of invalid UTF-8.
const textRunner = `
app = ShiftedProgram.new
STDIN.each_line do |line|
  s, needle, replacement = JSON.parse(line).map { |x| [x].pack("H*").force_encoding("UTF-8") }
  parts = app.global("parts").call(s, needle, replacement)
  row = app.global("decoded").call(s) + app.global("encoded").call(s) + parts
  puts JSON.generate(row.map { |x| x.to_s.b.unpack1("H*") })
end
begin
  app.invoke("strings", "ReplaceAll", "a" * 10, "a", "b" * 838_861)
  abort "unbounded replacement"
rescue ShiftedProgram::Unsupported
end
`

func decodedValue(value string, err error) string {
	if err != nil {
		return "error:" + err.Error()
	}
	return value
}

func textResults(text, needle, sub string) []string {
	before, after, found := strings.Cut(text, needle)
	if found {
		before += "|" + after
	}
	equal := "false"
	if strings.EqualFold(text, needle) {
		equal = "true"
	}
	q, p := url.QueryEscape(text), url.PathEscape(text)
	return []string{decodedValue(url.QueryUnescape(text)), decodedValue(url.PathUnescape(text)), q, p,
		before, equal, strings.ReplaceAll(text, needle, sub), strings.TrimLeft(text, needle) + q + p}
}

func TestEscapedText(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "letters.go"), []byte(textFixture), 0600); err != nil {
		t.Fatal(err)
	}
	cases := [][3]string{
		{"a+b%2Bc", "+", " "}, {"a%2fb: %25", "%", "\\1"}, {"%41%A0", "", "/"},
		{"", "", "*"}, {"aaa", "aa", "$&"}, {"////////path", "/.", ""},
		{"雪☃️🌲", "", "雪"}, {"雪積雪", "雪積", "☃"}, {"溪流", "\xba", "!"},
		{"%G0", "%G", "+"}, {"++%a", "++", ""}, {"%20%", " ", "++"},
		{"%雪", "%", "*"}, {"%\\\"", "\\", "#"}, {"%\a\t", "", ""},
		{"%fF%C3%a9", "%", "/"}, {"\x80\xff", "\uFFFD\uFFFD", "!"}, {"\xf0\x90", "", "-"},
		{"ß", "ss", ""}, {"İ", "i", ""}, {"Σ", "ς", ""}, {"ß", "ẞ", ""}, {"ſ", "s", ""},
		{"GET", "Get", ""}, {"\x00é", "\x00É", ""}, {"Kelvin", "Kelvin", ""},
	}
	for i := range 256 {
		cases = append(cases, [3]string{string([]byte{byte(i)}), "?", "*"})
	}
	var input, stderr bytes.Buffer
	encoder := json.NewEncoder(&input)
	for _, args := range cases {
		for i := range args {
			args[i] = hex.EncodeToString([]byte(args[i]))
		}
		if err := encoder.Encode(args); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(t.Context(), "ruby", "-r./lib/program", "-e", textRunner)
	cmd.Dir, cmd.Stdin, cmd.Stderr = generatedAPI(t, dir), &input, &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("generated text functions: %v\n%s", err, &stderr)
	}
	decoder := json.NewDecoder(bytes.NewReader(out))
	for i, args := range cases {
		var got []string
		if err := decoder.Decode(&got); err != nil {
			t.Fatal(err)
		}
		want := textResults(args[0], args[1], args[2])
		for j := range want {
			want[j] = hex.EncodeToString([]byte(want[j]))
		}
		if !slices.Equal(got, want) {
			t.Fatalf("text case %d differs from Go: got %q, want %q", i, got, want)
		}
	}
}
