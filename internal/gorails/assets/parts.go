package assets

import (
	"bytes"
	"errors"
	"go/token"
	"strings"
	"text/template/parse"
	"unicode/utf8"
)

var unsupported = errors.New("expected plain text and exported field actions")

func parts(data []byte) ([]Part, error) {
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, errors.New("expected UTF-8 text")
	}
	// Reject control structures and nested expressions before the recursive
	// parser sees them. Leave field syntax and whitespace trimming to Go.
	text := string(data)
	for rest := text; ; {
		_, start, found := strings.Cut(rest, "{{")
		if !found {
			break
		}
		action, tail, closed := strings.Cut(start, "}}")
		if !closed || !strings.HasPrefix(strings.TrimLeft(action, "- \t\r\n"), ".") || strings.ContainsAny(action, "(\"'`") {
			return nil, unsupported
		}
		rest = tail
	}
	trees, err := parse.Parse("body", text, "", "")
	if err != nil || len(trees) != 1 {
		return nil, unsupported
	}
	out := []Part{}
	for _, node := range trees["body"].Root.Nodes {
		switch n := node.(type) {
		case *parse.TextNode:
			out = append(out, Part{Text: string(n.Text)})
		case *parse.ActionNode:
			p := n.Pipe
			if len(p.Decl) != 0 || len(p.Cmds) != 1 || len(p.Cmds[0].Args) != 1 {
				return nil, unsupported
			}
			field, ok := p.Cmds[0].Args[0].(*parse.FieldNode)
			if !ok || len(field.Ident) != 1 || !token.IsIdentifier(field.Ident[0]) || !token.IsExported(field.Ident[0]) {
				return nil, unsupported
			}
			out = append(out, Part{Field: field.Ident[0]})
		default:
			return nil, unsupported
		}
	}
	return out, nil
}
