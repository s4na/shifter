# Run the two synthetic write demos in separate processes and databases.
require "active_record"
require "json"
require "open3"
require "sqlite3"
require "tmpdir"

def run_stage(dir, stage, root, steps, enabled: true, text: false)
  db = File.join(dir, "#{stage}.db")
  ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: db)
  ActiveRecord::Schema.verbose = false
  load File.join(__dir__, "writes/db/schema.rb")
  ActiveRecord::Base.connection_pool.disconnect!
  result = File.join(dir, "#{stage}.json")
  env = { "SHIFTER_DB"=>db, "SHIFTER_WRITE"=>enabled ? "1" : nil, "RAILS_ENV"=>"test",
          "STEPS"=>JSON.generate(steps.map { |step| step.first(3) }), "REPORT"=>result }
  if root.end_with?("/go", "/commands")
    test = File.join(dir, "changes_test.go")
    harness = File.read(File.join(__dir__, "changes_test.go.txt"))
    harness = harness.sub("package main", "package commands") if root.end_with?("/commands")
    File.write(test, harness)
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
    if text
      http["body"] = observed.fetch("body")
      http["content_type"] = observed.fetch("content_type")
      want_type = expected.empty? ? nil : "text/plain; charset=utf-8"
      abort "#{stage} #{key}: #{http.inspect}" unless http["body"] == expected && http["content_type"] == want_type
    elsif expected != :exception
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

def compare_stages(dir, steps, results)
  requirements = File.join(dir, "requirements.json")
  keys = steps.each_with_index.to_h do |(method, path, _, _, expected, _), i|
    fields = %w[/http/status sqlite]
    fields.concat(%w[/http/body /http/content_type]) unless expected == :exception
    ["#{i+1} #{method} #{path}", fields]
  end
  File.write(requirements, JSON.generate(keys))
  results.combination(2) do |a,b|
    out, status = Open3.capture2("equiv", "traces", "--left", a, "--right", b, "--requirements", requirements)
    want = %w[http sqlite].to_h { |name| [name, {"match"=>steps.length}] }
    abort "Unexpected traces: #{out}" unless status.success? && JSON.parse(out) == want
    puts out
  end
end
