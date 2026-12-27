// Package commands is a synthetic SQLite API with path-bound SQL writes.
package commands

import (
	"database/sql"
	"net/http"
)

type API struct{ DB *sql.DB }

func (a API) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /bulbs/{label}", a.insert)
	mux.HandleFunc("PATCH /bulbs/{id}/{label}", a.rename)
	mux.HandleFunc("PUT /bulbs/{id}/on", a.enable)
	mux.HandleFunc("DELETE /bulbs/{id}", a.remove)
	return mux
}

func (a API) insert(w http.ResponseWriter, r *http.Request) {
	if _, err := a.DB.ExecContext(r.Context(), "INSERT INTO bulbs (label) VALUES (?)", r.PathValue("label")); err != nil {
		http.Error(w, "unavailable label", http.StatusConflict)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (a API) rename(w http.ResponseWriter, r *http.Request) {
	result, err := a.DB.ExecContext(r.Context(), "UPDATE bulbs SET label = ? WHERE id = ?", r.PathValue("label"), r.PathValue("id"))
	if err != nil {
		http.Error(w, "rename failed", http.StatusConflict)
		return
	}
	n, err := result.RowsAffected()
	if err != nil {
		http.Error(w, "rename failed", http.StatusConflict)
		return
	}
	if n == 0 {
		http.NotFound(w, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a API) enable(w http.ResponseWriter, r *http.Request) {
	_, err := a.DB.Exec("UPDATE bulbs SET lit = 1 WHERE id = ?", r.PathValue("id"))
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a API) remove(w http.ResponseWriter, r *http.Request) {
	result, err := a.DB.ExecContext(r.Context(), "DELETE FROM bulbs WHERE id = ?", r.PathValue("id"))
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if n, _ := result.RowsAffected(); n == 0 {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
