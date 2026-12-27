package targets

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"testing"
)

// The missing import is intentional. No external packages are loaded during
// route discovery, and typed local selectors must still resolve.
func registrations(t *testing.T, source string) ([]*ast.File, *types.Info, []ast.Expr) {
	t.Helper()
	pos := token.NewFileSet()
	var files []*ast.File
	for _, part := range []string{`package sample
func printPage() {}
func unrelated() {}
func first(args ...func()) func() { return args[0] }
type paper struct{}
func (*paper) show() {}
type ink struct{}
func (ink) show() {}
func register(fn func()) {}
`, source} {
		f, err := parser.ParseFile(pos, "", part, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	info := &types.Info{
		Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{}, Types: map[ast.Expr]types.TypeAndValue{},
	}
	config := types.Config{Error: func(error) {}}
	config.Check("sample", pos, files, info)
	var handlers []ast.Expr
	for node := range ast.Preorder(files[1]) {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			continue
		}
		if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "register" {
			handlers = append(handlers, call.Args[0])
		}
	}
	return files, info, handlers
}

func TestResolveDirectReferences(t *testing.T) {
	files, info, handlers := registrations(t, `package sample
import h "net/http"
func routes(p *paper, i ink) {
 register(first(p.show, first((printPage), i.show, p.show)))
 register(h.HandlerFunc(printPage))
 register(unknown(first(i.show, printPage)))
 register(i.show)
 printPage := i.show
 register(printPage)
 register(unknown)
 register(first)
}`)
	fn := func(i int) *ast.FuncDecl { return files[0].Decls[i].(*ast.FuncDecl) }
	page, first, paper, ink := fn(0), fn(2), fn(4), fn(6)
	want := [][]*ast.FuncDecl{{first, paper, page, ink}, {page}, {first, ink, page}, {ink}, nil, nil, {first}}
	got := Resolve(files, info, handlers)
	if len(got) != len(want) {
		t.Fatalf("got %d groups, want %d", len(got), len(want))
	}
	for i, targets := range got {
		if !slices.Equal(targets, want[i]) {
			t.Fatalf("wrong declarations for registration %d", i+1)
		}
	}
}

func TestResolveLiterals(t *testing.T) {
	files, info, handlers := registrations(t, `package sample
var label string
func routes(note string) {
 register(func(){ unrelated(); local := label; _ = local })
 register(func(){ _ = note })
 register(first(func(){ _ = note }, printPage))
}`)
	lit := handlers[0].(*ast.FuncLit)
	handlers = append(handlers, lit)
	got := Resolve(files, info, handlers)
	if len(got) != 4 || len(got[0]) != 1 || len(got[1]) != 0 || len(got[2]) != 2 || !slices.Equal(got[0], got[3]) {
		t.Fatalf("unexpected declarations for inline handlers: %v", got)
	}
	fn := got[0][0]
	if fn.Body != lit.Body || fn.Type != lit.Type || fn.Name != nil || fn.Pos() != lit.Pos() {
		t.Fatal("lost literal source location or binding")
	}
}
