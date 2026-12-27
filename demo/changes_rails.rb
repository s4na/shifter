# A separate process for each Rails app in the synthetic write demo.
require "sqlite3"
require "json"
require "rack/mock"

root = ARGV.fetch(0)
if root == File.join(__dir__, "writes")
  require "rails"
  require "action_controller/railtie"
  ENV["DATABASE_URL"] = "sqlite3:" + ENV.fetch("SHIFTER_DB")
  require "active_record/railtie"

  class BulbDemo < Rails::Application
    config.load_defaults 8.1
    config.root = File.join(__dir__, "writes")
    config.logger = Logger.new(nil)
    config.secret_key_base = SecureRandom.hex(64)
    config.api_only = true
    config.eager_load = false
  end
  Rails.application.initialize!
else
  require File.join(root, "config/environment")
end

client = Rack::MockRequest.new(Rails.application)
SQLite3::Database.open(ENV.fetch("SHIFTER_DB"), readonly: true) do |db|
  data = JSON.parse(ENV.fetch("STEPS")).map do |method,path,body|
    request = { "HTTP_HOST"=>"localhost", "HTTP_ACCEPT"=>"application/json" }
    request.update("CONTENT_TYPE"=>"application/json", input: JSON.generate(body)) if body
    response = client.request(method, path, request)
    { status: response.status, content_type: response["Content-Type"], body: response.body,
      rows: db.execute("SELECT id, label, watts, lit FROM bulbs ORDER BY id") }
  end
  File.write(ENV.fetch("REPORT"), JSON.generate(data))
end
