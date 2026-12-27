package values

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Check generated programs independently of the compiler, database or HTTP.
func TestGeneratedValues(t *testing.T) {
	dir := t.TempDir()
	files := Files()
	files["go.mod"] = []byte("module example.invalid/values\n\ngo 1.26\n")
	files["values_test.go"] = []byte(examples)
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("go", "test", "-count=1", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
}

const examples = `package main

import (
	"math"
	"strings"
	"testing"
)

type klass string
type frame struct{}
type block func(...any) any

func raise(name string) { panic(name) }
func arg(args []any, i int) any {
	if i >= len(args) {
		return nil
	}
	return args[i]
}

func (c *frame) send(x any, name string, args []any, b block) any {
	return call(x, name, args...)
}

func (c *frame) asList(x any) (*list, bool) {
	items, ok := x.(*list)
	return items, ok
}

func call(x any, name string, args ...any) any {
	value, ok := new(frame).primitive(x, name, args, nil)
	if !ok {
		panic("unsupported: " + name)
	}
	return value
}

func failure(t *testing.T, reason string, work func()) {
	t.Helper()
	defer func() {
		if actual := recover(); actual != reason {
			t.Errorf("got %v, want %s", actual, reason)
		}
	}()
	work()
}

func TestJSON(t *testing.T) {
	raw := "{\"z\":[true,false,null,4.0],\"a\":\"<>&\u2028\\n\\u0000\",\"n\":-9223372036854775808}"
	value := call(klass("JSON"), "parse", raw)
	if actual := call(klass("JSON"), "generate", value); actual != raw {
		t.Fatal(actual)
	}
	if call(call(value, "dig", "z", int64(-1)), "is_a?", klass("Integer")) != false {
		t.Fatal("float")
	}
	if call(call(value, "[]", "n"), "is_a?", klass("Integer")) != true {
		t.Fatal("integer")
	}
	for _, invalid := range []string{
		"true false", "9223372036854775808", "\"\\ud800\"", "\"\\udc00\"", "\"\xff\"",
		"{\"a\":1,\"\\u0061\":2}", "{\"a\":{\"b\":1,\"b\":2}}",
	} {
		failure(t, "JSON::ParserError", func() { parseJSON(invalid) })
	}
	got := call(klass("JSON"), "parse", "{\"z\":1,\"a\":2,\"z\":3}", hash(sym("allow_duplicate_key"), true))
	if jsonText(got) != "{\"z\":3,\"a\":2}" {
		t.Fatal(jsonText(got))
	}
	if parseJSON("\"\\ud83d\\ude03\"") != "😃" || parseJSON("\"\\\\ud800\"") != "\\ud800" {
		t.Fatal("escapes")
	}
	failure(t, "JSON::NestingError", func() { parseJSON(strings.Repeat("[", 101) + strings.Repeat("]", 101)) })
	cycle := array()
	call(cycle, "<<", cycle)
	failure(t, "JSON::NestingError", func() { jsonText(cycle) })
}

func TestScalar(t *testing.T) {
	if !truth(int64(0)) || !truth("") || !truth(array()) || truth(nil) || truth(false) {
		t.Fatal("truth")
	}
	if got := call("\u0085　λ\u00a0", "gsub", regex("\\A[[:space:]]+|[[:space:]]+\\z"), ""); got != "λ" {
		t.Fatal(got)
	}
	if call("λ", "bytesize") != int64(2) || call("λ", "length") != int64(1) {
		t.Fatal("UTF-8")
	}
	if call("　\n", "presence") != nil || call(int64(0), "present?") != true || str(nil) != "" {
		t.Fatal("presence")
	}
	if call(" -2_5__3", "to_i") != int64(-25) || call("⛄", "to_i") != int64(0) {
		t.Fatal("to_i")
	}
	if call("az5\n", "match?", regex("\\A[a-z]+\\d\\z")) != false {
		t.Fatal("anchor")
	}
	if call(int64(-7), "/", int64(3)) != int64(-3) || call(int64(7), "%", int64(-3)) != int64(-2) {
		t.Fatal("floor")
	}
	if call(int64(3), "between?", int64(1), int64(3)) != true || call(int64(3), "<=", int64(2)) != false {
		t.Fatal("bounds")
	}
	failure(t, "ZeroDivisionError", func() { call(int64(1), "/", int64(0)) })
	failure(t, "RangeError", func() { call(int64(math.MinInt64), "/", int64(-1)) })
	failure(t, "RangeError", func() { call(int64(math.MinInt64), "*", int64(-1)) })
	failure(t, "RangeError", func() { call(int64(math.MaxInt64), "+", int64(1)) })
	failure(t, "RangeError", func() { call(int64(math.MinInt64), "-", int64(1)) })
}

func TestBlockVisitsAppendedElements(t *testing.T) {
	for _, tc := range []struct{ method, visited, result string }{
		{"each", "[4,6,8,10]", "[4,6,8,10]"},
		{"each_with_index", "[4,6,8,10]", "[4,6,8,10]"},
		{"map", "[4,6,8,10]", "[8,12,16,20]"},
		{"filter_map", "[4,6,8,10]", "[8,12,16,20]"},
		{"flat_map", "[4,6,8,10]", "[8,12,16,20]"},
		{"select", "[4,6,8,10]", "[8]"},
		{"reject", "[4,6,8,10]", "[4,6,10]"},
		{"index_by", "[4,6,8,10]", "{\"8\":4,\"12\":6,\"16\":8,\"20\":10}"},
		{"to_h", "[4,6,8,10]", "{\"4\":8,\"6\":12,\"8\":16,\"10\":20}"},
		{"any?", "[4,6,8]", "true"},
		{"all?", "[4,6,8]", "false"},
		{"none?", "[4,6,8]", "false"},
		{"sum", "[4,6,8,10]", "56"},
	} {
		t.Run(tc.method, func(t *testing.T) {
			xs, visited := array(int64(4)), array()
			result, ok := new(frame).primitive(xs, tc.method, nil, func(args ...any) any {
				n := args[0].(int64)
				call(visited, "<<", n)
				if n < 10 {
					call(xs, "<<", n+2)
				}
				switch tc.method {
				case "any?", "none?", "select", "reject":
					return n == 8
				case "all?":
					return n < 8
				case "to_h":
					return array(n, 2*n)
				}
				return 2*n
			})
			if !ok || jsonText(xs) != "[4,6,8,10]" || jsonText(visited) != tc.visited || jsonText(result) != tc.result {
				t.Fatalf("list %s, visited %s, result %s", jsonText(xs), jsonText(visited), jsonText(result))
			}
			if (tc.method == "each" || tc.method == "each_with_index") && result != xs {
				t.Fatal("must return the same list")
			}
		})
	}
}

func TestListAccess(t *testing.T) {
	xs := array(int64(10), int64(20), int64(30))
	for _, tc := range []struct{ start, length int64; want string }{
		{0,2,"[10,20]"}, {-1,2,"[30]"}, {-3,1,"[10]"}, {-4,0,"null"},
		{2,0,"[]"}, {3,4,"[]"}, {4,0,"null"}, {0,-1,"null"},
		{1,math.MaxInt64,"[20,30]"}, {math.MinInt64,1,"null"},
	} {
		for _, method := range []string{"[]", "slice"} {
			if got := jsonText(call(xs, method, tc.start, tc.length)); got != tc.want {
				t.Errorf("%s(%d,%d) = %s, want %s", method, tc.start, tc.length, got, tc.want)
			}
		}
	}
	if call(xs, "[]", int64(-1)) != int64(30) || call(xs, "slice", int64(3)) != nil ||
		call(xs, "fetch", int64(4), false) != false {
		t.Fatal("single item and fallback")
	}
	part := call(xs, "[]", int64(0), int64(2))
	call(part, "<<", int64(40))
	if jsonText(xs) != "[10,20,30]" || jsonText(part) != "[10,20,40]" {
		t.Fatal("slice storage must be independent")
	}
	failure(t, "ArgumentError", func(){ call(xs, "[]", int64(0), int64(1), int64(2)) })
	failure(t, "ArgumentError", func(){ call(hash("a", true), "[]", "a", "b") })
	failure(t, "TypeError", func(){ call(xs, "[]", int64(0), "1") })
}

func TestListAssign(t *testing.T) {
	items := array(int64(3))
	if call(items, "[]=", int64(-1), false) != false || call(items, "[]=", int64(2), "x") != "x" ||
		jsonText(items) != "[false,null,\"x\"]" {
		t.Fatal("single item assignment")
	}
	failure(t, "IndexError", func(){ call(items, "[]=", int64(math.MinInt64), nil) })
	failure(t, "TypeError", func(){ call(items, "[]=", "0", nil) })
	for _, args := range [][]any{
		{int64(1<<19), true}, {int64(math.MaxInt64), true}, {int64(0), int64(2), true},
	} {
		if _, ok := new(frame).primitive(items, "[]=", args, nil); ok || len(*items) != 3 {
			t.Fatalf("accepted unsupported assignment: %v", args)
		}
	}
	if call(items, "[]=", int64(1<<19-1), true) != true || len(*items) != 1<<19 {
		t.Fatal("last supported index")
	}
}

func TestCollections(t *testing.T) {
	d := hash("a", false, sym("a"), nil)
	if call(d, "fetch", sym("a"), true) != nil || call(d, "fetch", "a", true) != false {
		t.Fatal("typed keys")
	}
	failure(t, "KeyError", func() { call(d, "fetch", "b") })
	failure(t, "JSON::GeneratorError", func() { jsonText(d) })
	failure(t, "FrozenError", func() { call(call(d, "freeze"), "[]=", "a", true) })
	values := array(int64(8))
	if call(values, "<<", int64(2)) != values || call(values, "any?") != true || call(values, "min") != int64(2) {
		t.Fatal("append")
	}
	c := new(frame)
	if _, ok := c.primitive(array(array(array(), false)), "to_h", nil, nil); ok {
		t.Fatal("unsupported hash key")
	}
	index, ok := c.primitive(values, "index_by", nil, func(a ...any) any { return a[0] })
	if !ok || call(index, "fetch", int64(2)) != int64(2) || call(index, "fetch", int64(9), false) != false {
		t.Fatal("index")
	}
	items, ok := c.primitive(values, "map", nil, func(a ...any) any { return hash(sym("n"), a[0]) })
	if !ok || jsonText(items) != "[{\"n\":8},{\"n\":2}]" {
		t.Fatal("map")
	}
	sum, ok := c.primitive(items, "sum", nil, func(a ...any) any { return call(a[0], "[]", sym("n")) })
	if !ok || sum != int64(10) {
		t.Fatal("sum")
	}
	first := hash("a", "A", "b", "B")
	merged := call(first, "merge", hash("b", "C", sym("d"), true))
	if jsonText(first) != "{\"a\":\"A\",\"b\":\"B\"}" || jsonText(merged) != "{\"a\":\"A\",\"b\":\"C\",\"d\":true}" {
		t.Fatal("merge")
	}
	if call(array(first), "==", array(hash("b", "B", "a", "A"))) != true || call(int64(0), "==", 0.0) != true {
		t.Fatal("equality")
	}
}
`
