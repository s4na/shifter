# Separate Rails applications need separate processes. Run only from full.rb.
require "json"
require "rack/mock"

root = ARGV.fetch(0)
if root == File.join(__dir__, "rails")
  require "rails"
  require "action_controller"
  require "active_record"

  class LampDemo < Rails::Application
    config.root = __dir__
    config.logger = Logger.new(nil)
  end

  ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: ENV.fetch("SHIFTER_DB"),
                                          readonly: true, pragmas: { journal_mode: "wal" })
  require_relative "rails/app/models/lamp"
  require_relative "rails/controller"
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
