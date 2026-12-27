package native

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The same synthetic controller runs in Rails and in the generated server.
// Each must enforce the gate, run filters in Ruby order and catch the error.
func TestNativeControllerConcerns(t *testing.T) {
	const source = `module Palette
  BAND = "red"
  module Strip
    extend ActiveSupport::Concern
    included do
      before_action :start_strip
    end
    private
    def start_strip
      @trace = BAND
    end
  end
end

module Bright
  extend ActiveSupport::Concern
  include Palette::Strip
  included do
    before_action :brighten
  end
  private
  def brighten
    @trace = @trace + "/gold"
  end
end

module Lens
  extend ActiveSupport::Concern
  included do
    before_action :dim, only: :split
    rescue_from ArgumentError do
      head :bad_request
    end
  end
  def split
    render plain: @trace
  end
  private
  def dim
    raise ArgumentError if request.get_header("HTTP_X_LENS") == "broken"
    @trace = @trace + "/blue"
  end
end

class Spectrum < ActionController::API
  BAND = "black"
  include Palette::Strip
  before_action :gate
  private
  def gate
    head :forbidden unless request.has_header?("HTTP_X_LENS")
    @trace = @trace + "/white"
  end
end

class RaysController < Spectrum
  include Lens, Bright
  before_action :finish
  include Bright
  private
  def finish
    @trace = @trace + "/green"
  end
end
`
	dir := t.TempDir()
	for name, body := range map[string]string{
		"app/controllers/rays_controller.rb": source,
		"config/routes.rb": `Rails.application.routes.draw do
  get "/beam", to: "rays#split"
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
	files["cases.json"] = []byte(`[["",403,""],["broken",400,""],["clear",200,"red/white/gold/blue/green"]]`)
	files["beam_test.go"] = []byte(`package main
import (
  "encoding/json"
  "net/http/httptest"
  "os"
  "testing"
)
func TestBeam(t *testing.T) {
  handler, err := NewHandler(nil, "sqlite3")
  if err != nil { t.Fatal(err) }
  data, err := os.ReadFile("cases.json")
  if err != nil { t.Fatal(err) }
  var cases [][]any
  if err := json.Unmarshal(data, &cases); err != nil { t.Fatal(err) }
  for _, c := range cases {
    req := httptest.NewRequest("GET", "/beam", nil)
    if c[0] != "" { req.Header.Set("X-Lens", c[0].(string)) }
    out := httptest.NewRecorder()
    handler.ServeHTTP(out, req)
    if out.Code != int(c[1].(float64)) || out.Body.String() != c[2] {
      t.Fatalf("lens %q: %d %q", c[0], out.Code, out.Body.String())
    }
  }
}`)
	runFixture(t, files, exec.CommandContext(t.Context(), "ruby", "-raction_controller", "-rrack/mock", "-rjson", "-e", source+`
client = Rack::MockRequest.new(RaysController.action(:split))
JSON.parse(File.read("cases.json")).each do |lens, status, body|
  out = client.get("/beam", lens.empty? ? {} : { "HTTP_X_LENS" => lens })
  abort "lens #{lens}: #{out.status} #{out.body.inspect}" unless out.status == status && out.body == body
end`))
}
