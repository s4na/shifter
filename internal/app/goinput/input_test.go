package goinput

import (
	"slices"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/app/endpoint"
)

const bodyHandler = `package web
import("database/sql";"net/http"; codec "encoding/json")
type API struct{ db *sql.DB }
type Draft struct{ ID int; Name *string ` + "`json:\"display_name,omitempty\"`" + `; Active bool }
func (a API) register(){http.HandleFunc("PATCH /items/{key}",a.edit)}
func (a API) edit(w http.ResponseWriter,r *http.Request){
 var draft Draft
 d:=codec.NewDecoder(r.Body)
 d.DisallowUnknownFields()
 if err:=d.Decode(&draft);err!=nil{http.Error(w,"bad input",400);return}
 _,err:=a.db.Exec("UPDATE items SET name = ? WHERE id = ?",draft.Name,r.PathValue("key"))
 if err!=nil{w.WriteHeader(409);return}
 w.WriteHeader(204)
}`

func TestInputAndPathArguments(t *testing.T) {
	for _, strict := range []bool{false, true} {
		src := bodyHandler
		if !strict {
			src = strings.Replace(src, "d:=codec.NewDecoder(r.Body)\n d.DisallowUnknownFields()\n if err:=d.", "if err:=codec.NewDecoder(r.Body).", 1)
		}
		got := goTestApp(t, src)
		if len(got.Endpoints) != 1 || len(got.Issues) != 0 {
			t.Fatal(got)
		}
		x := got.Endpoints[0].Exec
		if x == nil || x.Input == nil || x.Input.Strict != strict || x.Input.Failure.Status != 400 || *x.Input.Failure.Message != "bad input" {
			t.Fatal(x)
		}
		fields := []endpoint.Field{{Name: "ID", Kind: "integer"}, {Name: "display_name", Kind: "string", Nullable: true}, {Name: "Active", Kind: "boolean"}}
		args := []endpoint.Binding{{Field: "display_name"}, {Path: "key"}}
		if !slices.Equal(x.Input.Fields, fields) || !slices.Equal(x.Bindings, args) {
			t.Fatal(x)
		}
	}
}

func TestRejectIncompleteInputHandling(t *testing.T) {
	for _, change := range [][2]string{
		{"r.Body", "other.Body"},
		{"&draft", "&other"},
		{"var draft Draft", "var draft Draft = preset()"},
		{"d.DisallowUnknownFields()", "d.UseNumber()"},
		{"d.Decode", "other.Decode"},
		{"err!=nil", "err==nil"},
		{"400);return", "400)"},
		{"400);return", "400);observe();return"},
		{"draft.Name", "other.Name"},
		{"draft.Name", "*draft.Name"},
		{"Active bool", "Active map[string]int"},
		{"Active bool", "hidden int"},
		{"Active bool", "Active []string"},
		{"ID int", "ID int; Id int"},
		{"ID int", "Nested"},
		{"*string", "**string"},
		{"omitempty", "string"},
		{"display_name,omitempty", "-"},
		{"type API", "func (*Draft) UnmarshalJSON([]byte)error{return nil};type API"},
		{"type API", "func (Draft) UnmarshalText([]byte)error{return nil};type API"},
		{"var draft", "guard(w,r);var draft"},
	} {
		src := strings.Replace(bodyHandler, change[0], change[1], 1)
		got := goTestApp(t, src)
		if src == bodyHandler || len(got.Endpoints) > 0 || len(got.Issues) == 0 {
			t.Errorf("accepted %q: %+v", change, got)
		}
	}
}
