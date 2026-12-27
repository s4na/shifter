# Exercise only the synthetic app under writes/ and its generated programs.
require_relative "change_runner"

FIRST = { "id"=>1, "label"=>"north", "lit"=>false, "watts"=>0 }.freeze
SECOND = { "id"=>2, "label"=>"south", "lit"=>nil, "watts"=>nil }.freeze
BRIGHT = FIRST.merge("watts"=>25).freeze
ON = SECOND.merge("lit"=>true).freeze
BLANK = { "label"=>["can't be blank"] }.freeze

# Error pages for exceptions are framework-specific. Check the status and
# stored rows even when the body is outside the contract.
STEPS = [
  ["GET", "/bulbs", nil, 200, [], []],
  ["POST", "/bulbs", { bulb: FIRST.merge("id"=>19, "extra"=>1) }, 201, FIRST, [FIRST]],
  ["POST", "/bulbs", { bulb: { label: "south" } }, 201, SECOND, [FIRST, SECOND]],
  ["GET", "/bulbs/1", nil, 200, FIRST, [FIRST, SECOND]],
  ["PATCH", "/bulbs/1", { bulb: { watts: 25 } }, 200, BRIGHT, [BRIGHT, SECOND]],
  ["PUT", "/bulbs/2", { bulb: { lit: true } }, 200, ON, [BRIGHT, ON]],
  ["POST", "/bulbs", { bulb: { watts: 5 } }, 422, BLANK, [BRIGHT, ON]],
  ["POST", "/bulbs", { bulb: { label: nil } }, 422, BLANK, [BRIGHT, ON]],
  ["POST", "/bulbs", { bulb: { label: "" } }, 422, BLANK, [BRIGHT, ON]],
  ["PATCH", "/bulbs/1", { bulb: { label: " \t", watts: 35 } }, 422, BLANK, [BRIGHT, ON]],
  ["PUT", "/bulbs/2", { bulb: { label: "\u3000", lit: false } }, 422, BLANK, [BRIGHT, ON]],
  ["PATCH", "/bulbs/999", { bulb: { ignored: 1 } }, 404, :exception, [BRIGHT, ON]],
  ["PATCH", "/bulbs/999", { bulb: { label: nil } }, 404, :exception, [BRIGHT, ON]],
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
  disabled = [STEPS[1].first(3) + [503, :exception, []], STEPS[0]]
  run_stage(dir, "go-readonly", go, disabled, enabled: false)
  run_stage(dir, "rails-readonly", restored, disabled, enabled: false)
  results = [original, go, restored].map.with_index { |root,i| run_stage(dir, i.to_s, root, STEPS) }
  compare_stages(dir, STEPS, results) if ARGV == ["--equiv"]
  puts "Rails -> Go -> Rails: #{STEPS.length} requests and committed snapshots passed at all 3 stages"
end
