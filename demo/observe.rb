# Separate Rails applications need separate processes. Run only from full.rb.
require "json"
require "rack/mock"

root = ARGV.fetch(0)
related = root == File.join(__dir__, "related")
if related || root == File.join(__dir__, "rails") || ENV["DEMO_VIEWS"] == root
  require "rails"
  require "action_controller"
  require "active_record"

  class LampDemo < Rails::Application
    config.root = __dir__
    config.logger = Logger.new(nil)
  end

  ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: ENV.fetch("SHIFTER_DB"),
                                          readonly: true, pragmas: { journal_mode: "wal" })
  if related
    require_relative "related/app/models/shelf"
    require_relative "related/app/models/book"
  else
    require_relative "rails/app/models/lamp"
  end
  if ENV["DEMO_VIEWS"] == root
    require "jbuilder"
    require "jbuilder/jbuilder_template"
    ActionView::Template.register_template_handler(:jbuilder, JbuilderHandler)
    ActionController::Base.prepend_view_path(File.join(root, "app/views"))
  end
  require File.join(root, "app/controllers", related ? "books_controller" : "lamps_controller")
  load File.join(root, "config/routes.rb")
  client = Rack::MockRequest.new(Rails.application.routes)
else
  require File.join(root, "config/environment")
  client = Rack::MockRequest.new(Rails.application)
end

responses = JSON.parse(ENV.fetch("DEMO_PATHS")).to_h do |path|
  reply = client.get(path, "HTTP_HOST" => "localhost")
  [path, { status: reply.status, content_type: reply["content-type"], body: JSON.parse(reply.body) }]
end
File.write(ENV.fetch("DEMO_HTTP"), JSON.generate(responses))
