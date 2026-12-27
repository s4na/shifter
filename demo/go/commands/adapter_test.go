package commands

import (
	"database/sql"
	"errors"
	"net/http"

	_ "github.com/mattn/go-sqlite3"
)

// The same observation harness can exercise the original or the restored API.
func HandlerWithWrites(db *sql.DB) (http.Handler, error) { return API{DB: db}.Handler(), nil }
func Handler(db *sql.DB) (http.Handler, error) {
	return nil, errors.New("the original API has no generated write switch")
}
