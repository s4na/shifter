package goserver

import (
	"fmt"
	"strings"

	"github.com/s4na/shifter/internal/app/endpoint"
)

const enableExec = `
// HandlerWithWrites enables the converted statements on the caller's database.
// Configure foreign keys and access checks before serving requests.
func HandlerWithWrites(db *sql.DB)(http.Handler,error){
 return bindApplication(application{db:db,write:true})
}
`

func writeExec(b *strings.Builder, e endpoint.Spec) {
	x := e.Exec
	b.WriteString("if !app.write{w.WriteHeader(http.StatusServiceUnavailable);return}\n")
	keys := decodeInput(b, x.Input)
	var args []string
	for _, binding := range x.Bindings {
		if binding.Field != "" {
			args = append(args, keys[binding.Field])
			continue
		}
		args = append(args, fmt.Sprintf("r.PathValue(%q)", binding.Path))
	}
	result := "_"
	if x.Zero != nil {
		result = "result"
	}
	fmt.Fprintf(b, "%s,err:=app.db.ExecContext(r.Context(),%q,%s)\n", result, x.SQL, strings.Join(args, ","))
	failure := goFailure(x.Failure)
	fmt.Fprintf(b, "if err!=nil{%s;return}\n", failure)
	if x.Zero != nil {
		fmt.Fprintf(b, "n,err:=result.RowsAffected();if err!=nil{%s;return};if n==0{%s;return}\n", failure, goFailure(*x.Zero))
	}
	fmt.Fprintf(b, "w.WriteHeader(%d)\n", e.Status)
}

func goFailure(reply endpoint.ErrorReply) string {
	if reply.Message != nil {
		return fmt.Sprintf("http.Error(w,%q,%d)", *reply.Message, reply.Status)
	}
	return fmt.Sprintf("w.WriteHeader(%d)", reply.Status)
}
