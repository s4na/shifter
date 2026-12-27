package endpoint

import (
	"fmt"
	"regexp"
	"strings"
)

// JSONInput models a flat Go struct, including unbound fields that can
// reject the entire request. A missing pointer binds SQL NULL.
type JSONInput struct {
	Fields  []Field    `json:"fields"`
	Strict  bool       `json:"strict,omitempty"`
	Failure ErrorReply `json:"failure"`
}

var inputKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

func (in *JSONInput) keys() (map[string]bool, error) {
	names := map[string]bool{}
	if in == nil {
		return names, nil
	}
	if len(in.Fields) == 0 || !in.Failure.valid() {
		return nil, fmt.Errorf("invalid JSON input")
	}
	folded := map[string]bool{}
	for _, field := range in.Fields {
		key := strings.ToLower(field.Name)
		if !inputKey.MatchString(field.Name) || folded[key] {
			return nil, fmt.Errorf("invalid or ambiguous JSON input key")
		}
		names[field.Name], folded[key] = true, true
		switch field.Kind {
		case "string", "integer", "boolean":
		default:
			return nil, fmt.Errorf("unsupported JSON input type")
		}
	}
	return names, nil
}
