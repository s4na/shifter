package shifter_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/s4na/shifter"
)

func TestRoundTrip(t *testing.T) {
	const want = "-3 false 3\n6 false 0\n18 false 8\n21 true 10\n33 true 18\n36 false 20\n"
	for _, start := range []string{"go", "ruby"} {
		t.Run(start, func(t *testing.T) {
			path := "testdata/go/numbers.go"
			if start == "ruby" {
				path = "testdata/ruby/numbers.rb"
			}
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			lang := start
			for stage := range 3 {
				got := runNumbers(t, lang, src)
				if got != want {
					t.Fatalf("stage %d (%s): got %q, want %q", stage, lang, got, want)
				}
				t.Logf("stage %d (%s): 6 cases OK", stage, lang)
				if stage == 2 {
					break
				}
				if lang == "go" {
					src, err = shifter.ToRuby(src)
					lang = "ruby"
				} else {
					src, err = shifter.ToGo(src)
					lang = "go"
				}
				if err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func runNumbers(t *testing.T, lang string, src []byte) string {
	t.Helper()
	dir := t.TempDir()
	var cmd *exec.Cmd
	if lang == "go" {
		write(t, filepath.Join(dir, "numbers.go"), src)
		write(t, filepath.Join(dir, "main.go"), []byte(`package main
import "fmt"
func main() {
	for _, n := range []int{-3, 0, 4, 5, 9, 10} {
		fmt.Println(scale(n), active(n), price(n))
	}
}`))
		cmd = exec.CommandContext(t.Context(), "go", "run", "numbers.go", "main.go")
	} else {
		write(t, filepath.Join(dir, "numbers.rb"), src)
		cmd = exec.CommandContext(t.Context(), "ruby", "-r", "./numbers.rb", "-e",
			`[-3, 0, 4, 5, 9, 10].each { |n| puts [scale(n), active(n), price(n)].join(" ") }`)
	}
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return string(out)
}

func write(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestRejectUnsupported(t *testing.T) {
	for _, body := range []string{
		"func half(n int) int { return n / 2 }",
		"func mask(n int) int { return n & 2 }",
		"func apply(n int) int { println(n); return n }",
		"func use(n int) int { return use(n) }",
		"func end(n int) int { return n }",
		"func f(n int) bool { return n }",
	} {
		if code, err := shifter.ToRuby([]byte("package main\n" + body)); err == nil || code != nil {
			t.Errorf("unexpected conversion of %s: %s", body, code)
		}
	}
	for _, body := range []string{
		"n / 2", "n % 3", "n ** 2", "n && 2", "puts n; n", "true if n > 0",
		"if n > 0; 1; else; false; end", "other(n)", "n +",
	} {
		if code, err := shifter.ToGo([]byte("def calc(n)\n" + body + "\nend")); err == nil || code != nil {
			t.Errorf("unexpected conversion of %s: %s", body, code)
		}
	}
}

func TestBooleanOperators(t *testing.T) {
	src := []byte("def test(n)\n !(n == 0) || false\nend")
	code, err := shifter.ToGo(src)
	if err != nil || !strings.Contains(string(code), "func test(n int) bool") {
		t.Fatalf("%v: %s", err, code)
	}
}
