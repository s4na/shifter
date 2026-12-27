package library

import (
	_ "embed"
	"fmt"
	"go/ast"
	"maps"
	"slices"
	"strings"

	"github.com/s4na/shifter/internal/gorails/compiler/schema"
)

//go:embed templates.rb
var render string

func (p *Policy) CheckTemplate(sel *ast.SelectorExpr, call *ast.CallExpr) {
	if p.Config.Bundle.Pattern == "" && sel.Sel.Name != "ExecuteTemplate" {
		return
	}
	receiver := p.Result(sel.X, 0)
	if receiver != "*template.Template" {
		if sel.Sel.Name == "ExecuteTemplate" && p.Config.Bundle.Pattern != "" {
			p.Reject(sel, "expected a bound text template")
		}
		return
	}
	if p.Config.Bundle.Pattern == "" || sel.Sel.Name != "ExecuteTemplate" || call == nil || len(call.Args) != 3 || call.Ellipsis.IsValid() {
		p.Reject(sel, "unsupported template operation")
	}
	name, ok := literal(call.Args[1])
	parts, exists := p.Config.Bundle.Templates[name]
	if !ok || !exists {
		p.Reject(call, "expected a known template name")
	}
	typ := p.Result(call.Args[2], 0)
	for _, part := range parts {
		if part.Field != "" && !p.directString(typ, part.Field) {
			p.Reject(call, "expected a direct string field on a named struct value")
		}
	}
}

// Template lookup prefers a method over a promoted field. Restrict the
// data to a concrete value so a nil embedded pointer cannot erase output
// already written before the caller receives a template execution error.
func (p *Policy) directString(typ, name string) bool {
	st, ok := p.Named[typ].(*ast.StructType)
	if !ok || p.Named["string"] != nil {
		return false
	}
	for _, f := range st.Fields.List {
		for _, id := range f.Names {
			if id.Name == name {
				return p.Type(f.Type) == "string"
			}
		}
	}
	return false
}

// Never treat text as source. Emit byte-preserving literals in stable order.
func (p *Policy) TemplateRuntime() string {
	templates := p.Config.Bundle.Templates
	if len(templates) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(render)
	b.WriteString("\nclass ShiftedProgram\n  def load_text_templates\n    [TextTemplate.new({\n")
	for _, name := range slices.Sorted(maps.Keys(templates)) {
		fmt.Fprintf(&b, "      %s => [", schema.Quote(name))
		for _, part := range templates[name] {
			if part.Field == "" {
				fmt.Fprintf(&b, "%s,", schema.Quote(part.Text))
			} else {
				fmt.Fprintf(&b, "[%s],", schema.Quote(part.Field))
			}
		}
		b.WriteString("],\n")
	}
	b.WriteString("    }), nil]\n  end\nend\n")
	return b.String()
}
