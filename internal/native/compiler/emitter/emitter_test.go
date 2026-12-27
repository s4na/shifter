package emitter

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"testing"

	"github.com/s4na/shifter/internal/source/ruby"
)

func TestEmitterKeepsLiteralBytesInsideGoStrings(t *testing.T) {
	// Include bytes significant to both parsers, comments and Go directives.
	const literal = "滴\"\\\n//go:build surprise\n}\nfunc extra() {}\n/*payload*/\x00"
	source := "# //go:generate fake\n def mark\n " + strconv.Quote(literal) + "\n end"
	reader := Source() + `
node = Prism.parse(JSON.parse(STDIN.read)).value.statements.body.first
puts JSON.generate(Function.new(nil, "").method_body("mark", node))
`
	got, err := ruby.Parse[string]("literal", reader, source)
	if err != nil {
		t.Fatal(err)
	}
	f, err := parser.ParseFile(token.NewFileSet(), "output.go", "package main\n"+got, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Comments) != 0 || len(f.Decls) != 1 {
		t.Fatal("source text escaped its literal")
	}
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING {
			s, err := strconv.Unquote(l.Value)
			if err != nil {
				t.Fatal(err)
			}
			found = found || s == literal
		}
		return true
	})
	if !found {
		t.Fatal("literal bytes changed")
	}
}
