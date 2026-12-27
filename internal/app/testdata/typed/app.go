package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
)

type shelves struct{ db *sql.DB }

type book struct {
	Title string `json:"title"`
}

func (s shelves) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /shelves/{area}/{id}", s.show)
	return m
}

func (s shelves) show(w http.ResponseWriter, r *http.Request) {
	area, err := strconv.ParseInt(r.PathValue("area"), 10, 64)
	if err != nil {
		http.Error(w, "Invalid area", http.StatusBadRequest)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		w.WriteHeader(422)
		return
	}
	var item book
	err = s.db.QueryRowContext(r.Context(), "SELECT title FROM books WHERE id = ? AND area = ?", id, area).Scan(&item.Title)
	w.Header().Set("Content-Type", "application/json")
	if err == sql.ErrNoRows {
		w.WriteHeader(404)
		json.NewEncoder(w).Encode("missing")
		return
	}
	if err != nil {
		w.WriteHeader(503)
		json.NewEncoder(w).Encode("busy")
		return
	}
	json.NewEncoder(w).Encode(item)
}
