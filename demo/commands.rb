# Compare an independently written net/http API with both generated servers.
require_relative "change_runner"

NORTH = { "id"=>1, "label"=>"north" }.freeze
SOUTH = { "id"=>2, "label"=>"south" }.freeze
EAST = NORTH.merge("label"=>"east wing").freeze
ON = SOUTH.merge("lit"=>true).freeze
STEPS = [
  ["POST", "/bulbs/north", nil, 201, "", [NORTH]],
  ["POST", "/bulbs/south", nil, 201, "", [NORTH, SOUTH]],
  ["POST", "/bulbs/north", nil, 409, "unavailable label\n", [NORTH, SOUTH]],
  ["PATCH", "/bulbs/1/south", nil, 409, "rename failed\n", [NORTH, SOUTH]],
  ["PATCH", "/bulbs/1/east%20wing", nil, 204, "", [EAST, SOUTH]],
  ["PATCH", "/bulbs/9/missing", nil, 404, "404 page not found\n", [EAST, SOUTH]],
  ["PUT", "/bulbs/2/on", nil, 204, "", [EAST, ON]],
  ["PUT", "/bulbs/9/on", nil, 204, "", [EAST, ON]],
  ["DELETE", "/bulbs/1", nil, 204, "", [ON]],
  ["DELETE", "/bulbs/1", nil, 404, "", [ON]],
  ["DELETE", "/bulbs/2", nil, 204, "", []]
].freeze

abort "Usage: ruby demo/commands.rb [--equiv]" unless ARGV.empty? || ARGV == ["--equiv"]
ENV.update("GOWORK"=>"off", "GOPROXY"=>"off", "GOTOOLCHAIN"=>"local")
Dir.mktmpdir do |dir|
  cli = File.join(dir, "shifter")
  system("go", "build", "-o", cli, "./cmd/shifter", chdir: File.dirname(__dir__), exception: true)
  original = File.join(__dir__, "go/commands")
  rails = File.join(dir, "rails")
  restored = File.join(dir, "go")
  system(cli, "app", "to-rails", original, rails, exception: true)
  system(cli, "app", "to-go", rails, restored, exception: true)
  disabled = [STEPS[0].first(3) + [503, "", []]]
  [rails, restored].each_with_index do |root, i|
    run_stage(dir, "readonly-#{i}", root, disabled, enabled: false, text: true)
  end
  results = [original, rails, restored].map.with_index do |root, i|
    run_stage(dir, i.to_s, root, STEPS, text: true)
  end
  compare_stages(dir, STEPS, results) if ARGV == ["--equiv"]
  puts "Go -> Rails -> Go: #{STEPS.length} requests and committed snapshots passed at all 3 stages"
end
