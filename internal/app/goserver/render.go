// Package goserver renders validated endpoints as a Go application.
package goserver

import (
	"bytes"
	_ "embed"
	"fmt"
	"go/format"
	"strings"
	"text/template"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/app/goserver/recordwrite"
)

//go:embed handlers.go.txt
var handlers string

var handlerTemplate = template.Must(template.New("handlers").Parse(handlers))

//go:embed server.go.txt
var goServer string

//go:embed redirect.go.txt
var redirectHandler string

//go:embed health.go.txt
var healthHandler string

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
// connection options
db,err=sql.Open("sqlite3",uri.String())
if err!=nil {log.Fatal(err)}
if err:=db.Ping();err!=nil{log.Fatal(err)}`

const goModule = "module example.invalid/translated\n\ngo 1.26\n"
const driverVersion = "github.com/mattn/go-sqlite3 v1.14.55"
const driverChecksums = driverVersion + " h1:U2ipyCnQu8LPVzG8ukhA10DbSje3G/Dr9NOV4oGd31g=\n" + driverVersion + "/go.mod h1:6JTjA44L93a0QCyJef5YvlPoKXntQPjzWv5gtm9sB6w=\n"

// handlerSet keeps the emitted handlers together with their runtime
// requirements. A server with no JSON writes does not need the body reader.
type handlerSet struct {
	bindings, actions                 strings.Builder
	database, writes, input, redirect bool
	records                           recordwrite.Set
}

func (set *handlerSet) collect(endpoints []endpoint.Spec, goOrigin bool) error {
	health, numbers := false, false
	for i, e := range endpoints {
		fmt.Fprintf(&set.bindings, "case \"endpoint%d\":", i)
		if e.Kind == endpoint.RailsHealth {
			if goOrigin {
				return fmt.Errorf("expected a Rails health source")
			}
			health = true
			set.bindings.WriteString("return http.HandlerFunc(app.railsHealth), nil\n")
			continue
		}
		if e.SQL != "" || e.Kind == "write" || e.Kind == "exec" {
			set.database = true
			set.bindings.WriteString("if app.db==nil{return nil,errors.New(\"missing SQLite connection\")};")
		}
		fmt.Fprintf(&set.bindings, "return http.HandlerFunc(app.endpoint%d),nil\n", i)
		fmt.Fprintf(&set.actions, "\nfunc (app application) endpoint%d(w http.ResponseWriter,r *http.Request){\n", i)
		switch e.Kind {
		case endpoint.RailsRedirect:
			if goOrigin {
				return fmt.Errorf("expected Rails redirect source")
			}
			path, key, err := e.Redirect()
			if err != nil {
				return err
			}
			set.redirect = true
			fmt.Fprintf(&set.actions, "redirect(w,r,%d,%q,%q)\n", e.Status, path, key)
		case "exec":
			set.writes = true
			set.input = set.input || e.Exec.Input != nil
			writeExec(&set.actions, e)
		case "write":
			set.writes = true
			set.records.Handler(&set.actions, e, i)
		case "one", "list":
			writeRead(&set.actions, e, goOrigin)
		case "empty":
			fmt.Fprintf(&set.actions, "send(w,%d,%q,\"\")\n", e.Status, e.MediaType())
		case "text":
			// Rack strips the body even when an in-process client sends HEAD.
			if !goOrigin && strings.HasPrefix(e.Route.Target, "rack:") {
				fmt.Fprintf(&set.actions, "if r.Method==http.MethodHead {send(w,%d,%q,\"\");return}\n", e.Status, e.MediaType())
			}
			fmt.Fprintf(&set.actions, "send(w,%d,%q,%q)\n", e.Status, e.MediaType(), e.Body)
		case endpoint.GoCalculation:
			if !goOrigin {
				return fmt.Errorf("expected Go calculation")
			}
			if err := writeCalculation(&set.actions, e); err != nil {
				return err
			}
			numbers = true
		case endpoint.GoJSONObject:
			parts := e.JSONObject.Chunks()
			for i, part := range parts {
				parts[i] = fmt.Sprintf("%q", part)
			}
			fmt.Fprintf(&set.actions, "send(w,%d,%q,%s)\n", e.Status, e.MediaType(), strings.Join(parts, "+time.Now().UTC().Format(time.RFC3339)+"))
		case "json":
			fmt.Fprintf(&set.actions, "send(w,%d,%q,%q)\n", e.Status, e.MediaType(), endpoint.BodyJSON(e.Body, goOrigin))
		}
		set.actions.WriteString("}\n")
	}
	if numbers {
		set.actions.WriteString("\nfunc number(n int64) int64 { return n }\n")
	}
	if health {
		set.actions.WriteString(healthHandler)
	}
	return nil
}

// Render creates the server files. The caller supplies routing separately.
func Render(endpoints []endpoint.Spec, target endpoint.RenderOptions) (map[string][]byte, error) {
	goOrigin := target.GoOrigin
	files := map[string][]byte{}
	var set handlerSet
	if err := set.collect(endpoints, goOrigin); err != nil {
		return nil, err
	}
	if set.redirect {
		files["redirect.go"] = []byte(strings.NewReplacer(
			`"ORIGIN"`, fmt.Sprintf("%q", "^"+endpoint.OriginPattern+"$"),
			`"SEGMENT"`, fmt.Sprintf("%q", "^"+endpoint.SegmentPattern+"$"),
		).Replace(redirectHandler))
	}
	mod := goModule
	imports, open := "", ""
	if set.database {
		mod += "\nrequire " + driverVersion + "\n"
		files["go.sum"] = []byte(driverChecksums)
		imports, open = driverImport, openReadOnly
	}
	fields, options, build, choose := "", "", "app:=application{db}", "h,err:=Handler(db)"
	if set.input {
		imports += "\n" + `"io"`
	}
	if set.writes {
		if set.records.NeedsParams() {
			imports += "\n" + `"example.invalid/translated/params"`
		}
		if goOrigin {
			set.actions.WriteString(enableExec)
		} else if err := set.records.Generate(files); err != nil {
			return nil, err
		}
		fields = ";write bool"
		options = `if os.Getenv("SHIFTER_WRITE")=="1"{uri.RawQuery="mode=rw&_foreign_keys=on&_txlock=immediate&_busy_timeout=5000"}`
		build = `return bindApplication(application{db:db})
}
func bindApplication(app application)(http.Handler,error){`
		choose = `build:=Handler
if os.Getenv("SHIFTER_WRITE")=="1"{build=HandlerWithWrites}
h,err:=build(db)`
	}
	open = strings.Replace(open, "// connection options", options, 1)
	suffix := ""
	if goOrigin {
		suffix = `+"\n"`
	}
	manual := ""
	if len(endpoints) == 0 {
		build = ""
	}
	if target.Manual {
		var registry bytes.Buffer
		if err := handlerTemplate.Execute(&registry, target); err != nil {
			return nil, err
		}
		formatted, err := format.Source(registry.Bytes())
		if err != nil {
			return nil, err
		}
		files["handlers.go"] = formatted
		build += "\nhandlers:=manualHandlers()"
		manual = `if original,ok:=strings.CutPrefix(route.Target,"manual:");ok {
 route.Target=original
 return handlers.resolve(route),nil
 }
`
	}
	source := strings.NewReplacer(
		"// manual bindings\n", manual,
		"/* optional fields */", fields, "// build application", build, "// select handler", choose,
		"/* JSON suffix */", suffix, "// database imports", imports, "// bindings", set.bindings.String(),
		"// open database", open,
	).Replace(goServer)
	data, err := format.Source([]byte(source + set.actions.String()))
	if err != nil {
		return nil, err
	}
	files["main.go"] = data
	files["go.mod"] = []byte(mod)
	return files, nil
}

func writeRead(b *strings.Builder, e endpoint.Spec, goOrigin bool) {
	var args, scan, vars, fields []string
	checked := map[string]string{}
	for i, check := range e.PathChecks {
		name := fmt.Sprintf("path%d", i)
		checked[check.Name] = name
		fmt.Fprintf(b, "%s,pathErr:=strconv.ParseInt(r.PathValue(%q),10,64)\nif pathErr!=nil{%s;return}\n", name, check.Name, goFailure(check.Failure))
	}
	for _, a := range e.Args {
		v := fmt.Sprintf("r.PathValue(%q)", a.Name)
		switch a.Kind {
		case endpoint.GoInt64:
			v = checked[a.Name]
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
	fmt.Fprintf(b, "fail:=func(){%s}\n", goReply(status, e.Failure, e.MediaType(), goOrigin))
	if e.ParentTable != "" {
		fmt.Fprintf(b, `var parentID int64
parentErr:=app.db.QueryRowContext(r.Context(),%q,%s).Scan(&parentID)
if errors.Is(parentErr,sql.ErrNoRows){%s;return}
if parentErr!=nil{fail();return}
`, e.ParentSQL(), args[0], goReply(e.MissingStatus, e.Missing, e.MediaType(), goOrigin))
		args[0] = "parentID"
	}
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
`, strings.Join(vars, "\n"), query, strings.Join(scan, ","), goReply(e.MissingStatus, e.Missing, e.MediaType(), goOrigin), e.Status, e.MediaType(), row)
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
`, query, strings.Join(vars, "\n"), strings.Join(scan, ","), row, e.Status, e.MediaType())
}

func goReply(status int, data any, media string, goOrigin bool) string {
	body := endpoint.ErrorJSON(status, data, goOrigin)
	if body == "" {
		return fmt.Sprintf("w.WriteHeader(%d)", status)
	}
	return fmt.Sprintf("send(w,%d,%q,%q)", status, media, body)
}
