package lamps

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
)

type API struct{ DB *sql.DB }

type Lamp struct {
	ID    int64  `json:"id"`
	Hall  string `json:"hall"`
	Watts *int64 `json:"watts"`
}

func (api API) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /halls/{hall}/lamps", api.list)
	mux.HandleFunc("GET /lamps/{id}", api.show)
	return mux
}

func (api API) list(w http.ResponseWriter, r *http.Request) {
	rows, err := api.DB.QueryContext(r.Context(),
		"SELECT id, hall, watts FROM lamps WHERE hall = ? ORDER BY id", r.PathValue("hall"))
	writeList(w, rows, err)
}

func (api API) show(w http.ResponseWriter, r *http.Request) {
	var lamp Lamp
	err := api.DB.QueryRowContext(r.Context(),
		"SELECT id, hall, watts FROM lamps WHERE id = ?", r.PathValue("id")).
		Scan(&lamp.ID, &lamp.Hall, &lamp.Watts)
	writeJSON(w, lamp, err)
}

func writeList(w http.ResponseWriter, rows *sql.Rows, err error) {
	if err != nil {
		writeJSON(w, nil, err)
		return
	}
	defer rows.Close()
	items := []Lamp{}
	for rows.Next() {
		var lamp Lamp
		if err := rows.Scan(&lamp.ID, &lamp.Hall, &lamp.Watts); err != nil {
			writeJSON(w, nil, err)
			return
		}
		items = append(items, lamp)
	}
	writeJSON(w, items, rows.Err())
}

func writeJSON(w http.ResponseWriter, value any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if errors.Is(err, sql.ErrNoRows) {
		w.WriteHeader(http.StatusNotFound)
		value = map[string]string{"error": "missing"}
	} else if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		value = map[string]string{"error": "read failed"}
	}
	json.NewEncoder(w).Encode(value)
}
