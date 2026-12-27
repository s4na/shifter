# Run only the synthetic stamp API against a fresh in-memory database.
require "rails"
require "action_controller/railtie"
require "active_record"
require "rack/mock"
require "json"

class StampCheck < Rails::Application
  config.load_defaults 8.1
  config.eager_load = false
  config.secret_key_base = SecureRandom.hex(64)
  config.logger = Logger.new(File::NULL)
  config.action_dispatch.show_exceptions = :none
end

StampCheck.initialize!
ActionController::API.wrap_parameters false
ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: ":memory:")
ActiveRecord::Schema.verbose = false
fixture = File.expand_path("../../../testdata/native-crud", __dir__)
%w[db/schema app/models/stamp app/controllers/stamps_controller config/routes].each do |file|
  require File.join(fixture, file)
end

client = Rack::MockRequest.new(StampCheck.routes)
JSON.parse(File.read(File.join(__dir__, "crud.json"))).each_with_index do |step, i|
  input = step["body"]&.to_json.to_s
  res = client.request(step.fetch("method"), step.fetch("path"), input: input, "CONTENT_TYPE" => "application/json")
  unless res.status == step.fetch("status") && res.body == step["reply"]&.to_json.to_s
    abort "step #{i} returned #{res.status} #{res.body.inspect}"
  end
  rows = Stamp.order(:id).map(&:attributes)
  abort "step #{i} stored #{rows.inspect}" unless rows == step.fetch("rows")
end
