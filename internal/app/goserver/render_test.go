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

func TestRailsHealthUsesOneHandlerAcrossAliases(t *testing.T) {
	check := endpoint.Spec{Kind: endpoint.RailsHealth, Status: 200}
	files, err := goserver.Render([]endpoint.Spec{check, check}, endpoint.RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(files["main.go"], []byte("func (application) railsHealth(")) != 1 ||
		bytes.Count(files["main.go"], []byte("http.HandlerFunc(app.railsHealth)")) != 2 {
		t.Fatal("expected two registrations of the standard health handler")
	}
	if _, err := goserver.Render([]endpoint.Spec{check}, endpoint.RenderOptions{GoOrigin: true}); err == nil {
		t.Fatal("unexpected Rails health endpoint in a Go source")
	}
}
