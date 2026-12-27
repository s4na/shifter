# Exercise complete applications generated from the trusted demo fixtures.
require "fileutils"
require "json"
require "open3"
require "tmpdir"
require_relative "fixtures"

WITH_VIEWS = ARGV.delete("--views")
RELATED = ARGV.delete("--related")
abort "Choose one fixture" if RELATED && WITH_VIEWS
require_relative "related_fixtures" if RELATED
CASES = RELATED ? RelatedFixtures::CASES : EXPECTED
ROWS = [[1, "east", 0], [2, "west", 40], [3, "east", nil]].freeze
REQUIREMENTS = CASES.keys.to_h do |path|
  [path, %w[/http/status /http/content_type /http/body]]
end.merge("rows" => ["sqlite"]).freeze

# Compile the probe as a test without writing to either application tree.
def observe_go(root, dir, env)
  probe = File.read(File.join(__dir__, "observe_test.go.txt"))
  if root == File.join(__dir__, "go")
    # Only the handwritten source uses an API receiver to build its router.
    probe.sub!("package main", "package lamps")
    probe << <<~GO

      func Handler(db *sql.DB) (http.Handler, error) {
          return API{DB: db}.Handler(), nil
      }
    GO
  end
  test = File.join(dir, "observe_test.go")
  overlay = File.join(dir, "overlay.json")
  File.write(test, probe)
  # Go resolves symlinks in the package directory, including temporary roots.
  virtual = File.join(File.realpath(root), "observe_test.go")
  File.write(overlay, JSON.generate("Replace" => { virtual => File.realpath(test) }))
  system(env, "go", "test", "-overlay", overlay, "-count=1", "-vet=all", "-mod=readonly",
         "-run", "^TestLampHTTP$", ".", chdir: root, exception: true)
end

def observe(source, language, root, dir)
  Dir.mkdir(dir)
  db = File.join(dir, "lamps.sqlite3")
  RELATED ? RelatedFixtures.prepare(db) : prepare(source, db)
  env = { "SHIFTER_DB" => db, "DEMO_PATHS" => JSON.generate(CASES.keys),
          "DEMO_HTTP" => File.join(dir, "http.json") }
  env["DEMO_VIEWS"] = root if WITH_VIEWS && root.end_with?("/view_app")
  if language == "go"
    observe_go(root, dir, env)
  else
    system(env, RbConfig.ruby, File.join(__dir__, "observe.rb"), root, chdir: dir, exception: true)
  end

  responses = JSON.parse(File.read(env.fetch("DEMO_HTTP")))
  media = source == "go" ? "application/json" : "application/json; charset=utf-8"
  expected = WITH_VIEWS ? VIEW_EXPECTED : CASES
  expected.each do |path, (status, body)|
    want = { "status" => status, "content_type" => media, "body" => body }
    got = responses.fetch(path)
    next if got.eql?(want)

    abort "#{File.basename(dir)} (#{language}) GET #{path}: #{got.inspect}, expected #{want.inspect}"
  end
  rows = RELATED ? RelatedFixtures.snapshot(db) : snapshot(db)
  abort "#{source} / #{language}: unexpected rows: #{rows.inspect}" unless rows.eql?(RELATED ? RelatedFixtures::ROWS : ROWS)
  responses.transform_values { |response| { "http" => response } }.merge("rows" => { "sqlite" => rows })
end

def compare(dir, left, right, missing: nil)
  File.write(File.join(dir, "left.json"), JSON.generate(left))
  File.write(File.join(dir, "right.json"), JSON.generate(right))
  output, status = Open3.capture2("equiv", "traces", "--left", "left.json", "--right", "right.json",
                                 "--requirements", "requirements.json", chdir: dir)
  want = { "http" => { "match" => CASES.size }, "sqlite" => { "match" => 1 } }
  if missing
    counts = want.fetch(missing)
    counts["unknown"] = 1
    counts["match"] -= 1
    counts.delete("match") if counts["match"].zero?
  end
  unless status.exitstatus == (missing ? 2 : 0) && JSON.parse(output) == want
    abort "Unexpected equiv result: #{status} #{output}"
  end
  puts "equiv traces: #{output}"
rescue Errno::ENOENT => error
  abort "Cannot run equiv traces (#{error.message})"
end

def verify_traces(dir, stages)
  File.write(File.join(dir, "requirements.json"), JSON.generate(REQUIREMENTS))
  stages.combination(2) { |left, right| compare(dir, left, right) }

  # A requirement comes from the test plan, independent of either recording.
  first, last = stages.first, stages.last
  compare(dir, first.except("rows"), last.except("rows"), missing: "sqlite")
  path = CASES.keys.first
  compare(dir, first.merge(path => {}), last.merge(path => {}), missing: "http")
  # A status alone must never stand in for a missing response body.
  incomplete = [first, last].map do |data|
    data.merge(path => { "http" => data.fetch(path).fetch("http").except("body") })
  end
  compare(dir, *incomplete, missing: "http")
end

# Reuse the Rails routes, model and schema, changing the controller and views.
def view_app(dir)
  root = File.join(dir, "view_app")
  FileUtils.cp_r(File.join(__dir__, "rails"), root)
  FileUtils.cp_r(File.join(__dir__, "view_app", "."), root)
  root
end

VIEW_EXPECTED = {
  "/halls/east/lamps" => [200, [{ "id" => 1, "power" => 0 }, { "id" => 3, "power" => nil }]],
  "/halls/west/lamps" => [200, [{ "id" => 2, "power" => 40 }]],
  "/halls/empty/lamps" => [200, []],
  "/lamps/2" => [200, { "id" => 2, "power" => 40 }],
  "/lamps/3" => [200, { "id" => 3, "power" => nil }],
  "/lamps/9" => [404, { "error" => "missing" }]
}.freeze

abort "Usage: ruby demo/full.rb [--views | --related] [--equiv]" unless ARGV.empty? || ARGV == ["--equiv"]
ENV.update("GOWORK" => "off", "GOPROXY" => "off", "GOTOOLCHAIN" => "local")
Dir.mktmpdir do |dir|
  cli = File.join(dir, "shifter")
  system("go", "build", "-o", cli, "./cmd/shifter", chdir: File.dirname(__dir__), exception: true)
  directions = WITH_VIEWS || RELATED ? [%w[rails go]] : [%w[rails go], %w[go rails]]
  directions.each do |source, target|
    original = WITH_VIEWS ? view_app(dir) : File.join(__dir__, RELATED ? "related" : source)
    translated = File.join(dir, "to-#{target}")
    restored = File.join(dir, "back-to-#{source}")
    system(cli, "app", "to-#{target}", original, translated, exception: true)
    system(cli, "app", "to-#{source}", translated, restored, exception: true)

    apps = [[source, original], [target, translated], [source, restored]]
    stages = apps.map.with_index do |(language, root), i|
      observe(source, language, root, File.join(dir, "#{source}-#{i}"))
    end
    abort "#{source}: recordings differ" unless stages.uniq.one?
    verify_traces(dir, stages) if ARGV == ["--equiv"]
    puts "#{source} -> #{target} -> #{source}: #{CASES.size} GET cases and SQLite rows passed at all 3 stages"
  end
end
