package views

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

// Symbol distinguishes a Ruby symbol from a string in a reviewed call.
type Symbol string

func (s scope) operands(n Node) ([]any, map[string]any, error) {
	args := make([]any, 0, len(n.Operands))
	for _, arg := range n.Operands {
		value, err := s.operand(arg)
		if err != nil {
			return nil, nil, err
		}
		args = append(args, value)
	}
	named := map[string]any{}
	for _, key := range slices.Sorted(maps.Keys(n.Named)) {
		value, err := s.operand(n.Named[key])
		if err != nil {
			return nil, nil, err
		}
		named[key] = value
	}
	return args, named, nil
}

// Operands use the caller's data and explicitly allowed resolvers. No
// default implementation of application methods or operators is assumed.
func (s scope) operand(n Node) (any, error) {
	switch n.Op {
	case "symbol":
		return Symbol(n.Name), nil
	case "literal":
		var value any
		dec := json.NewDecoder(bytes.NewReader(n.Literal))
		dec.UseNumber()
		if err := dec.Decode(&value); err != nil {
			return nil, err
		}
		return value, nil
	case "lookup", "helper":
		return s.eval(n)
	case "arguments":
		items := []any{}
		for _, item := range n.Operands {
			if item.Op != "spread" {
				value, err := s.operand(item)
				if err != nil {
					return nil, err
				}
				items = append(items, value)
				continue
			}
			if item.Item == nil {
				return nil, fmt.Errorf("missing spread argument")
			}
			value, err := s.operand(*item.Item)
			if err != nil {
				return nil, err
			}
			values, ok := value.([]any)
			if !ok {
				return nil, fmt.Errorf("expected array to expand")
			}
			items = append(items, values...)
		}
		return items, nil
	}
	return nil, fmt.Errorf("invalid helper operand %q", n.Op)
}
