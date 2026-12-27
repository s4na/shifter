package responses

import "testing"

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
	r, err := InspectRails(files, paths)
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
		if _, err := GenerateGo(RailsReport{Responses: []RailsReply{variable}}, true); err == nil {
			t.Fatal("accepted an invalid route template", invalid)
		}
	}
	standalone, err := InspectRails(files, nil)
	if err != nil || len(standalone.Responses) != 0 || len(standalone.Issues) != 11 {
		t.Fatal(err, standalone)
	}
}
