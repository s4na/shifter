package native

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeInflections(t *testing.T) {
	const rules = `ActiveSupport::Inflector.inflections(:en) do |words|
  words.acronym "LED"
  words.irregular "octahedron", "octahedra"
end`
	const initializer = "config/initializers/inflections.rb"
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(initializer, rules)
	write("config/routes.rb", `Rails.application.routes.draw do
  get "/lights", to: "led_octahedra#index"
end`)
	write("app/controllers/led_octahedra_controller.rb", `class LEDOctahedraController < ActionController::API
  def index
    render json: LEDOctahedron.count
  end
end`)
	write("app/models/cabinet.rb", `class Cabinet < ActiveRecord::Base
  has_many :led_octahedra
end`)
	write("app/models/led_octahedron.rb", `class LEDOctahedron < ActiveRecord::Base
  has_many :pulses
end`)
	write("app/models/pulse.rb", `class Pulse < ActiveRecord::Base
  belongs_to :led_octahedron
end`)
	write("db/schema.rb", `ActiveRecord::Schema[8.2].define do
  create_table :cabinets do |t|
    t.string :label
  end
  create_table :led_octahedra do |t|
    t.string :hue
    t.references :cabinet, foreign_key: true
  end
  create_table :pulses do |t|
    t.integer :led_octahedron_id
  end
  add_foreign_key :pulses, :led_octahedra
end`)

	files, err := ToGo(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"GET /lights": {owner: "LEDOctahedraController", action: "index"`,
		`v.model("LEDOctahedron", "led_octahedra", "id")`,
		`v.association("Cabinet", "led_octahedra", "has_many", "LEDOctahedron", "cabinet_id", "")`,
		`v.association("LEDOctahedron", "pulses", "has_many", "Pulse", "led_octahedron_id", "")`,
		`v.association("Pulse", "led_octahedron", "belongs_to", "LEDOctahedron", "led_octahedron_id", "")`,
	} {
		if !strings.Contains(string(files["actions.go"]), want) {
			t.Errorf("missing %q in actions.go", want)
		}
	}
	if !strings.Contains(string(files["schema.sql"]), `FOREIGN KEY ("led_octahedron_id") REFERENCES "led_octahedra" ("id")`) {
		t.Error("schema and model disagree on the foreign key")
	}

	write("config/routes.rb", `Rails.application.routes.draw do
  resources :octahedra, only: [] do
    resources :led_octahedra, only: :index
  end
  resource :led_octahedron, only: :show
end`)
	write("app/controllers/led_octahedra_controller.rb", `class LEDOctahedraController < ActionController::API
  def index
    render json: params[:octahedron_id]
  end
  def show
    head :ok
  end
end`)
	files, err = ToGo(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"GET /octahedra/:octahedron_id/led_octahedra", "GET /led_octahedron"} {
		if !strings.Contains(string(files["actions.go"]), path) {
			t.Errorf("missing inflected route %q", path)
		}
	}

	write(initializer, rules+"\n"+`raise "initializer executed"`)
	files, err = ToGo(dir)
	if files != nil || err == nil || !strings.Contains(err.Error(), "unsupported inflections") {
		t.Fatalf("expected an unsupported initializer and no output, got %d files and %v", len(files), err)
	}
}
