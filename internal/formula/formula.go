// Package formula translates a checked int64 input to JSON numbers and booleans.
// The wire form is a small postfix program. Source text is never evaluated.
package formula

import (
	"fmt"
	"regexp"
	"strconv"
)

type Object []Field
type Field struct {
	Name  string   `json:"name"`
	Steps []string `json:"steps"`
}

var key = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// Expressions validates names and stack shape before producing expressions.
// Operators work on int64 in both targets, even when ParseInt checked fewer bits.
// JSON map keys must already be in the order used by encoding/json.
func (o Object) Expressions(ruby bool) ([]string, error) {
	if len(o) == 0 || len(o) > 32 {
		return nil, fmt.Errorf("invalid calculation size")
	}
	var out []string
	last := ""
	for _, field := range o {
		if !key.MatchString(field.Name) || field.Name <= last {
			return nil, fmt.Errorf("invalid or unordered calculation key")
		}
		expr, ok := expression(field.Steps, ruby)
		if !ok {
			return nil, fmt.Errorf("invalid calculation")
		}
		out = append(out, expr)
		last = field.Name
	}
	return out, nil
}

func expression(steps []string, ruby bool) (string, bool) {
	if len(steps) > 63 {
		return "", false
	}
	var stack []string
	used := false
	for i, op := range steps {
		arithmetic := false
		switch op {
		case "x":
			used = true
			stack = append(stack, op)
			continue
		case "+", "-", "*":
			arithmetic = true
		case "==", "!=", "<", ">", "<=", ">=":
			if i != len(steps)-1 {
				return "", false
			}
		default:
			n, err := strconv.ParseInt(op, 10, 64)
			if err != nil || strconv.FormatInt(n, 10) != op {
				return "", false
			}
			if !ruby {
				// Keep a constant-only subexpression in the runtime int64 domain.
				op = "number(" + op + ")"
			}
			stack = append(stack, op)
			continue
		}
		n := len(stack)
		if n < 2 {
			return "", false
		}
		expr := "(" + stack[n-2] + " " + op + " " + stack[n-1] + ")"
		if ruby && arithmetic {
			expr = "signed64" + expr
		}
		stack = append(stack[:n-2], expr)
	}
	if !used || len(stack) != 1 {
		return "", false
	}
	return stack[0], true
}
