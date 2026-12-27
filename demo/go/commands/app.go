// Package commands is a synthetic SQLite API with path and JSON arguments.
package commands

import (
	"database/sql"
	"encoding/json"
	"net/http"
)

type API struct{ DB *sql.DB }

func (a API) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /bulbs/{label}", a.insert)
	mux.HandleFunc("PATCH /bulbs/{id}/{label}", a.rename)
	mux.HandleFunc("PUT /bulbs/{id}/on", a.enable)
	mux.HandleFunc("DELETE /bulbs/{id}", a.remove)
	mux.HandleFunc("POST /bulbs", a.create)
	mux.HandleFunc("PATCH /bulbs/{id}", a.change)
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

type BulbInput struct {
	Label string `json:"label"`
	Watts *int64 `json:"watts,omitempty"`
	Lit   bool   `json:"lit"`
}

func (a API) create(w http.ResponseWriter, r *http.Request) {
	var bulb BulbInput
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&bulb); err != nil {
		http.Error(w, "bad bulb", http.StatusBadRequest)
		return
	}
	if _, err := a.DB.ExecContext(r.Context(), "INSERT INTO bulbs (label, watts, lit) VALUES (?, ?, ?)", bulb.Label, bulb.Watts, bulb.Lit); err != nil {
		http.Error(w, "unavailable label", http.StatusConflict)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (a API) change(w http.ResponseWriter, r *http.Request) {
	var patch struct {
		Label string
		Lit   *bool
	}
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		w.WriteHeader(http.StatusUnprocessableEntity)
		return
	}
	if _, err := a.DB.Exec("UPDATE bulbs SET label = ?, lit = ? WHERE id = ?", patch.Label, patch.Lit, r.PathValue("id")); err != nil {
		w.WriteHeader(http.StatusConflict)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
