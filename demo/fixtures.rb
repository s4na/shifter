# Synthetic inputs and independent expectations for both lamp demos.
require "active_record"
require "sqlite3"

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
    connection.execute_batch(File.read(File.join(__dir__, "go/schema.sql"))) if source == "go"
    connection.execute("INSERT INTO lamps VALUES (3, 'east', NULL), (2, 'west', 40), (1, 'east', 0)")
  end
end

def snapshot(db)
  SQLite3::Database.open(db, readonly: true) do |connection|
    return connection.execute("SELECT id, hall, watts FROM lamps ORDER BY id")
  end
end
