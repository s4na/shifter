// Package templates translates a small HTML ERB grammar without running Ruby.
package templates

import (
	"errors"
	"fmt"
	"go/token"
	"regexp"
	"strings"
	"unicode/utf8"
)

type compiler struct {
	code   strings.Builder
	blocks []block
}

type block struct {
	local   string // Only an each block introduces a local.
	canElse bool
}

// Compile returns a Go function for a single template. The caller provides
// the strings import and the native view runtime in the generated package.
// A nil resolver disallows render. A partial must contain only literal text.
func Compile(source, identifier string, partial func(string) (string, error)) (string, error) {
	if !token.IsIdentifier(identifier) {
		return "", errors.New("invalid view identifier")
	}
	switch identifier {
	case "_", "init", "main", "string", "strings", "frame", "truth", "viewText":
		return "", errors.New("reserved view identifier")
	}
	if !utf8.ValidString(source) {
		return "", errors.New("invalid ERB encoding")
	}

	var c compiler
	var header strings.Builder
	fmt.Fprintf(&header, "func %s(c *frame) string {\nvar out strings.Builder\n", identifier)
	partials := map[string]int{}
	source = strings.ReplaceAll(source, "\r\n", "\n")
	line, atStart := 1, true
	for {
		left, rest, found := strings.Cut(source, "<%")
		if !found {
			c.literal(left)
			break
		}
		line += strings.Count(left, "\n")
		tag, right, closed := strings.Cut(rest, "%>")
		body, output := strings.CutPrefix(tag, "=")
		if !closed {
			return "", fmt.Errorf("unclosed ERB tag at line %d", line)
		}

		// With Rails' default trim mode a line containing just a control
		// tag contributes no indentation or newline. Output tags keep both.
		start := strings.LastIndexByte(left, '\n') + 1
		standalone := !output && (atStart || start > 0) && strings.Trim(left[start:], " \t") == ""
		atStart = false
		if standalone {
			if next, ok := strings.CutPrefix(strings.TrimLeft(right, " \t"), "\n"); ok {
				left, right, atStart = left[:start], next, true
			}
		}
		c.literal(left)
		body = strings.Trim(body, " \t")
		if match := render.FindStringSubmatch(body); output && match != nil {
			if partial == nil || match[1] != match[3] || c.expression("render") != "" {
				return "", fmt.Errorf("unsupported render at line %d", line)
			}
			// Declare each literal once at function scope, including when
			// its first occurrence is inside a conditional or a loop.
			name := match[2]
			index, known := partials[name]
			if !known {
				text, err := partial(name)
				if err != nil {
					return "", err
				}
				if !utf8.ValidString(text) || strings.Contains(text, "<%") {
					return "", fmt.Errorf("unsupported partial at line %d", line)
				}
				index = len(partials)
				partials[name] = index
				fmt.Fprintf(&header, "const partial%d = %q\n", index, strings.ReplaceAll(text, "\r\n", "\n"))
			}
			// A render returns safe HTML and keeps output-tag whitespace.
			fmt.Fprintf(&c.code, "out.WriteString(partial%d)\n", index)
		} else if !c.emit(body, output) {
			return "", fmt.Errorf("unsupported ERB tag at line %d", line)
		}
		if atStart {
			line++
		}
		source = right
	}
	if len(c.blocks) != 0 {
		return "", errors.New("unclosed ERB block")
	}
	c.code.WriteString("return out.String()\n}\n")
	return header.String() + c.code.String(), nil
}

func (c *compiler) literal(text string) {
	if text != "" {
		fmt.Fprintf(&c.code, "out.WriteString(%q)\n", text)
	}
}

var (
	render    = regexp.MustCompile(`^render[ \t]+(["'])((?:[a-z][a-z0-9_]*/)+[a-z][a-z0-9_]*)(["'])$`)
	condition = regexp.MustCompile(`^(if|unless)[ \t]+(.+)$`)
	iteration = regexp.MustCompile(`^(.+)\.each[ \t]+do[ \t]*\|[ \t]*([a-z][a-zA-Z0-9_]*)[ \t]*\|$`)
	read      = regexp.MustCompile(`^(@?[a-z][a-zA-Z0-9_]*)(?:\.([a-z][a-zA-Z0-9_]*))?$`)
)

func (c *compiler) emit(body string, output bool) bool {
	if output {
		value := c.expression(body)
		if value == "" {
			return false
		}
		fmt.Fprintf(&c.code, "out.WriteString(viewText(%s))\n", value)
		return true
	}
	depth := len(c.blocks)
	switch body {
	case "end":
		if depth == 0 {
			return false
		}
		c.blocks = c.blocks[:depth-1]
		c.code.WriteString("}\n")
		return true
	case "else":
		if depth == 0 || !c.blocks[depth-1].canElse {
			return false
		}
		c.blocks[depth-1].canElse = false
		c.code.WriteString("} else {\n")
		return true
	}
	if depth >= 64 {
		return false
	}
	if match := condition.FindStringSubmatch(body); match != nil {
		value := c.expression(match[2])
		if value == "" {
			return false
		}
		negate := ""
		if match[1] == "unless" {
			negate = "!"
		}
		fmt.Fprintf(&c.code, "if %struth(%s) {\n", negate, value)
		c.blocks = append(c.blocks, block{canElse: true})
		return true
	}
	if match := iteration.FindStringSubmatch(body); match != nil {
		value := c.expression(match[1])
		if value == "" || rubyKeyword(match[2]) {
			return false
		}
		fmt.Fprintf(&c.code, "for _, item%d := range c.viewItems(%s) {\n_ = item%d\n", depth, value, depth)
		c.blocks = append(c.blocks, block{local: match[2]})
		return true
	}
	return false
}

func (c *compiler) expression(text string) string {
	match := read.FindStringSubmatch(text)
	if match == nil {
		return ""
	}
	name, field := match[1], match[2]
	switch name {
	case "@output_buffer", "@virtual_path", "@current_template", "@view_renderer", "@lookup_context", "@view_flow":
		return ""
	}
	var value string
	if strings.HasPrefix(name, "@") {
		value = fmt.Sprintf("c.get(%q)", name)
	} else {
		for i := len(c.blocks) - 1; i >= 0; i-- {
			if c.blocks[i].local == name {
				value = fmt.Sprintf("item%d", i)
				break
			}
		}
	}
	if value == "" || field == "" {
		return value
	}
	// Reject explicit effects and output filters up front. A field is
	// never a method call: viewField must verify it is a loaded column.
	switch field {
	case "html_safe", "raw", "sanitize", "escape_once", "to_s", "to_json", "as_json", "inspect",
		"upcase", "downcase", "strip", "freeze", "class", "send", "public_send", "system",
		"eval", "instance_eval", "class_eval",
		"save", "delete", "delete_all", "destroy", "destroy_all", "reload", "touch",
		"update", "update_all", "create", "insert", "upsert", "clear", "pop", "shift":
		return ""
	}
	return fmt.Sprintf("c.viewField(%s, %q)", value, field)
}

func rubyKeyword(name string) bool {
	switch name {
	case "alias", "and", "begin", "break", "case", "class", "def", "do",
		"else", "elsif", "end", "ensure", "false", "for", "if", "in", "module",
		"next", "nil", "not", "or", "redo", "rescue", "retry", "return", "self",
		"super", "then", "true", "undef", "unless", "until", "when", "while", "yield":
		return true
	}
	return false
}
