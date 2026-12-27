//go:build migrated

package lamps

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strconv"
	"testing"

	"example.invalid/lamps/queries"
	"example.invalid/lamps/records"
	"example.invalid/lamps/shifted"
	_ "github.com/mattn/go-sqlite3"
)

// These handlers are handwritten. The router, query and record packages
// are generated from the Rails app in a fresh directory on each run.
func migrated(db *sql.DB) (http.Handler, error) {
	handlers := map[string]http.Handler{
		"lamps#index": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rows, err := queries.Run(r.Context(), db, "lamp_in_hall", map[string]any{"hall": r.PathValue("hall")})
			writeList(w, rows, err)
		}),
		"lamps#show": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
			if err != nil {
				writeJSON(w, nil, sql.ErrNoRows)
				return
			}
			row, err := records.FindLamps(r.Context(), db, id)
			writeJSON(w, Lamp{row.Id, row.Hall, row.Watts}, err)
		}),
	}
	return shifted.Bind(func(route shifted.Route) (http.Handler, error) {
		return handlers[route.Target], nil
	})
}

func TestMigration(t *testing.T) {
	for _, source := range []string{"rails", "go"} {
		t.Run(source, func(t *testing.T) {
			db, err := sql.Open("sqlite3", "file:"+source+".sqlite3?mode=ro")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var app http.Handler
			if source == "rails" {
				app, err = migrated(db)
				if err != nil {
					t.Fatal(err)
				}
			} else {
				app = API{db}.Handler()
			}
			data, err := os.ReadFile(source + ".json")
			if err != nil {
				t.Fatal(err)
			}
			type response struct {
				Status int `json:"status"`
				Body   any `json:"body"`
			}
			var replies map[string]response
			if err := json.Unmarshal(data, &replies); err != nil || len(replies) == 0 {
				t.Fatalf("invalid Rails responses: %v", err)
			}
			for path, want := range replies {
				rec := httptest.NewRecorder()
				app.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
				var body any
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != want.Status || !reflect.DeepEqual(body, want.Body) {
					t.Errorf("GET %s: got %d %s, want %+v", path, rec.Code, rec.Body, want)
				}
				replies[path] = response{rec.Code, body}
			}
			if os.Getenv("DEMO_EQUIV") == "1" {
				data, err := json.Marshal(replies)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(source+"-go.json", data, 0600); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
