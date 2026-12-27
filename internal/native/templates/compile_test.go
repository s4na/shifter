package templates

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

func TestCompileHTML(t *testing.T) {
	const input = "<h1>\"光\" <%= @title %></h1>\r\n" +
		"  <% if @row %> \n" +
		"\t<%= @row.name %>\n" +
		"  <% else %>\n" +
		"  <% unless @hidden %>none<% end %>\n" +
		"  <% end %>\n"
	got, err := Compile(input, "view1", nil)
	if err != nil {
		t.Fatal(err)
	}
	// Control lines are trimmed, while inline text and output lines retain
	// their whitespace. Every dynamic value passes through viewText once.
	const want = `out.WriteString("<h1>\"光\" ")
out.WriteString(viewText(c.get("@title")))
out.WriteString("</h1>\n")
if truth(c.get("@row")) {
out.WriteString("\t")
out.WriteString(viewText(c.viewField(c.get("@row"), "name")))
out.WriteString("\n")
} else {
out.WriteString("  ")
if !truth(c.get("@hidden")) {
out.WriteString("none")
}
out.WriteString("\n")
}`
	if !strings.Contains(got, want) {
		t.Fatalf("unexpected view:\n%s", got)
	}
}

func TestCompileEachScope(t *testing.T) {
	// Reusing both the runtime name and a local from an outer loop must
	// leave the frame and the outer loop variable accessible after end.
	const input = `<% @groups.each do |c| %>
<% c.each do |c| %><%= c.name %><% end %>
<%= c %><%= @footer %>
<% end %>`
	got, err := Compile(input, "nested", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []string{
		`range c.viewItems(c.get("@groups"))`, `range c.viewItems(item0)`,
		`viewText(c.viewField(item1, "name"))`, `viewText(item0)`, `viewText(c.get("@footer"))`,
	} {
		if !strings.Contains(got, fragment) {
			t.Fatalf("missing %s in:\n%s", fragment, got)
		}
	}
}

func TestLiteralCannotIntroduceGoDeclarations(t *testing.T) {
	got, err := Compile("\\`\")\n}\nfunc injected() { //\n<%= @name %>", "page", nil)
	if err != nil {
		t.Fatal(err)
	}
	file, err := parser.ParseFile(token.NewFileSet(), "", "package main\n"+got, 0)
	if err != nil || len(file.Decls) != 1 || file.Scope.Lookup("page") == nil {
		t.Fatalf("expected one view declaration: %v\n%s", err, got)
	}
}

func TestCompileRefusesUnsupportedTags(t *testing.T) {
	for _, input := range []string{
		"\xff", "<%", "<%= @name", "<%= %>", "<% = @name %>", "<%# comment %>",
		"<%%= @name %>", "<%== @name %>", "<%= @name -%>", "<%= @name =%>",
		"<%= raw @name %>", "<%= @name.html_safe %>", "<%= @name.upcase %>", "<%= @row.delete %>",
		"<%= @row.destroy! %>", "<%= @rows.delete_all %>", "<%= @row.send(:title) %>",
		"<% @row.save %>", "<%= @row.name.upcase %>", "<%= @row.name() %>",
		"<% if @show; side_effect %><% end %>", "<%= @name %><% return %>",
		"<% if @show %>a<% else %>b<% else %>c<% end %>", "<% unless @show %>",
		"<% end %>", "<% else %>", "<% if @show %><% elsif @other %><% end %>",
		"<% @rows.each do |r| %><% else %><% end %>",
		"<% @rows.each do |r| %><% end %><%= r.name %>",
		"<% @rows.each do |nil| %><%= nil %><% end %>",
		"<% @rows.each do |a, b| %><% end %>", "<%= @rows.each do |r| %><% end %>",
		"<%= current_user %>", "<%= @output_buffer %>", "<%= @_request %>",
		"<%= '<%= @name %>' %>", "<%# <%= @name %> %>", "<%= private_call() %>",
	} {
		got, err := Compile("private-input\n"+input, "privateIdentifier", nil)
		if err == nil || got != "" || strings.Contains(err.Error(), "private") {
			t.Errorf("expected no code and a source-free error for %q: %q, %v", input, got, err)
		}
	}
}

func TestCompileRejectsInvalidIdentifiers(t *testing.T) {
	for _, name := range []string{"", "_", "init", "main", "func", "page(){}\nfunc injected"} {
		if got, err := Compile("hello", name, nil); err == nil || got != "" {
			t.Errorf("expected no generated declarations for %q", name)
		}
	}
}

func TestRejectUnsupportedPartialCalls(t *testing.T) {
	for _, tag := range []string{
		`<%= render "label" %>`, `<%= render "cards/_label" %>`, `<%= render "/cards/label" %>`,
		`<%= render "../cards/label" %>`, `<%= render "cards/../label" %>`, `<%= render "cards//label" %>`,
		`<%= render "cards/label.html" %>`, `<%= render "cards/#{@name}" %>`, `<%= render "cards/label' %>`,
		`<%= render "cards/label", name: @name %>`, `<%= render @card %>`, `<%= render partial: "cards/label" %>`,
		`<%= render "cards/label" -%>`, `<% render "cards/label" %>`, `<%== render "cards/label" %>`,
		`<% @items.each do |render| %><%= render "cards/label" %><% end %>`,
	} {
		got, err := Compile(tag, "page", func(string) (string, error) {
			t.Fatalf("unexpected lookup for %q", tag)
			return "", nil
		})
		if err == nil || got != "" {
			t.Fatalf("accepted unsupported partial call %q", tag)
		}
	}
}

func TestRejectNonliteralPartial(t *testing.T) {
	for _, text := range []string{"\xff", `<%= @name %>`, `<%= render "cards/label" %>`, `<%# comment %>`, `a<%`} {
		got, err := Compile(`<%= render "cards/label" %>`, "page", func(string) (string, error) { return text, nil })
		if err == nil || got != "" {
			t.Fatalf("accepted nonliteral partial %q", text)
		}
	}
}

func TestCompileReusesPartialAcrossBlocks(t *testing.T) {
	const call = `<%= render "shared/cards/note" %>`
	const text = `<strong>Card & "note"</strong>`
	source := "<% if @visible %>" + call + "<% end %>" + strings.Repeat(call, 10)
	code, err := Compile(source, "page", func(name string) (string, error) {
		if name != "shared/cards/note" {
			t.Fatalf("unexpected partial path %q", name)
		}
		return text, nil
	})
	if err != nil || strings.Count(code, "<strong>") != 1 {
		t.Fatalf("expected only one copy of the partial, got %q, %v", code, err)
	}
}
