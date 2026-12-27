# Include an orphan to distinguish a skipped parent check from an empty result.
module RelatedFixtures
  CASES = {
    "/shelves/1/books" => [200, [{ "id" => 1, "title" => "Lake" }, { "id" => 3, "title" => nil }]],
    "/shelves/2/books" => [200, [{ "id" => 2, "title" => "Leaf" }]],
    "/shelves/3/books" => [200, []],
    "/shelves/4/books" => [404, { "error" => "no shelf" }],
    "/shelves/1/books/blue" => [200, [{ "id" => 3, "title" => nil, "shade" => "blue" }]],
    "/shelves/2/books/blue" => [200, []],
    "/shelves/3/books/blue" => [200, []],
    "/shelves/4/books/blue" => [404, { "error" => "no shelf" }],
    "/shelves/invalid/books" => [404, { "error" => "no shelf" }]
  }.freeze

  ROWS = {
    "shelves" => [[1, "A"], [2, "B"], [3, "C"]],
    "books" => [[1, 1, "Lake", "blue"], [2, 2, "Leaf", "green"], [3, 1, nil, "blue"], [4, 4, "Sun", "blue"]]
  }.freeze

  def self.prepare(db)
    ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: db)
    ActiveRecord::Schema.verbose = false
    load File.join(__dir__, "related/db/schema.rb")
    ActiveRecord::Base.connection_pool.disconnect!
    SQLite3::Database.open(db) do |connection|
      ROWS.fetch("shelves").each { |row| connection.execute("INSERT INTO shelves VALUES (?, ?)", row) }
      ROWS.fetch("books").each { |row| connection.execute("INSERT INTO books VALUES (?, ?, ?, ?)", row) }
    end
  end

  def self.snapshot(db)
    SQLite3::Database.open(db, readonly: true) do |connection|
      return {
        "shelves" => connection.execute("SELECT id, title FROM shelves ORDER BY id"),
        "books" => connection.execute("SELECT id, shelf_id, title, shade FROM books ORDER BY id")
      }
    end
  end
end
