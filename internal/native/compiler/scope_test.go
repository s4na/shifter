package compiler

import (
	"strings"
	"testing"
)

func TestCompileRoutesWithIsolatedFrameworkClasses(t *testing.T) {
	files := map[string]string{
		"app/channels/namespace.rb": "module Wire; end",
		"app/controllers/base.rb": `class Base < ActionController::API
  before_action :guard
  private
  def guard
    head :forbidden if Gate.closed?
  end
end`,
		"app/jobs/panel.rb": `class PanelController < Base
  def show
    head :ok
  end
end`,
		"app/services/gate.rb": `class Gate
  def self.closed?
    true
  end
end`,
	}
	route := map[string]string{"panel#show": "PanelController"}
	want, err := CompileRoutes(files, route)
	if err != nil {
		t.Fatal(err)
	}
	ordered(t, want, `c.constant("::Gate")`, `v.before("Base", "guard"`, `v.method("Gate", "closed?"`)
	files["app/misc.rb"] = `class ApplicationJob < ActiveJob::Base; end
class ApplicationMailer < ActionMailer::Base
  default from: "robot@example.test"
  layout "notices"
end
module Wire
  class Service < ActionCable::Connection::Base
    identified_by :visitor
  end
  class Stream < ActionCable::Channel::Base
    def subscribed
      stream_from "updates"
    end
  end
end`
	files["app/controllers/notifications.rb"] = `class AlertMailer < ApplicationMailer
  def inform
    mail(subject: "notice")
  end
end
class AlertJob < ApplicationJob
  queue_as :low
  def perform
    AlertMailer.inform.deliver_now
  end
end`
	got, err := CompileRoutes(files, route)
	if err != nil || got != want {
		t.Fatalf("unrelated classes changed the generated API: %v", err)
	}
	if code, err := Compile(files); err == nil || code != "" {
		t.Fatal("standalone compilation must still validate every class")
	}
}

func TestCompileRoutesRejectsUnsafeIsolation(t *testing.T) {
	const worker = `class Reminder < ActiveJob::Base
  def perform
    send_notification
  end
end
`
	const action = "def show; head :ok; end"
	for _, tc := range []struct{ name, extra, body string }{
		{"direct reference", "", "def show; Reminder.perform_later; head :ok; end"},
		{"filter", "", "before_action :guard; def guard; Reminder; end; " + action},
		{"service", "class Check; def self.allowed?; Reminder; end; end", "def show; Check.allowed?; head :ok; end"},
		{"shadowing", "class PanelController::Check < Reminder; end; class Check; end", "def show; Check; head :ok; end"},
		{"nested references", "", "def show; Reminder::Token; head :ok; end"},
		{"exception handler", "", "rescue_from Reminder do; head :ok; end; " + action},
		{"unknown exception", "", "rescue_from Missing do; head :ok; end; " + action},
		{"class hook", "class Hidden < Reminder; def self.inherited(child); record(child); end; end", action},
		{"initializer", "class Hidden < Reminder; VALUE = log(); end", action},
		{"block", "class Hidden < Reminder; queue_as { log() }; end", action},
		{"dynamic default", "class Hidden < ActionMailer::Base; default from: lookup; end", action},
		{"reopened worker", "class Reminder; end", action},
		{"reopened method", "module Layer; def gate; end; end; module Layer; end", action},
		{"reopened with call", "module Layer; end; module Layer; remove_method :gate; end", action},
		{"reopened with constant", "module Layer; end; module Layer; A = false; end", action},
		{"duplicate in namespace", "module Layer; class A; end; end; module Layer; class A; end; end", action},
		{"reopened framework", "class ActiveJob::Base; end", action},
		{"patch inside namespace", "module Kernel; def guard; end; end", action},
		{"patch inside worker", "class Reminder::Check; end", action},
		{"unknown base", "class Hidden < Missing; end", action},
		{"malformed", "class Hidden < Reminder", action},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{
				"controller.rb":         "class PanelController < ActionController::API\n" + tc.body + "\nend",
				"app/jobs/unrelated.rb": worker + tc.extra,
			}
			code, err := CompileRoutes(files, map[string]string{"panel#show": "PanelController"})
			if err == nil || code != "" || !strings.Contains(err.Error(), "line ") {
				t.Fatalf("want a compiler rejection, got %q, %v", code, err)
			}
		})
	}
}
