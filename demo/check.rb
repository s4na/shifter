# Run only the synthetic applications under demo/.
require "tmpdir"
require "fileutils"
require "json"
require "open3"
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

def get(client, path)
  response = client.get(path)
  { "status" => response.status, "body" => JSON.parse(response.body) }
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
    reply = get(client, path)
    abort "#{source} #{path}: #{reply.inspect}" unless reply.values_at("status", "body") == want
    [path, reply]
  end
  File.write(File.join(dir, "#{source}.json"), JSON.generate(replies))
  yield client, db if block_given?
ensure
  ActiveRecord::Base.connection_pool.disconnect!
end

def snapshot(db)
  SQLite3::Database.open(db, readonly: true) do |connection|
    return connection.execute("SELECT id, hall, watts FROM lamps ORDER BY id")
  end
end

def compare_traces(dir, original, migrated, http: 0, sqlite: 0)
  left, right = %w[left right].map { |side| File.join(dir, "#{side}.json") }
  File.write(left, JSON.generate(original))
  File.write(right, JSON.generate(migrated))
  output, status = Open3.capture2("equiv", "traces", "--left", left, "--right", right)
  expected = {
    "http" => { "match" => EXPECTED.size * 2 - http },
    "sqlite" => { "match" => 2 - sqlite }
  }
  expected["http"]["different"] = http if http.positive?
  expected["sqlite"]["different"] = sqlite if sqlite.positive?
  expected_exit = (http + sqlite).positive? ? 1 : 0
  unless status.exitstatus == expected_exit && JSON.parse(output) == expected
    abort "Unexpected equiv result: #{status} #{output}"
  end
  puts "equiv traces: #{output}"
rescue Errno::ENOENT => error
  abort "Cannot run equiv traces (#{error.message})"
end

def check_equiv(dir, client, db, rails_rows)
  original, migrated = {}, {}
  %w[rails go].each do |source|
    rails = JSON.parse(File.read("#{dir}/#{source}.json"))
    go = JSON.parse(File.read("#{dir}/#{source}-go.json"))
    before, after = source == "rails" ? [rails, go] : [go, rails]
    EXPECTED.each_key do |path|
      original["#{source} #{path}"] = { http: before.fetch(path) }
      migrated["#{source} #{path}"] = { http: after.fetch(path) }
    end
    go_rows = snapshot("#{dir}/#{source}.sqlite3")
    before, after = source == "rails" ? [rails_rows.fetch(source), go_rows] : [go_rows, rails_rows.fetch(source)]
    original["#{source} rows"] = { sqlite: before }
    migrated["#{source} rows"] = { sqlite: after }
  end
  compare_traces(dir, original, migrated)

  # A row outside the requested halls changes only the recorded DB state.
  SQLite3::Database.open(db) { |c| c.execute("INSERT INTO lamps VALUES (8, 'extra', 30)") }
  EXPECTED.each_key { |path| migrated["go #{path}"] = { http: get(client, path) } }
  migrated["go rows"] = { sqlite: snapshot(db) }
  compare_traces(dir, original, migrated, sqlite: 1)

  # Now the previously missing record also changes one HTTP response.
  SQLite3::Database.open(db) { |c| c.execute("INSERT INTO lamps VALUES (9, 'extra', 60)") }
  reply = get(client, "/lamps/9")
  expected = { "id" => 9, "hall" => "extra", "watts" => 60 }
  abort "Expected the new lamp" unless reply == { "status" => 200, "body" => expected }
  migrated["go /lamps/9"] = { http: reply }
  migrated["go rows"] = { sqlite: snapshot(db) }
  compare_traces(dir, original, migrated, http: 1, sqlite: 1)
end

with_equiv = ARGV == ["--equiv"]
abort "Usage: ruby demo/check.rb [--equiv]" unless ARGV.empty? || with_equiv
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
  check_rails("rails", dir)
  check_rails("go", dir) do |client, db|
    if with_equiv
      rails_rows = %w[rails go].to_h { |name| [name, snapshot("#{dir}/#{name}.sqlite3")] }
    end
    system({ "DEMO_EQUIV" => with_equiv ? "1" : nil }, "go", "test", "-mod=readonly",
           "-tags=migrated", "-vet=all", "-count=1", "-v", "./...", chdir: dir, exception: true)
    check_equiv(dir, client, db, rails_rows) if with_equiv
  end
  puts "#{EXPECTED.size} GET cases passed in each direction"
end
