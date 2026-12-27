package endpoint

import (
	"fmt"
	"slices"
	"strings"

	"github.com/s4na/shifter/internal/mutations"
)

// Exec represents a single SQLite statement and its observable error paths.
// No schema, generated IDs, or row-existence checks are inferred from the verb.
type Exec struct {
	Input    *JSONInput  `json:"input,omitempty"`
	SQL      string      `json:"sql"`
	Bindings []Binding   `json:"bindings"`
	Failure  ErrorReply  `json:"failure"`
	Zero     *ErrorReply `json:"zero_rows,omitempty"`
}

type Binding struct {
	Path  string `json:"path,omitempty"`
	Field string `json:"field,omitempty"`
}

// A non-nil Message uses net/http.Error, including its trailing newline.
// A nil Message sends only a status.
type ErrorReply struct {
	Status  int     `json:"status"`
	Message *string `json:"message,omitempty"`
}

func (r ErrorReply) valid() bool { return r.Status >= 400 && r.Status <= 599 }

func validateExec(e Spec) error {
	x := e.Exec
	if x == nil || !mutations.SQLiteMutation(x.SQL, len(x.Bindings)) || e.SQL != "" || len(e.Args) > 0 || len(e.Fields) > 0 || e.ContentType != "" || e.Body != nil || e.Missing != nil || e.Failure != nil || e.FailureStatus != 0 || e.MissingStatus != 0 {
		return fmt.Errorf("expected one parameterized SQLite write")
	}
	if e.Status < 200 || e.Status >= 300 || !x.Failure.valid() || x.Zero != nil && !x.Zero.valid() {
		return fmt.Errorf("invalid SQL write response")
	}
	switch e.Route.Method {
	case "POST", "PUT", "PATCH", "DELETE":
	default:
		return fmt.Errorf("expected a write method")
	}
	keys, err := x.Input.keys()
	if err != nil {
		return err
	}
	parts := strings.Split(e.Route.Path, "/")
	for _, arg := range x.Bindings {
		if arg.Field != "" {
			if arg.Path != "" || !keys[arg.Field] {
				return fmt.Errorf("invalid JSON field binding")
			}
			continue
		}
		if arg.Path == "" || !slices.Contains(parts, ":"+arg.Path) && !slices.Contains(parts, "*"+arg.Path) {
			return fmt.Errorf("unknown path parameter")
		}
	}
	return nil
}
