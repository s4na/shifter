package views

import (
	"fmt"
	"slices"
)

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

func truthy(v any) bool { return v != nil && v != false }

func (s scope) test(node Node) (bool, error) {
	if node.Source != nil && len(node.Checks) == 0 {
		value, err := s.eval(*node.Source)
		return truthy(value), err
	}
	if len(node.Checks) == 0 || node.Source != nil {
		return false, fmt.Errorf("expected one conditional input")
	}
	for _, path := range node.Checks {
		value, err := s.lookup(path)
		if err != nil || !truthy(value) {
			return false, err
		}
	}
	return true, nil
}

func (s scope) branch(node Node) (any, error) {
	if node.Item == nil {
		return nil, fmt.Errorf("missing conditional branch")
	}
	matches, err := s.test(node)
	if err != nil {
		return nil, err
	}
	if matches == (node.Op == "if") {
		return s.eval(*node.Item)
	}
	if node.Fallback != nil {
		return s.eval(*node.Fallback)
	}
	return map[string]any{}, nil
}

// Concatenation creates a new sequence and never mutates caller-owned data.
func (s scope) concatenate(n Node, left any) (any, error) {
	a, ok := left.([]any)
	if !ok || n.Item == nil {
		return nil, fmt.Errorf("expected two lists")
	}
	right, err := s.eval(*n.Item)
	if err != nil {
		return nil, err
	}
	b, ok := right.([]any)
	if !ok {
		return nil, fmt.Errorf("expected a second list")
	}
	return slices.Concat(a, b), nil
}

// Only a reviewed branch can run. The key is never used as a file path.
func (s scope) selectPartial(n Node, value any) (any, error) {
	key, isString := value.(string)
	branch, known := n.Fields[key]
	if !isString || !known || branch.Op != "partial" || s.resolve == nil {
		return nil, fmt.Errorf("expected a known partial and a resolver")
	}
	allowed, err := s.resolve(Call{Name: "partial!", Arguments: []any{key}, Keywords: map[string]any{"view": branch.View}})
	if err != nil {
		return nil, err
	}
	if allowed != true {
		return nil, fmt.Errorf("partial was not approved")
	}
	return s.eval(branch)
}
