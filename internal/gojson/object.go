// Package gojson models the ordered fields of a JSON-encoded Go struct.
// Only the clock is evaluated by the generated server.
package gojson

import (
	"encoding/json"
	"regexp"
	"strings"
)

type Object []Field

type Field struct {
	Name    string          `json:"name"`
	Literal json.RawMessage `json:"literal,omitempty"`
	UTC     bool            `json:"utc,omitempty"`
}

var namePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
var integer = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)

func (o Object) Valid() bool {
	names := map[string]bool{}
	clock := false
	for _, f := range o {
		if !namePattern.MatchString(f.Name) || f.Name == "-" || names[f.Name] || f.UTC != (len(f.Literal) == 0) {
			return false
		}
		names[f.Name] = true
		if f.UTC {
			// Keyed struct literals can evaluate calls out of field order.
			if clock {
				return false
			}
			clock = true
			continue
		}
		v := string(f.Literal)
		if v != "true" && v != "false" && !integer.MatchString(v) && !(f.Literal[0] == '"' && json.Valid(f.Literal)) {
			return false
		}
	}
	return len(o) > 0
}

// Chunks keeps the original encoding/json field order, escaping and final
// newline. Insert one UTC RFC3339 timestamp between each pair of chunks.
// No sentinel string in a literal can become an expression.
func (o Object) Chunks() []string {
	var parts []string
	var b strings.Builder
	b.WriteByte('{')
	for i, f := range o {
		if i != 0 {
			b.WriteByte(',')
		}
		name, _ := json.Marshal(f.Name)
		b.Write(name)
		b.WriteByte(':')
		if !f.UTC {
			b.Write(f.Literal)
			continue
		}
		b.WriteByte('"')
		parts = append(parts, b.String())
		b.Reset()
		b.WriteByte('"')
	}
	b.WriteString("}\n")
	return append(parts, b.String())
}
