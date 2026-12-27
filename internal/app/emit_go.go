package app

import (
	_ "embed"
	"fmt"
	"go/format"
	"strings"
)

//go:embed server.go.txt
var goServer string

const driverImport = `"net/url"
"path/filepath"
_ "github.com/mattn/go-sqlite3"`

const openReadOnly = `name:=os.Getenv("SHIFTER_DB")
if name=="" {log.Fatal("set SHIFTER_DB to an existing SQLite file")}
path,err:=filepath.Abs(name)
if err!=nil{log.Fatal(err)}
info,err:=os.Stat(path)
if err!=nil || !info.Mode().IsRegular(){log.Fatal("expected a regular SQLite file")}
uri:=url.URL{Scheme:"file",Path:filepath.ToSlash(path),RawQuery:"mode=ro&_query_only=1"}
db,err=sql.Open("sqlite3",uri.String())
if err!=nil {log.Fatal(err)}
if err:=db.Ping();err!=nil{log.Fatal(err)}`

const goModule = "module example.invalid/translated\n\ngo 1.26\n"
const driverVersion = "github.com/mattn/go-sqlite3 v1.14.55"
const driverChecksums = driverVersion + " h1:U2ipyCnQu8LPVzG8ukhA10DbSje3G/Dr9NOV4oGd31g=\n" + driverVersion + "/go.mod h1:6JTjA44L93a0QCyJef5YvlPoKXntQPjzWv5gtm9sB6w=\n"

func emitGo(endpoints []Endpoint, files map[string][]byte, goOrigin bool) error {
	var bindings, actions strings.Builder
	database := false
	for i, e := range endpoints {
		fmt.Fprintf(&bindings, "case \"endpoint%d\":", i)
		if e.SQL != "" {
			database = true
			bindings.WriteString("if app.db==nil{return nil,errors.New(\"missing SQLite connection\")};")
		}
		fmt.Fprintf(&bindings, "return http.HandlerFunc(app.endpoint%d),nil\n", i)
		fmt.Fprintf(&actions, "\nfunc (app application) endpoint%d(w http.ResponseWriter,r *http.Request){\n", i)
		switch e.Kind {
		case "one", "list":
			writeRead(&actions, e, goOrigin)
		case "empty":
			fmt.Fprintf(&actions, "send(w,%d,%q,\"\")\n", e.Status, contentType(e))
		case "text":
			fmt.Fprintf(&actions, "send(w,%d,%q,%q)\n", e.Status, contentType(e), e.Body)
		case "json":
			fmt.Fprintf(&actions, "send(w,%d,%q,%q)\n", e.Status, contentType(e), bodyJSON(e.Body, goOrigin))
		}
		actions.WriteString("}\n")
	}
	mod := goModule
	imports, open := "", ""
	if database {
		mod += "\nrequire " + driverVersion + "\n"
		files["go.sum"] = []byte(driverChecksums)
		imports, open = driverImport, openReadOnly
	}
	suffix := ""
	if goOrigin {
		suffix = `+"\n"`
	}
	source := strings.NewReplacer("/* JSON suffix */", suffix, "// database imports", imports, "// bindings", bindings.String(), "// open database", open).Replace(goServer)
	data, err := format.Source([]byte(source + actions.String()))
	if err != nil {
		return err
	}
	files["main.go"] = data
	files["go.mod"] = []byte(mod)
	return nil
}

func writeRead(b *strings.Builder, e Endpoint, goOrigin bool) {
	var args, scan, vars, fields []string
	for _, a := range e.Args {
		v := fmt.Sprintf("r.PathValue(%q)", a.Name)
		switch a.Kind {
		case "rails_integer":
			v = "integerValue(" + v + ")"
		case "rails_boolean":
			v = "booleanValue(" + v + ")"
		}
		args = append(args, v)
	}
	types := map[string]string{"integer": "int64", "boolean": "bool", "float": "float64", "string": "string"}
	for i, f := range e.Fields {
		v := fmt.Sprintf("v%d", i)
		typ := types[f.Kind]
		if f.Nullable {
			typ = "*" + typ
		}
		vars = append(vars, "var "+v+" "+typ)
		scan = append(scan, "&"+v)
		fields = append(fields, fmt.Sprintf("%q:%s", f.Name, v))
	}
	status := e.FailureStatus
	if status == 0 {
		status = 500
	}
	fmt.Fprintf(b, "fail:=func(){%s}\n", goReply(status, e.Failure, contentType(e), goOrigin))
	query := "r.Context()," + fmt.Sprintf("%q", e.SQL)
	if len(args) > 0 {
		query += "," + strings.Join(args, ",")
	}
	row := "map[string]any{" + strings.Join(fields, ",") + "}"
	if e.Kind == "one" {
		fmt.Fprintf(b, `%s
err:=app.db.QueryRowContext(%s).Scan(%s)
if errors.Is(err,sql.ErrNoRows){%s;return}
if err!=nil{fail();return}
sendJSON(w,%d,%q,%s)
`, strings.Join(vars, "\n"), query, strings.Join(scan, ","), goReply(e.MissingStatus, e.Missing, contentType(e), goOrigin), e.Status, contentType(e), row)
		return
	}
	fmt.Fprintf(b, `rows,err:=app.db.QueryContext(%s)
if err!=nil{fail();return}
defer rows.Close()
result:=[]map[string]any{}
for rows.Next(){
 %s
 if err:=rows.Scan(%s);err!=nil{fail();return}
 result=append(result,%s)
}
if rows.Err()!=nil{fail();return}
sendJSON(w,%d,%q,result)
`, query, strings.Join(vars, "\n"), strings.Join(scan, ","), row, e.Status, contentType(e))
}

func goReply(status int, data any, media string, goOrigin bool) string {
	if !goOrigin && data == nil && status != 200 {
		return fmt.Sprintf("w.WriteHeader(%d)", status)
	}
	return fmt.Sprintf("send(w,%d,%q,%q)", status, media, bodyJSON(data, goOrigin))
}
