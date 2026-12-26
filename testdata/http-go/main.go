package main

import (
	"encoding/json"
	"net/http"
	"strconv"
)

func main() {
	http.HandleFunc("GET /scale/{n}", scale)
	http.HandleFunc("GET /step/{n}", step)
}

func scale(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.ParseInt(r.PathValue("n"), 10, 32)
	if err != nil {
		http.Error(w, "invalid number", 400)
		return
	}
	json.NewEncoder(w).Encode(map[string]int64{"value": (n + 2) * 3})
}

func step(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.ParseInt(r.PathValue("n"), 10, 32)
	if err != nil {
		http.Error(w, "invalid number", 400)
		return
	}
	json.NewEncoder(w).Encode(map[string]bool{"active": n >= 5})
}
