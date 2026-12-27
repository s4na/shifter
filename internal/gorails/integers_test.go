package gorails

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const integerHandlers = `
package example
import ("net/http"; "strconv")
func routes() http.Handler {
 m:=http.NewServeMux()
 m.HandleFunc("GET /numbers/{text}", func(w http.ResponseWriter, r *http.Request) {
  _,message,out:=convert(r.PathValue("text"),0,64,36)
  if message!="" { http.Error(w,message,400); return }
  w.Write([]byte(out))
 })
 return m
}
func convert(text string, base,bits,output int) (int64,string,string) {
 n,message:=describe(strconv.ParseInt(text,base,bits))
 return n,message,strconv.FormatInt(n,output)
}
func describe(n int64,err error) (int64,string) {
 if err!=nil { return n,err.Error() }
 return n,""
}
`

// Call the generated function directly so malformed UTF-8 and NUL bytes
// reach the parser unchanged, independent of Rack's URL decoding.
const checkIntegers = `
convert = ShiftedProgram.new.global("convert")
STDIN.each_line do |line|
  hex, base, bits, output = JSON.parse(line)
  n, message, formatted = convert.call([hex].pack("H*"), base, bits, output)
  puts JSON.generate(number: n, message: message, formatted: formatted)
end
[-2, 0, 1, 37].each do |base|
  begin
    convert.call("1", 10, 64, base)
    abort "invalid FormatInt base accepted"
  rescue ShiftedProgram::Unsupported
  end
end
`

type integerCase struct {
	text               string
	base, bits, output int
}

func integerCases() []integerCase {
	cases := []integerCase{
		{"127", 10, 8, 10}, {"128", 10, 8, 10}, {"-128", 10, 8, 10}, {"-129", 10, 8, 10},
		{"9223372036854775808", 10, 0, 2}, {"-9223372036854775809", 10, 64, 16},
		{"255x", 10, 8, 10}, {"256x", 10, 8, 10}, {"1__256", 0, 8, 10},
		{"1", 1, 16, 10}, {"1", 37, 16, 10}, {"1", -1, 8, 10}, {"1", 10, 65, 10}, {"1", 10, -1, 10},
		{"-", 1, 65, 10}, {"012", 10, 16, 10}, {"0xFF", 16, 16, 10}, {"1_2", 10, 16, 10},
		{"1012", 2, 8, 10}, {"0x", 36, 8, 10},
	}
	for _, s := range []string{"0", "-0", "+012", "09", "0_7", "0x", "0x_", "0X_fA", "-0b1_0", "+0B11", "0o7", "-0O_7",
		"1_000", "_1", "1_", "1__2", "", " 1", "1 ", "++1", "-+2", "1\n", "１", "a\x00\xff", "\\\"\v\a\b\f\r\t\u00a0\U000e0001"} {
		cases = append(cases, integerCase{s, 0, 0, 16})
	}
	for bits := 1; bits < 64; bits++ {
		limit := int64(1) << (bits - 1)
		for _, value := range []int64{-limit - 1, -limit, limit - 1, limit} {
			cases = append(cases, integerCase{strconv.FormatInt(value, 10), 10, bits, 2})
		}
	}
	for base := 2; base <= 36; base++ {
		for _, value := range []int64{math.MinInt64, math.MaxInt64, 0} {
			cases = append(cases, integerCase{strings.ToUpper(strconv.FormatInt(value, base)), base, 64, base})
		}
	}
	return cases
}

func TestSignedIntegerConversions(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "numbers.go"), []byte(integerHandlers), 0600); err != nil {
		t.Fatal(err)
	}
	cases := integerCases()
	var input bytes.Buffer
	encoder := json.NewEncoder(&input)
	for _, c := range cases {
		if err := encoder.Encode([]any{hex.EncodeToString([]byte(c.text)), c.base, c.bits, c.output}); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(t.Context(), "ruby", "-r./lib/program", "-e", checkIntegers)
	cmd.Dir, cmd.Stdin = generatedAPI(t, dir), &input
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("generated integer calls: %v\n%s", err, &stderr)
	}
	replies := json.NewDecoder(bytes.NewReader(out))
	for _, c := range cases {
		var got struct {
			Number             int64
			Message, Formatted string
		}
		if err := replies.Decode(&got); err != nil {
			t.Fatal(err)
		}
		n, err := strconv.ParseInt(c.text, c.base, c.bits)
		var message string
		if err != nil {
			message = err.Error()
		}
		if got.Number != n || got.Message != message {
			t.Fatalf("ParseInt(%q, %d, %d): got %d %q, want %d %q", c.text, c.base, c.bits, got.Number, got.Message, n, message)
		}
		if want := strconv.FormatInt(n, c.output); got.Formatted != want {
			t.Fatalf("FormatInt(%d, %d): got %q, want %q", n, c.output, got.Formatted, want)
		}
	}
}
