package views

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

// Render consumes JSON-shaped values. Supply nested map[string]any and
// []any values, keeping instance variable prefixes such as "@item".
func (r Report) Render(name string, inputs map[string]any) ([]byte, error) {
	return r.RenderWith(name, inputs, nil)
}

func (r Report) RenderWith(name string, inputs map[string]any, resolve Resolver) ([]byte, error) {
	ctx := scope{views: r.Views, globals: inputs, locals: inputs, resolve: resolve}
	result, err := ctx.run(name)
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}

type scope struct {
	resolve         Resolver
	views           map[string]Node
	globals, locals map[string]any
	assigns         map[string]any
	stack           []string
}

func (s scope) run(name string) (any, error) {
	n, ok := s.views[name]
	if !ok || slices.Contains(s.stack, name) {
		return nil, fmt.Errorf("unknown or recursive view %q", name)
	}
	s.stack = append(s.stack, name)
	return s.eval(n)
}

func (s scope) eval(n Node) (any, error) {
	switch n.Op {
	case "local":
		if s.assigns != nil {
			return s.assigns[n.Name], nil
		}
		locals, ok := s.globals["local_assigns"].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("expected local_assigns map")
		}
		return locals[n.Name], nil
	case "merge":
		return s.merge(n.Parts)
	case "if", "unless":
		return s.branch(n)
	case "helper":
		return s.helper(n)
	case "object":
		return s.object(n)
	case "literal":
		if !json.Valid(n.Literal) {
			return nil, fmt.Errorf("invalid literal")
		}
		return n.Literal, nil
	}
	var value any
	var err error
	if n.Source != nil {
		value, err = s.eval(*n.Source)
	} else {
		value, err = s.lookup(n.Path)
	}
	if err != nil {
		return nil, err
	}
	switch n.Op {
	case "bind":
		if n.Item == nil {
			return nil, fmt.Errorf("missing local body")
		}
		return s.withLocal(n.Name, value).eval(*n.Item)
	case "suffix":
		text, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("expected string for interpolation")
		}
		return text + n.Name, nil
	case "select_partial":
		return s.selectPartial(n, value)
	case "list_or_empty":
		if !truthy(value) {
			return []any{}, nil
		}
		return value, nil
	case "concat":
		return s.concatenate(n, value)
	case "not":
		return !truthy(value), nil
	case "or", "and", "choice":
		return s.condition(n, value)
	case "member", "safe":
		if n.Op == "safe" && value == nil {
			return nil, nil
		}
		obj, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("expected object before %q", n.Name)
		}
		result, ok := obj[n.Name]
		if !ok {
			return nil, fmt.Errorf("missing input %q", n.Name)
		}
		return result, nil
	case "lookup":
		return value, nil
	case "partial":
		return s.partial(n, value)
	case "inline":
		if _, array := value.([]any); value != nil && !array {
			return s.partial(n, value)
		}
	case "array", "collection":
	default:
		return nil, fmt.Errorf("unsupported view operation %q", n.Op)
	}
	return s.array(n, value)
}

func (s scope) object(n Node) (any, error) {
	out := map[string]any{}
	for _, name := range slices.Sorted(maps.Keys(n.Fields)) {
		value, err := s.eval(n.Fields[name])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if _, skip := value.(omitted); !skip {
			out[name] = value
		}
	}
	return object(out), nil
}

func (s scope) lookup(path []string) (any, error) {
	if len(path) == 0 || path[0] == "" {
		return nil, fmt.Errorf("missing value path")
	}
	var value any = s.locals
	if _, local := s.locals[path[0]]; !local || path[0][0] == '@' {
		value = s.globals
	}
	for _, key := range path {
		object, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("expected object before %q", key)
		}
		value, ok = object[key]
		if !ok {
			return nil, fmt.Errorf("missing input %q", key)
		}
	}
	return value, nil
}

func (s scope) withLocal(key string, value any) scope {
	locals := map[string]any{}
	maps.Copy(locals, s.locals)
	locals[key] = value
	s.locals = locals
	return s
}

func (s scope) partial(n Node, value any) (any, error) {
	s.locals = map[string]any{n.Local: value}
	s.assigns = s.locals
	return s.run(n.View)
}

func (s scope) array(n Node, value any) (any, error) {
	if value == nil {
		return []any{}, nil
	}
	rows, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("expected list for %q", n.Path)
	}
	out := make([]any, 0, len(rows))
	for i, row := range rows {
		var err error
		var item any
		if n.Op == "array" {
			if n.Item == nil {
				return nil, fmt.Errorf("missing array item")
			}
			item, err = s.withLocal(n.Local, row).eval(*n.Item)
		} else {
			item, err = s.partial(n, row)
		}
		if err != nil {
			return nil, fmt.Errorf("item %d: %w", i, err)
		}
		if _, skip := item.(omitted); skip && n.Op == "array" {
			continue
		}
		out = append(out, item)
	}
	return out, nil
}
