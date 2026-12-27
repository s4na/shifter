package views

import "maps"

// Resolve all possible keys after the partial graph has been checked for
// cycles. A conditional can use the same key in mutually exclusive arms.
// Two siblings must never write the same key, even through a partial.
type keyIndex map[string]map[string]bool

func (index keyIndex) outputKeys(node Node) (map[string]bool, bool) {
	keys := map[string]bool{}
	switch node.Op {
	case "object":
		for key := range node.Fields {
			keys[key] = true
		}
	case "partial":
		fields := index[node.View]
		return fields, fields != nil
	case "if", "unless":
		for _, branch := range []*Node{node.Item, node.Fallback} {
			if branch == nil {
				continue
			}
			possible, ok := index.outputKeys(*branch)
			if !ok {
				return nil, false
			}
			maps.Copy(keys, possible)
		}
	case "merge":
		for _, part := range node.Parts {
			possible, ok := index.outputKeys(part)
			if !ok {
				return nil, false
			}
			for key := range possible {
				if keys[key] {
					return nil, false
				}
				keys[key] = true
			}
		}
	default:
		return nil, false
	}
	return keys, true
}
