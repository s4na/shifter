package example

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
)

type board struct{ db *sql.DB }

func (b *board) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /squares/{side}", square)
	mux.HandleFunc("POST /ribbon", withStamp(fold))
	mux.HandleFunc("GET /drawers/{id}", withStamp(b.drawer))
	return mux
}

func withStamp(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if len(r.Header["X-Stamp"]) != 1 || r.Header.Get("X-Stamp") != "circle" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	}
}

func square(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.PathValue("side"))
	if err != nil || n < 1 || n > 1000 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]int{"area": n * n})
}

type length struct {
	Pieces []int `json:"pieces"`
}

func fold(w http.ResponseWriter, r *http.Request) {
	var input length
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		w.WriteHeader(422)
		return
	}
	n := 0
	for _, width := range input.Pieces {
		if width <= 0 {
			w.WriteHeader(422)
			return
		}
		n += width
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]int{"folded": n / 2})
}

func (b *board) drawer(w http.ResponseWriter, r *http.Request) {
	var shade string
	err := b.db.QueryRowContext(r.Context(), "SELECT shade FROM drawers WHERE id = ?", r.PathValue("id")).Scan(&shade)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"shade": shade})
}
