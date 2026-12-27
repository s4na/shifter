package railsresponses

import "testing"

func TestCustomFlashTypesOnAnAncestorRequireReview(t *testing.T) {
	for _, change := range []string{
		"self._flash_types = []",
		"def self._flash_types; []; end",
		"self._flash_types.clear",
		"self._flash_types -= [:notice]",
	} {
		files := map[string]string{"controller.rb": "class BaseController < ActionController::Base\n" + change + `
end
class NotesController < BaseController
  def show; redirect_to archive_path, notice: "Saved."; end
end`}
		r, err := InspectFiles(files, map[string]string{"archive": "/archive"})
		if err != nil || len(r.Responses) != 0 || len(r.Issues) == 0 {
			t.Fatal(change, r, err)
		}
	}
}

func TestFlashTypesInAnIncludedModuleOnlyAffectItsUsers(t *testing.T) {
	files := map[string]string{
		"module.rb": `module ChangeOnInclude
  def self.included(base); base._flash_types -= [:notice]; end
end
module ChangeOnPrepend
  def self.prepended(base); base._flash_types -= [:alert]; end
end`,
		"controller.rb": `class BaseController < ActionController::Base
  include ChangeOnInclude
end
class NotesController < BaseController
  def show; redirect_to archive_path, notice: "Saved."; end
end
class ItemsController < ActionController::Base
  prepend ChangeOnPrepend
  def show; redirect_to archive_path, alert: "Warn."; end
end
class OtherController < ActionController::Base
  def show; redirect_to archive_path, notice: "Saved."; end
end`,
	}
	r, err := InspectFiles(files, map[string]string{"archive": "/archive"})
	if err != nil || len(r.Issues) != 2 || len(r.Responses) != 1 || r.Responses[0].Controller != "OtherController" {
		t.Fatal(r, err)
	}
}

func TestFlashOnlyForNamedRedirectsWithKnownBaseAndOneLiteral(t *testing.T) {
	files := map[string]string{"controller.rb": `class BaseController < ActionController::Base
end
class CardsController < BaseController
  def good; redirect_to archive_path, notice: "Saved."; end
  def warning; redirect_to archive_url, alert: "Try again.", status: 303; end
  def plain; redirect_to "/archive", notice: "Saved."; end
  def combined; redirect_to archive_path, notice: "Saved.", alert: "Warn."; end
  def dynamic; redirect_to archive_path, notice: message; end
  def interpolation; redirect_to archive_path, notice: "Hi #{@name}"; end
  def custom; redirect_to archive_path, flash: {custom: "Saved."}; end
  def ignored; redirect_to archive_path, alert: nil; end
  def other; redirect_to archive_path, notice: "Saved.", allow_other_host: true; end
  def unknown; redirect_to elsewhere_path, notice: "Saved."; end
  def format; respond_to { |f| f.json { redirect_to archive_path, notice: "Saved." } }; end
end
class APIController < ActionController::API
  def show; redirect_to archive_path, alert: "Warn."; end
end
class UnknownController < ExternalController
  def show; redirect_to archive_path, alert: "Warn."; end
end
class OverrideController < ActionController::Base
  def show; redirect_to archive_path, alert: "Warn."; end
  private
  def flash; {}; end
end`}
	standalone, err := InspectFiles(files, nil)
	if err != nil || len(standalone.Responses) != 0 || len(standalone.Issues) != 14 {
		t.Fatal(standalone, err)
	}
	r, err := InspectFiles(files, map[string]string{"archive": "/archive"})
	if err != nil || len(r.Responses) != 2 || len(r.Issues) != 12 {
		t.Fatal(r, err)
	}
	first, next := r.Responses[0], r.Responses[1]
	if first.Flash == nil || *first.Flash != (Flash{Kind: "notice", Message: "Saved."}) ||
		next.Status != 303 || next.Flash == nil || *next.Flash != (Flash{Kind: "alert", Message: "Try again."}) {
		t.Fatal(first, next)
	}
	if _, err := Generate(r, true); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []Flash{{Kind: "other"}, {Kind: "notice", Message: string([]byte{255})}} {
		r.Responses[0].Flash = &invalid
		if _, err := Generate(r, true); err == nil {
			t.Fatal("accepted an invalid message", invalid)
		}
	}
	r.Responses[0] = first
	r.Responses[0].Helper = ""
	if _, err := Generate(r, true); err == nil {
		t.Fatal("accepted an unnamed redirect")
	}
}
