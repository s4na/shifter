package views

import "fmt"

// Empty builder blocks write no field or array element. At the top
// level and in a partial collection they still serialize as {}.
type omitted struct{}

func object(fields map[string]any) any {
	if len(fields) == 0 {
		return omitted{}
	}
	return fields
}

func (s scope) merge(parts []Node) (any, error) {
	out := map[string]any{}
	for _, part := range parts {
		value, err := s.eval(part)
		if err != nil {
			return nil, err
		}
		if _, skip := value.(omitted); skip {
			continue
		}
		fields, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("expected object from %s", part.Op)
		}
		for key, value := range fields {
			if _, exists := out[key]; exists {
				return nil, fmt.Errorf("duplicate output key %q", key)
			}
			out[key] = value
		}
	}
	return object(out), nil
}

func (s scope) branch(node Node) (any, error) {
	if len(node.Checks) == 0 || node.Item == nil {
		return nil, fmt.Errorf("missing conditional input")
	}
	truthy := true
	for _, path := range node.Checks {
		value, err := s.lookup(path)
		if err != nil {
			return nil, err
		}
		if value == nil || value == false {
			truthy = false
			break
		}
	}
	if truthy == (node.Op == "if") {
		return s.eval(*node.Item)
	}
	if node.Fallback != nil {
		return s.eval(*node.Fallback)
	}
	return map[string]any{}, nil
}
