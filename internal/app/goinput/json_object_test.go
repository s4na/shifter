package goinput

import (
	"strings"
	"testing"
)

func TestRejectUnresolvedJSONObjectFields(t *testing.T) {
	const input = `package sample
import ("net/http"; "encoding/json"; "time")
func setup(){
    http.HandleFunc("GET /example",func(w http.ResponseWriter,r *http.Request) {
        json.NewEncoder(w).Encode(struct { Title string; Made string }{"leaf",time.Now().UTC().Format(time.RFC3339)})
    })
}`
	if got := goTestApp(t, input); len(got.Endpoints) != 1 || len(got.Issues) != 0 {
		t.Fatal(got)
	}
	for _, change := range [][2]string{
		{"Title string", "Title string `json:\"title,omitempty\"`"},
		{"Title string", "Title string `json:\"Made\"`"},
		{"Title string", "Title string `json:\"-\"`"},
		{"Title string", "title string"},
		{"Title string", "Title Custom"},
		{"Title string", "Title, Note string"},
		{"Title string", "Title any"},
		{"\"leaf\"", "time.Now().UTC().Format(time.RFC3339)"},
		{"time.Now()", "other.Now()"},
		{"time.Now()", "time.Now().Add(time.Hour)"},
		{"time.RFC3339", "time.RFC3339Nano"},
		{".UTC()", ""},
		{"\"leaf\"", "r.Method"},
		{"json.NewEncoder(w)", "audit();json.NewEncoder(w)"},
		{"json.NewEncoder(w)", "w.WriteHeader(205);json.NewEncoder(w)"},
		{"json.NewEncoder(w)", "time:=fakeClock{};json.NewEncoder(w)"},
		{"json.NewEncoder(w)", "json.NewEncoder(other)"},
	} {
		got := goTestApp(t, strings.Replace(input, change[0], change[1], 1))
		if len(got.Endpoints) != 0 || len(got.Issues) != 1 {
			t.Errorf("accepted %v: %+v", change, got)
		}
	}
}
