package views

import (
	"fmt"
	"maps"
	"slices"
)

// Call carries evaluated data, never executable expressions. A resolver
// must explicitly allow the helpers its caller reviewed.
type Call struct {
	Name      string
	Method    bool
	Receiver  any
	Arguments []any
	Keywords  map[string]any
}

type Resolver func(Call) (any, error)

func (s scope) helper(n Node) (any, error) {
	if s.resolve == nil {
		return nil, fmt.Errorf("missing resolver for %q", n.Name)
	}
	call := Call{Name: n.Name, Method: len(n.Path) > 0, Keywords: map[string]any{}}
	if call.Method {
		receiver, err := s.lookup(n.Path)
		if err != nil {
			return nil, err
		}
		call.Receiver = receiver
	}
	for _, path := range n.Args {
		value, err := s.lookup(path)
		if err != nil {
			return nil, err
		}
		call.Arguments = append(call.Arguments, value)
	}
	for _, key := range slices.Sorted(maps.Keys(n.Keywords)) {
		value, err := s.lookup(n.Keywords[key])
		if err != nil {
			return nil, err
		}
		call.Keywords[key] = value
	}
	if len(n.Operands)+len(n.Named) > 0 {
		args, named, err := s.operands(n)
		if err != nil {
			return nil, err
		}
		call.Arguments, call.Keywords = args, named
	}
	return s.resolve(call)
}

func (s scope) condition(n Node, value any) (any, error) {
	truthy := value != nil && value != false
	if n.Op == "and" && !truthy || n.Op == "or" && truthy {
		return value, nil
	}
	branch := n.Item
	if n.Op == "choice" && !truthy {
		branch = n.Fallback
	}
	if branch == nil {
		return nil, fmt.Errorf("missing conditional branch")
	}
	return s.eval(*branch)
}
