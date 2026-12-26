package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestRequests(t *testing.T) {
	main()
	for line := range strings.SplitSeq(os.Getenv("CASES"), "\n") {
		fields := strings.SplitN(line, " ", 3)
		res := httptest.NewRecorder()
		http.DefaultServeMux.ServeHTTP(res, httptest.NewRequest("GET", fields[0], nil))
		if strconv.Itoa(res.Code) != fields[1] || strings.TrimSuffix(res.Body.String(), "\n") != fields[2] {
			t.Errorf("%s: got %d %s", line, res.Code, res.Body)
		}
	}
}
