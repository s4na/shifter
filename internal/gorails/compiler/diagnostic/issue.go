// Package diagnostic keeps locations separate from source-sensitive compiler errors.
package diagnostic

import (
	"fmt"
	"go/token"
)

type Issue struct {
	At     token.Pos
	Line   int
	Reason string
}

func (e Issue) Error() string {
	if e.Line == 0 {
		return e.Reason
	}
	return fmt.Sprintf("unsupported Go at line %d: %s", e.Line, e.Reason)
}

// Catch converts known translation failures, leaving other panics visible.
func Catch(err *error) {
	if r := recover(); r != nil {
		issue, ok := r.(Issue)
		if !ok {
			panic(r)
		}
		*err = issue
	}
}
