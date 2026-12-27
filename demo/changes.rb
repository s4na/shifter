# Exercise only the synthetic app under writes/ and its generated programs.
require "active_record"
require "json"
require "open3"
require "sqlite3"
require "tmpdir"

FIRST = { "id"=>1, "label"=>"north", "lit"=>false, "watts"=>0 }.freeze
SECOND = { "id"=>2, "label"=>"south", "lit"=>nil, "watts"=>nil }.freeze
BRIGHT = FIRST.merge("watts"=>25).freeze
ON = SECOND.merge("lit"=>true).freeze

# Error pages for exceptions are framework-specific. Check the status and
# stored rows even when the body is outside the contract.
STEPS = [
  ["GET", "/bulbs", nil, 200, [], []],
  ["POST", "/bulbs", { bulb: FIRST.merge("id"=>19, "extra"=>1) }, 201, FIRST, [FIRST]],
  ["POST", "/bulbs", { bulb: { label: "south" } }, 201, SECOND, [FIRST, SECOND]],
  ["GET", "/bulbs/1", nil, 200, FIRST, [FIRST, SECOND]],
  ["PATCH", "/bulbs/1", { bulb: { watts: 25 } }, 200, BRIGHT, [BRIGHT, SECOND]],
  ["PUT", "/bulbs/2", { bulb: { lit: true } }, 200, ON, [BRIGHT, ON]],
  ["POST", "/bulbs", { bulb: { label: "north" } }, 500, :exception, [BRIGHT, ON]],
  ["PATCH", "/bulbs/2", { bulb: { label: "north", watts: 33 } }, 500, :exception, [BRIGHT, ON]],
  ["PATCH", "/bulbs/2", { bulb: { ignored: 1 } }, 400, :exception, [BRIGHT, ON]],
  ["DELETE", "/bulbs/1", nil, 204, nil, [ON]],
  ["DELETE", "/bulbs/1", nil, 404, :exception, [ON]],
  ["GET", "/bulbs", nil, 200, [ON], [ON]],
  ["GET", "/bulbs/1", nil, 404, { "error"=>"missing" }, [ON]],
  ["DELETE", "/bulbs/2", nil, 204, nil, []],
  ["GET", "/bulbs", nil, 200, [], []]
].freeze

def run_stage(dir, stage, root, enabled)
  db = File.join(dir, "#{stage}.db")
  ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: db)
  ActiveRecord::Schema.verbose = false
  load File.join(__dir__, "writes/db/schema.rb")
  ActiveRecord::Base.connection_pool.disconnect!
  result = File.join(dir, "#{stage}.json")
  steps = enabled ? STEPS : [STEPS[1].first(3) + [503, :exception, []], STEPS[0]]
  env = { "SHIFTER_DB"=>db, "SHIFTER_WRITE"=>enabled ? "1" : nil, "RAILS_ENV"=>"test",
          "STEPS"=>JSON.generate(steps.map { |step| step.first(3) }), "REPORT"=>result }
  if root.end_with?("/go")
    test = File.join(dir, "changes_test.go")
    File.write(test, File.read(File.join(__dir__, "changes_test.go.txt")))
    overlay = File.join(dir, "overlay.json")
    File.write(overlay, JSON.generate("Replace"=>{ File.join(File.realpath(root), "changes_test.go")=>File.realpath(test) }))
    system(env, "go", "test", "-overlay", overlay, "-count=1", "-vet=all", "-mod=readonly",
           "-run", "^TestChanges$", ".", chdir: root, exception: true)
  else
    system(env, RbConfig.ruby, File.join(__dir__, "changes_rails.rb"), root, chdir: dir, exception: true)
  end
  data = JSON.parse(File.read(result))
  abort "Wrong step count" unless data.length == steps.length
  output = steps.each_with_index.to_h do |(method, path, _, status, expected, records), index|
    key = "#{index + 1} #{method} #{path}"
    observed = data.fetch(index)
    http = { "status"=>observed.fetch("status") }
    rows = records.map { |r| [r["id"], r["label"], r["watts"], { true=>1, false=>0, nil=>nil }.fetch(r["lit"])] }
    unless http["status"] == status && observed.fetch("rows").eql?(rows)
      abort "#{stage} #{key}: expected #{status} and #{rows.inspect}, got #{observed.inspect}"
    end
    unless expected == :exception
      body = observed.fetch("body")
      http["body"] = body.empty? ? nil : JSON.parse(body)
      http["content_type"] = observed["content_type"]
      want_type = status == 204 ? nil : "application/json; charset=utf-8"
      abort "#{stage} #{key}: #{http.inspect}" unless http["body"].eql?(expected) && http["content_type"] == want_type
    end
    [key, { "http"=>http, "sqlite"=>observed.fetch("rows") }]
  end
  File.write(result, JSON.generate(output))
  result
end

abort "Usage: ruby demo/changes.rb [--equiv]" unless ARGV.empty? || ARGV == ["--equiv"]
ENV.update("GOWORK"=>"off", "GOPROXY"=>"off", "GOTOOLCHAIN"=>"local")
Dir.mktmpdir do |dir|
  cli = File.join(dir, "shifter")
  system("go", "build", "-o", cli, "./cmd/shifter", chdir: File.dirname(__dir__), exception: true)
  original = File.join(__dir__, "writes")
  go = File.join(dir, "go")
  restored = File.join(dir, "rails")
  system(cli, "app", "to-go", original, go, exception: true)
  system(cli, "app", "to-rails", go, restored, exception: true)
  run_stage(dir, "go-readonly", go, false)
  run_stage(dir, "rails-readonly", restored, false)
  results = [original, go, restored].map.with_index { |root,i| run_stage(dir, i.to_s, root, true) }
  if ARGV == ["--equiv"]
    requirements = File.join(dir, "requirements.json")
    keys = STEPS.each_with_index.to_h { |(method,path,*),i| ["#{i+1} #{method} #{path}", %w[http sqlite]] }
    File.write(requirements, JSON.generate(keys))
    results.combination(2) do |a,b|
      out, status = Open3.capture2("equiv", "traces", "--left", a, "--right", b, "--requirements", requirements)
      want = %w[http sqlite].to_h { |name| [name, {"match"=>STEPS.length}] }
      abort "Unexpected traces: #{out}" unless status.success? && JSON.parse(out) == want
      puts out
    end
  end
  puts "Rails -> Go -> Rails: #{STEPS.length} requests and committed snapshots passed at all 3 stages"
end
