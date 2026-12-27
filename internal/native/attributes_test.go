package native

import (
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/native/compiler"
)

func TestNativeAttributes(t *testing.T) {
	const source = `class Swatch
  attr_reader :title, "code"
  attr_writer :code
  attr_accessor :shade
  def initialize(title)
    @title = title
  end
  private
  attr_accessor :note
  public
  attr_reader :index
  def record(text)
    self.note = text
    @index = note
    @index
  end
end
class Sample < Swatch
  def tint(x)
    self.shade = x
    shade
  end
end
class MarksController < ActionController::API
  def show
    first = Sample.new("ink")
    second = Swatch.new("clay")
    first.code = 21
    second.shade = false
    result = [first.title, first.code, first.shade, first.tint("indigo"), first.shade,
              second.title, second.code, second.shade, first.record(7), first.index, second.index]
    render json: result
  end
end`
	checkArgumentResponse(t, source, `["ink",21,null,"indigo","indigo","clay",null,false,7,7,null]`)
}

func TestPrivateAttributeReceiver(t *testing.T) {
	const source = `class Brush
  private
  attr_accessor :ink
  protected
  def tint
    self&.ink
  end
  public
  def initialize(ink)
    self.ink = ink
  end
  def read
    other = self
    other.ink
  rescue StandardError
    "hidden"
  end
  def compare(other)
    [self.ink, other.tint]
  end
end
class Pen < Brush
end
class MarksController < ActionController::API
  def show
    item = Pen.new(5)
    render json: [item.read, item.compare(Brush.new(9))]
  end
end`
	checkArgumentResponse(t, source, `["hidden",[5,9]]`)
}

func TestSelfReaderBeforeImplicitParams(t *testing.T) {
	const source = `require "active_support/core_ext/module/attribute_accessors_per_thread"
class Ink
  thread_mattr_accessor :params
  def self.label
    self.params
  end
end
class MarksController < ActionController::API
  def show
    Ink.params = 7
    render json: [Ink.label]
  end
end`
	checkArgumentResponse(t, source, `[7]`)
}

func TestAttributeVisibility(t *testing.T) {
	code, err := compiler.Compile(map[string]string{
		"sample.rb": "class Sample; private; attr_accessor :note; public; attr_reader :index; end",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, registration := range []string{
		`v.method("Sample", "note", false, false,`,
		`v.method("Sample", "note=", false, false,`,
		`v.method("Sample", "index", false, true,`,
	} {
		if !strings.Contains(code, registration) {
			t.Fatalf("missing visibility registration %q", registration)
		}
	}
}

func TestRejectUnsafeAttributes(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"computed", "attr_reader resolve"},
		{"not an identifier", "attr_writer :'shade?'"},
		{"nonliteral", "attr_accessor :\"shade#{1}\""},
		{"empty", "attr_reader"},
		{"block", "attr_reader(:shade) {}"},
		{"explicit receiver", "self.attr_writer :shade"},
		{"duplicate", "attr_accessor :shade; attr_writer :shade"},
		{"same declaration", "attr_reader :shade, :shade"},
		{"thread accessor", "attr_writer :shade; thread_mattr_accessor :shade"},
		{"reader conflict", "def shade; 1; end; attr_reader :shade"},
		{"writer conflict", "attr_accessor :shade; def shade=(x); x; end"},
		{"constructor", "attr_reader :initialize"},
		{"protected", "protected; attr_reader :shade"},
		{"override", "def self.attr_reader(key); end; attr_reader :shade"},
		{"hook", "attr_reader :shade; def self.method_added(key); end"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "class Sample\n  " + tc.body + "\nend"
			code, err := compiler.Compile(map[string]string{"sample.rb": src})
			if err == nil || code != "" || !strings.Contains(err.Error(), "line 2:") {
				t.Fatalf("unsafe attribute declaration: %v", err)
			}
		})
	}
}

func TestAttributesRequirePlainClasses(t *testing.T) {
	for _, src := range []string{
		"module Brush; attr_reader :size; end",
		"class Base; attr_reader :shade; end; class Dye < Base; thread_mattr_accessor :shade; end",
		"class Base; attr_writer :shade; end; class Dye < Base; thread_mattr_accessor :shade; end",
		"class Dye < ActiveRecord::Base; attr_reader :size; end",
		"class MarksController < ActionController::API; attr_reader :size; end",
		"class Problem < StandardError; attr_reader :size; end",
		"class Paint; def self.attr_writer(key);end;end;class Shade < Paint;attr_writer :name;end",
	} {
		code, err := compiler.Compile(map[string]string{"declarations.rb": src})
		if err == nil || code != "" {
			t.Fatal("accepted unsupported attribute owner")
		}
	}
}
