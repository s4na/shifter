package formula_test

import (
	"github.com/s4na/shifter/internal/formula"
	"testing"
)

func TestClosedVocabulary(t *testing.T) {
	for _, steps := range [][]string{nil, {"-0", "x", "+"}, {"1"}, {"1", "x"}, {"x", "+"}, {"x", "0", ">", "x", "+"}, {"x", "01", "*"}, {"x", "9223372036854775808", "+"}, {"x", "value()", "+"}, {"x", "1", "/"}} {
		if _, err := (formula.Object{{Name: "total", Steps: steps}}).Expressions(false); err == nil {
			t.Errorf("accepted %q", steps)
		}
	}
	for _, names := range [][]string{{""}, {"b", "a"}, {"a", "a"}, {"#{1}"}} {
		var obj formula.Object
		for _, name := range names {
			obj = append(obj, formula.Field{Name: name, Steps: []string{"x"}})
		}
		if _, err := obj.Expressions(true); err == nil {
			t.Errorf("accepted keys %q", names)
		}
	}
}
