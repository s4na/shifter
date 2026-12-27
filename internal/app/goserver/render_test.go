package goserver_test

import (
	"bytes"
	"testing"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/app/goserver"
)

func TestNoDatabaseForPlainResponse(t *testing.T) {
	specs := []endpoint.Spec{{Status: 200, Kind: "text", Body: "hi\nthere"}}
	files, err := goserver.Render(specs, endpoint.RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || !bytes.Contains(files["main.go"], []byte(`"hi\nthere"`)) || bytes.Contains(files["go.mod"], []byte("sqlite3")) {
		t.Fatal("expected a standalone handler and no SQLite dependency")
	}
}
