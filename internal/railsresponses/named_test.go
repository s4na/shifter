package railsresponses

import "testing"

func TestNamedRedirectsOnlyAcceptDefaultsSuppliedByTheOriginHook(t *testing.T) {
	for _, test := range []struct {
		declaration string
		ok          bool
	}{
		{"def default_url_options; {host: configured_host, protocol: scheme, port: port}.compact; end", true},
		{"def default_url_options; {locale: :en}; end", false},
		{"def default_url_options; current_options; end", false},
		{"def url_options; {script_name: '/site'}; end", false},
		{"self.default_url_options = {format: :html}", false},
	} {
		files := map[string]string{"controller.rb": "class BaseController < ActionController::Base\n" +
			test.declaration + "\nend\nclass NotesController < BaseController\n" +
			"def show; redirect_to notes_url; end\nend"}
		r, err := InspectFiles(files, map[string]string{"notes": "/notes"})
		if err != nil || (len(r.Responses) == 1) != test.ok || (len(r.Issues) == 0) != test.ok {
			t.Fatal(test, err, r)
		}
	}
}

func TestNamedRedirectsIncludeParentAndModuleDeclarations(t *testing.T) {
	files := map[string]string{"controller.rb": `module Overrides
  included do
    def notes_path; "/elsewhere"; end
  end
end
class BaseController < ActionController::Base
  include Overrides
  def cards_url; "/cards-old"; end
end
class NotesController < BaseController
  def index
    redirect_to notes_path
    redirect_to cards_url
    respond_to do |format|
      format.json { redirect_to item_path(@item) }
      format.html { redirect_to item_path(@item) }
    end
  end
end`}
	paths := map[string]string{"notes": "/notes", "cards": "/cards", "item": "/items/:id"}
	r, err := InspectFiles(files, paths)
	if err != nil || len(r.Responses) != 1 || r.Responses[0].Kind != "route_redirect" ||
		r.Responses[0].Helper != "item_path" || len(r.Issues) != 3 {
		t.Fatal(err, r)
	}
}

func TestNamedRedirectsRequireKnownHelpersAndMatchingArguments(t *testing.T) {
	files := map[string]string{"controller.rb": `class NotesController < ApplicationController
  def show
    redirect_to notes_path
    redirect_to edit_card_url(@card), status: :see_other
    redirect_to notes_path(@note)
    redirect_to edit_card_url
    redirect_to edit_card_path(a: 1)
    redirect_to edit_card_path(@card, notice: "done")
    redirect_to edit_card_path(@card), notice: "done"
    redirect_to dynamic_url
    redirect_to helper.notes_path
    redirect_to overridden_path
    redirect_to edit_card_url(choose(@card))
  end
  private
  def overridden_path; "/elsewhere"; end
end`}
	paths := map[string]string{
		"notes": "/notes", "edit_card": "/cards/:id/edit", "overridden": "/overridden",
	}
	r, err := InspectFiles(files, paths)
	if err != nil || len(r.Responses) != 2 || len(r.Issues) != 9 {
		t.Fatal(err, r)
	}
	fixed, variable := r.Responses[0], r.Responses[1]
	if fixed.Helper != "notes_path" || fixed.Kind != "redirect" || fixed.Value != "/notes" ||
		variable.Helper != "edit_card_url" || variable.Kind != "route_redirect" || variable.Status != 303 || variable.Value != "/cards/:id/edit" {
		t.Fatal(r)
	}
	for _, invalid := range []string{"//example.invalid/:id", "/:id/:other", "/:id/..", "/a:id", "/:id?url="} {
		variable.Value = invalid
		if _, err := Generate(Report{Responses: []Reply{variable}}, true); err == nil {
			t.Fatal("accepted an invalid route template", invalid)
		}
	}
	standalone, err := InspectFiles(files, nil)
	if err != nil || len(standalone.Responses) != 0 || len(standalone.Issues) != 11 {
		t.Fatal(err, standalone)
	}
}
