# Run the bundled, hand-written fixture only. All requests stay in process.
require "fileutils"
require "tmpdir"
require "rails"
require "action_controller/railtie"
require "action_view/railtie"
require "jbuilder"
require "jbuilder/jbuilder_template"

FIXTURE = File.join(__dir__, "action_flow")
class ActionFlowDemo < Rails::Application
  config.load_defaults 8.1
  config.action_dispatch.show_exceptions = :none
  config.eager_load = false
  config.logger = Logger.new(File::NULL)
  config.secret_key_base = SecureRandom.hex(64)
end

def snapshot(res)
  { status: res.status, type: res["Content-Type"], location: res["Location"], body: res.body }
end

def follow(client, env, res)
  cookie = Array(res["Set-Cookie"]).first.to_s.split(";").first
  env["HTTP_COOKIE"] = cookie if cookie
  client.get("/items", env)
end

def samples(root)
  ActionFlowDemo.config.root = root
  Rails.application.initialize!
  ActionView::Template.register_template_handler(:jbuilder, JbuilderHandler)
  ActionController::Base.prepend_view_path(File.join(root, "app/views"))
  require File.join(root, "controller")
  client = Rack::MockRequest.new(Rails.application)
  [true, false].product(%w[GET HEAD], %w[absent blocked summary detail]).map do |member, verb, id|
    env = { "HTTP_HOST" => "127.0.0.1", "HTTP_ACCEPT" => "application/json", "demo.member" => member }
    path = "/items/#{id}?id=unused"
    first = client.request(verb, path, env)
    following = follow(client, env, first)
    last = follow(client, env, following)
    raise "message was not consumed" unless JSON.parse(last.body) == {}
    { member:, verb:, path:, first: snapshot(first), following: snapshot(following), last: snapshot(last) }
  end
end

def bind(dest)
  handlers = File.join(dest, "handlers.go")
  code = File.read(handlers)
  marker = "actions := []FlowBinding{}"
  raise "expected one flow registration site" unless code.scan(marker).size == 1
  File.write(handlers, code.sub(marker, "actions := []FlowBinding{show(), index()}"))
  FileUtils.cp(File.join(FIXTURE, "bindings.go.txt"), File.join(dest, "bindings.go"))
  FileUtils.cp(File.join(FIXTURE, "check.go.txt"), File.join(dest, "comparison_test.go"))
end

abort "Usage: ruby demo/action_flow.rb" unless ARGV.empty?
ENV.update("GOWORK" => "off", "GOPROXY" => "off", "GOTOOLCHAIN" => "local")
Dir.mktmpdir do |dir|
  root = File.join(dir, "fixture")
  FileUtils.cp_r(FIXTURE, root)
  dest = File.join(dir, "app")
  system("go", "run", "./cmd/shifter", "project", "--partial", "to-go", root, dest,
         chdir: File.dirname(__dir__), exception: true)
  rows = samples(root)
  File.write(File.join(dest, "expected.json"), JSON.generate(rows))
  bind(dest)
  system("go", "test", "-count=1", "./...", chdir: dest, exception: true)
  puts "#{rows.size} requests and #{rows.size * 2} follow-up requests matched Rails"
end
