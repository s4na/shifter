package railsserver_test

import (
	"bytes"
	"testing"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/app/railsserver"
)

func TestStaticBodyRemainsLiteral(t *testing.T) {
	specs := []endpoint.Spec{{Status: 200, Kind: "text", Body: "#{answer}"}}
	files, err := railsserver.Render(specs, endpoint.RenderOptions{GoOrigin: true})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(files["app/controllers/shifted_controller.rb"], []byte(`"\#{answer}"`)) || bytes.Contains(files["Gemfile"], []byte("sqlite3")) {
		t.Fatal("expected quoted response and no SQLite dependency")
	}
}

func TestGoReadsRequireAnExplicitFailureResponse(t *testing.T) {
	specs := []endpoint.Spec{{Status: 200, Kind: "list", SQL: "SELECT name FROM lamps", Fields: []endpoint.Field{{Name: "name", Kind: "string"}}}}
	if err := specs[0].Validate(); err != nil {
		t.Fatal(err)
	}
	if files, err := railsserver.Render(specs, endpoint.RenderOptions{GoOrigin: true}); err == nil || files != nil {
		t.Fatal("inferred a response for a database error")
	}
}

func TestRailsHealthUsesTheFrameworkAction(t *testing.T) {
	specs := []endpoint.Spec{{Status: 200, Kind: endpoint.RailsHealth}}
	files, err := railsserver.Render(specs, endpoint.RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(files["config/environment.rb"], []byte("Rails::HealthController.action(:show)")) {
		t.Fatal("expected a framework binding")
	}
	if !bytes.Contains(files["Gemfile"], []byte(`">= 8.1.4.1"`)) {
		t.Fatal("expected the framework's Vary header behavior")
	}
	if _, err := railsserver.Render(specs, endpoint.RenderOptions{GoOrigin: true}); err == nil {
		t.Fatal("unexpected Rails health endpoint in a Go source")
	}
}
