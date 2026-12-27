# This driver runs only the checked-in synthetic fixture.
require "rails"
require "action_controller/railtie"
require "active_record"
require "rack/mock"
require "json"

class TideCheck < Rails::Application
  config.eager_load = false
  config.secret_key_base = SecureRandom.hex(64)
  config.logger = Logger.new(File::NULL)
  config.hosts.clear
  config.action_dispatch.show_exceptions = :none
end

TideCheck.initialize!
ActionDispatch::Request.parameter_parsers = {}
ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: ":memory:")
File.read(File.join(__dir__, "schema.sql")).split(";").each do |sql|
  ActiveRecord::Base.connection.execute(sql) unless sql.strip.empty?
end
fixture = File.expand_path("../../../testdata/native", __dir__)
%w[models/mark models/pool controllers/base_controller controllers/clocks_controller controllers/tides_controller].each do |file|
  require File.join(fixture, "app", file)
end
require File.join(fixture, "config/routes")
client = Rack::MockRequest.new(TideCheck.routes)
JSON.parse(File.read(File.join(__dir__, "cases.json"))).each_with_index do |(verb, path, badge, body, status, reply), i|
  headers = { input: body, "CONTENT_TYPE" => "application/json" }
  headers["HTTP_X_BADGE"] = badge unless badge.empty?
  res = client.request(verb, path, headers)
  abort "case #{i} returned #{res.status} #{res.body.inspect}" unless res.status == status && res.body == reply
end
