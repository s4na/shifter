package schema

import (
	"errors"
	"strings"
)

// Field searches each embedding depth before considering deeper fields.
// A type reached by several shortest paths is ambiguous even when all
// those paths lead to exactly the same declaration.
func (t Table) Field(typ, key string) (string, error) {
	level := map[string]bool{typ: false}
	seen := make(map[string]bool)
	for len(level) != 0 {
		next := make(map[string]bool)
		found := ""
		for owner, multiple := range level {
			if seen[owner] {
				continue
			}
			seen[owner] = true
			row, err := t.structType(owner)
			if err != nil {
				return "", err
			}
			if row == nil {
				continue
			}
			for _, f := range row.fields {
				if f.name == key {
					if found != "" || multiple {
						return "", errors.New("ambiguous promoted field")
					}
					found = f.typ
				}
				if f.embedded {
					_, repeated := next[f.typ]
					next[f.typ] = repeated || multiple
				}
			}
		}
		if found != "" {
			return found, nil
		}
		level = next
	}
	return "", nil
}

func (t Table) structType(typ string) (*Record, error) {
	name, err := t.Underlying(typ)
	if err != nil {
		return nil, err
	}
	if base, pointer := strings.CutPrefix(name, "*"); pointer {
		name, err = t.Underlying(base)
	}
	return t[name], err
}
