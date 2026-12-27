package native

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/native/compiler"
)

func TestNativeMemoization(t *testing.T) {
	const source = `class PicksController < ActionController::API
  def index
    @calls = []
    picks = [pick(false), pick(0), pick(9)]
    cleared = @pick &&= record(false)
    skipped = @pick &&= record(1)
    initial = token &&= record(2)
    seen = [false, "", "ignored"].map { |item| token ||= record(item) }
    changes = [token, (token &&= record(false)), (token &&= record(3)), token]
    render json: [picks, cleared, skipped, @pick, initial, seen, changes, @calls]
  end

  private
  def pick(value)
    @pick ||= record(value)
  end

  def record(value)
    @calls << value
    value
  end
end
`
	dir := t.TempDir()
	for name, body := range map[string]string{
		"app/controllers/picks_controller.rb": source,
		"config/routes.rb": `Rails.application.routes.draw do
  get "/picks", to: "picks#index"
end`,
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	files, err := ToGo(dir)
	if err != nil {
		t.Fatal(err)
	}
	// The last array records every right-hand side that actually ran.
	files["expected.json"] = []byte(`[[false,0,0],false,false,false,null,[false,"",""],["",false,false,false],[false,0,false,false,"",false]]`)
	files["picks_test.go"] = []byte(`package main
import (
  "net/http/httptest"
  "os"
  "testing"
)
func TestPicks(t *testing.T) {
  handler, err := NewHandler(nil, "sqlite3")
  if err != nil { t.Fatal(err) }
  want, err := os.ReadFile("expected.json")
  if err != nil { t.Fatal(err) }
  out := httptest.NewRecorder()
  handler.ServeHTTP(out, httptest.NewRequest("GET", "/picks", nil))
  if out.Code != 200 || out.Body.String() != string(want) {
    t.Fatalf("got %d %s, want 200 %s", out.Code, out.Body.String(), want)
  }
}`)
	runFixture(t, files, exec.CommandContext(t.Context(), "ruby", "-raction_controller", "-rrack/mock", "-e", source+`
out = Rack::MockRequest.new(PicksController.action(:index)).get("/picks")
abort "got #{out.status} #{out.body}" unless out.status == 200 && out.body == File.read("expected.json")
`))
}

func TestNativeRejectsClassMemoization(t *testing.T) {
	for _, op := range []string{"||=", "&&="} {
		source := "class Pick; def self.current; @pick " + op + " 1; end; end"
		got, err := compiler.Compile(map[string]string{"pick.rb": source})
		if got != "" || err == nil || !strings.Contains(err.Error(), "class instance variable") {
			t.Errorf("%s: want class instance variable error and no code, got %q, %v", op, got, err)
		}
	}
}
