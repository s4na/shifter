package endpoint

import (
	"fmt"
	"slices"
	"strings"
)

// GoInt64 is a path argument checked by strconv.ParseInt(text, 10, 64).
const GoInt64 = "go_int64"

// PathCheck records the order and response of each parse guard. SQL
// arguments can reference a checked value in any order, more than once.
type PathCheck struct {
	Bits    int        `json:"bits,omitempty"`
	Name    string     `json:"name"`
	Failure ErrorReply `json:"failure"`
}

func (e Spec) validateChecks() error {
	if len(e.PathChecks) > 0 && e.Kind != "one" && e.Kind != "list" && e.Kind != GoCalculation {
		return fmt.Errorf("unexpected path checks")
	}
	checked := map[string]bool{}
	parts := strings.Split(e.Route.Path, "/")
	for _, check := range e.PathChecks {
		if check.Name == "" || !slices.Contains(parts, ":"+check.Name) || !check.Failure.valid() {
			return fmt.Errorf("invalid Go path check")
		}
		if _, dup := checked[check.Name]; dup {
			return fmt.Errorf("duplicate Go path check")
		}
		if e.Kind == GoCalculation {
			switch check.Bits {
			case 8, 16, 32, 64:
			default:
				return fmt.Errorf("invalid signed integer width")
			}
		} else if check.Bits != 0 {
			return fmt.Errorf("unexpected path width")
		}
		checked[check.Name] = e.Kind == GoCalculation
	}
	for _, arg := range e.Args {
		if arg.Kind != GoInt64 {
			continue
		}
		if _, ok := checked[arg.Name]; !ok {
			return fmt.Errorf("unchecked Go integer argument")
		}
		checked[arg.Name] = true
	}
	for _, used := range checked {
		if !used {
			return fmt.Errorf("unused Go path check")
		}
	}
	return nil
}
