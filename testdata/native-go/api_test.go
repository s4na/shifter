package example

import (
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

func TestBoard(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	schema, err := os.ReadFile("setup.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(schema)); err != nil {
		t.Fatal(err)
	}
	h := (&board{db: db}).routes()
	data, err := os.ReadFile("cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var examples [][]any
	if err := json.Unmarshal(data, &examples); err != nil {
		t.Fatal(err)
	}
	for i, row := range examples {
		req := httptest.NewRequest(row[0].(string), row[1].(string), strings.NewReader(row[3].(string)))
		req.Header.Set("X-Stamp", row[2].(string))
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		if out.Code != int(row[4].(float64)) || out.Body.String() != row[5] {
			t.Fatalf("case %d returned %d %q", i, out.Code, out.Body.String())
		}
	}
}
