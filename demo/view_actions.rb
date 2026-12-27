# Exercise the actual Rails renderer only on this hand-written fixture.
require "fileutils"
require "tmpdir"
require "rails"
require "action_controller"
require "action_view"
require "jbuilder"
require "jbuilder/jbuilder_template"

ROOT = File.join(__dir__, "view_actions")
class ColorsDemo < Rails::Application
  config.root = ROOT
  config.logger = Logger.new(nil)
end
ActionView::Template.register_template_handler(:jbuilder, JbuilderHandler)
ActionController::Base.prepend_view_path(File.join(ROOT, "app/views"))
require_relative "view_actions/app/controllers/colors_controller"
load File.join(ROOT, "config/routes.rb")
client = Rack::MockRequest.new(Rails.application.routes)

rows = %w[colors sample empty card].product(%w[reader guest], [false, true]).map do |path, role, empty|
  url = "/#{path}?role=#{role}" + (empty ? "&empty=1" : "")
  res = client.get(url, "HTTP_ACCEPT"=>"application/json", "HTTP_HOST"=>"localhost")
  { path: url, status: res.status, media: res["Content-Type"], body: res.body.empty? ? nil : JSON.parse(res.body) }
end
ENV.update("GOWORK"=>"off", "GOPROXY"=>"off", "GOTOOLCHAIN"=>"local")
Dir.mktmpdir do |dir|
  dest = File.join(dir, "app")
  system("go", "run", "./cmd/shifter", "project", "--partial", "to-go", ROOT, dest,
         chdir: File.dirname(__dir__), exception: true)
  File.write(File.join(dest, "expected.json"), JSON.generate(rows))
  FileUtils.cp(File.join(ROOT, "check.go.txt"), File.join(dest, "actions_test.go"))
  system("go", "test", "-count=1", "./...", chdir: dest, exception: true)
  puts "#{rows.size} Rails responses matched Go"
end
