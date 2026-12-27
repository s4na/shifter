# A generated Rails server must satisfy the same cases as the Go fixture.
require "sqlite3"
require "rack/mock"
require "json"

fixture = File.expand_path("../../../testdata/native-go", __dir__)
ENV["SHIFTER_DATABASE"] = File.expand_path("example.sqlite3")
ENV["SHIFTER_DRIVER"] = "sqlite3"
ENV["SHIFTER_NETWORK"] = ""
db = SQLite3::Database.new(ENV.fetch("SHIFTER_DATABASE"))
db.execute_batch(File.read(File.join(fixture, "setup.sql")))
db.close
require File.expand_path("config/environment")
client = Rack::MockRequest.new(Rails.application)
JSON.parse(File.read(File.join(fixture, "cases.json"))).each_with_index do |(method, path, stamp, body, status, reply), i|
  r = client.request(method, path, "HTTP_X_STAMP" => stamp, "HTTP_HOST" => "localhost",
                     "CONTENT_TYPE" => "application/json", input: body)
  abort "case #{i} returned #{r.status} #{r.body.inspect}" unless r.status == status && r.body == reply
end
