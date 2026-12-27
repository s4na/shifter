package flows

import "slices"

// SplitInput separates a verified declaration from a following nil check.
// The caller proves that the spans cover two adjacent assignments. Both
// hooks remain mandatory, including on branches that do not run.
func (f *Flow) SplitInput(key, end, next, result string) bool {
	index := -1
	for i, h := range f.Hooks {
		if h.Key == next {
			return false
		}
		if h.Key == key && h.Kind == "nil" {
			index = i
		}
	}
	if index == -1 || result == "" || result == "_" || next == "" || end == "" {
		return false
	}
	if !splitStep(&f.Steps, key, next, result) {
		return false
	}
	f.Hooks[index].Key = next
	input := Hook{Kind: "input", Key: key, End: end, Result: result}
	f.Hooks = slices.Insert(f.Hooks, index, input)
	return true
}

func splitStep(steps *[]Step, key, next, result string) bool {
	for i := range *steps {
		step := &(*steps)[i]
		if step.Op == "nil" && step.Key == key {
			step.Key = next
			input := Step{Op: "input", Key: key, Result: result}
			*steps = slices.Insert(*steps, i, input)
			return true
		}
		if splitStep(&step.Then, key, next, result) || splitStep(&step.Else, key, next, result) {
			return true
		}
	}
	return false
}
