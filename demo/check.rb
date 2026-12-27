# Run only the synthetic applications under demo/.
require "tmpdir"
require "fileutils"
require "json"
require "rails"
require "action_controller"
require "active_record"
require "sqlite3"
require "rack/mock"

class LampDemo < Rails::Application
  config.root = __dir__
  config.logger = Logger.new(nil)
end

EXPECTED = {
  "/halls/east/lamps" => [200, [
    { "id" => 1, "hall" => "east", "watts" => 0 },
    { "id" => 3, "hall" => "east", "watts" => nil }
  ]],
  "/halls/west/lamps" => [200, [{ "id" => 2, "hall" => "west", "watts" => 40 }]],
  "/halls/empty/lamps" => [200, []],
  "/lamps/2" => [200, { "id" => 2, "hall" => "west", "watts" => 40 }],
  "/lamps/3" => [200, { "id" => 3, "hall" => "east", "watts" => nil }],
  "/lamps/9" => [404, { "error" => "missing" }]
}.freeze

def prepare(source, db)
  if source == "rails"
    ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: db)
    ActiveRecord::Schema.verbose = false
    load File.join(__dir__, "rails/db/schema.rb")
    ActiveRecord::Base.connection_pool.disconnect!
  end
  SQLite3::Database.open(db) do |connection|
    connection.execute_batch(File.read("go/schema.sql")) if source == "go"
    connection.execute("INSERT INTO lamps VALUES (3, 'east', NULL), (2, 'west', 40), (1, 'east', 0)")
  end
end

def check_rails(source, dir)
  db = File.join(dir, "#{source}.sqlite3")
  prepare(source, db)
  ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: db, readonly: true,
                                          pragmas: { journal_mode: source == "rails" ? "wal" : "delete" })
  Rails.application.routes.clear!
  if source == "rails"
    require_relative "rails/app/models/lamp"
    require_relative "rails/controller"
    load File.join(__dir__, "rails/config/routes.rb")
  else
    require File.join(dir, "models/shifted_records")
    require File.join(dir, "reads/shifted_queries")
    require_relative "port"
    load File.join(dir, "router/config/routes.rb")
  end
  client = Rack::MockRequest.new(Rails.application.routes)
  replies = EXPECTED.to_h do |path, want|
    response = client.get(path)
    body = JSON.parse(response.body)
    abort "#{source} #{path}: #{response.status} #{body.inspect}" unless [response.status, body] == want
    [path, { status: response.status, body: }]
  end
  File.write(File.join(dir, "#{source}.json"), JSON.generate(replies))
ensure
  ActiveRecord::Base.connection_pool.disconnect!
end

Dir.chdir(__dir__)
ENV.update("GOWORK" => "off", "GOPROXY" => "off", "GOTOOLCHAIN" => "local")
Dir.mktmpdir do |dir|
  cli = File.join(dir, "shifter")
  system("go", "build", "-o", cli, "./cmd/shifter", chdir: "..", exception: true)
  FileUtils.cp(Dir["go/{*.go,go.mod,go.sum}"], dir)
  system(cli, "routes", "to-go", "rails", "#{dir}/shifted", exception: true)
  system(cli, "records", "to-go", "rails/db/schema.rb", "#{dir}/records", exception: true)
  system(cli, "queries", "to-go", "rails", "#{dir}/queries", exception: true)
  system(cli, "routes", "to-rails", "go", "#{dir}/router", exception: true)
  system(cli, "records", "to-rails", "go/schema.sql", "#{dir}/models", exception: true)
  system(cli, "queries", "to-rails", "go", "#{dir}/reads", exception: true)
  %w[rails go].each { |source| check_rails(source, dir) }
  system("go", "test", "-mod=readonly", "-tags=migrated", "-vet=all", "-count=1", "-v", "./...",
         chdir: dir, exception: true)
  puts "#{EXPECTED.size} GET cases passed in each direction"
end
