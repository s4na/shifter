package native

import (
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/native/compiler"
)

func TestNativeIndexAssignment(t *testing.T) {
	const source = `class Shelf
  def initialize(log)
    @log = log
    @data = {}
  end
  def [](key)
    @log << [:read, key]
    @data[key]
  end
  def []=(key, value)
    @log << [:write, key, value]
    @data[key] = value
    "ignored"
  end
end

class MarksController < ActionController::API
  def show
    @log = []
    @shelf = Shelf.new(@log)
    put = shelf[mark(:a)] ||= mark(0)
    keep = shelf[mark(:a)] ||= mark(1)
    change = shelf[mark(:a)] &&= mark(false)
    skip = shelf[mark(:a)] &&= mark(2)

    items = [false, ""]
    original = items
    i = -2
    items[i] ||= (items = []; i = 1; 6)
    original[-1] &&= (original << 1; 9)
    original[8] &&= 10
    original[4] ||= nil
    @options = {}
    @options[:label] ||= "red"
    self[:label] &&= "blue"
    render json: [put, keep, change, skip, @log, original, items, i, @options, too_low]
  end

  private
  def [](key)
    @options[key]
  end
  def []=(key, value)
    @options[key] = value
  end
  def shelf
    @log << :receiver
    @shelf
  end
  def mark(value)
    @log << value
    value
  end
  def too_low
    items = [1]
    items[-2] ||= 9
  rescue IndexError
    "low"
  end
end`
	const expected = `[0,0,false,false,[` +
		`"receiver","a",["read","a"],0,["write","a",0],` +
		`"receiver","a",["read","a"],` +
		`"receiver","a",["read","a"],false,["write","a",false],` +
		`"receiver","a",["read","a"]],[6,"",9,null,null],[],1,{"label":"blue"},"low"]`
	checkArgumentResponse(t, source, expected)
}

func TestRejectIndexAssignment(t *testing.T) {
	for _, expr := range []string{
		"items[] ||= 3", "items[0, 1] &&= 3", "items[*[0]] ||= 3",
		"items[0, &:first] ||= 3", "items[key: 0] &&= 3", "items[**{}] ||= 3",
		"params[:key] ||= 3", "ENV[\"KEY\"] ||= 3", "self[0] &&= 3",
	} {
		source := "class MarksController < ActionController::API; def show; items = []; " + expr + "; head :ok; end; end"
		code, err := compiler.CompileRoutes(map[string]string{"marks.rb": source}, map[string]string{"marks#show": "MarksController"})
		if err == nil || code != "" {
			t.Fatalf("accepted unsupported index assignment for %q", expr)
		}
		// Newer versions of Prism reject block and keyword arguments before emission.
		if !strings.Contains(err.Error(), "unsupported") && !strings.Contains(err.Error(), "invalid Ruby source") {
			t.Fatalf("unexpected error for %q: %v", expr, err)
		}
	}
}
