# Compare trusted local Action View templates with the generated Go package.
require "action_controller"
require "action_view"
require "jbuilder"
require "jbuilder/jbuilder_template"
require "fileutils"
require "json"
require "open3"
require "tmpdir"

ActionView::Template.register_template_handler(:jbuilder, JbuilderHandler)

Tile = Struct.new(:id, :label, :badge, :rank, :owner, :style) do
  def visible_to?(viewer) = owner == viewer
end
Badge = Struct.new(:name)

class Gallery < ActionView::Base.with_empty_template_cache
  def tile_path(id) = "/tiles/#{id}"
  def active? = @active
  def viewer = 7
  def tile_count = @tiles.size
  def tile_caption(parts, style:, link:)
    Badge.new("#{style}:#{parts.join('/')} #{link}")
  end
end

ROOT = File.join(__dir__, "views")
TILES = [Tile.new(1, "Café ⚡", Badge.new("new"), 0, 7, "day"),
         Tile.new(9_007_199_254_740_993, "Dusk", nil, nil, 4, "night")].freeze

def samples
  cases = []
  expected = []
  controller = ActionController::Base.new
  controller.perform_caching = false
  [true, false].product([[], TILES.take(1), TILES]).each do |active, tiles|
    extra = active ? [TILES.last] : nil
    gallery = Gallery.with_view_paths([File.join(ROOT, "app/views")],
                                     { tags: %w[blue green], tiles: tiles, extra: extra, tile: TILES.first, active: active }, controller)
    locals = tiles.size == 1 ? { full: true } : {}
    %w[index board show detail visibility combined cached].each do |name|
      expected << JSON.parse(gallery.render(template: "tiles/#{name}", formats: [:json], locals: locals))
      cases << { view: "tiles/#{name}.json.jbuilder",
                inputs: { "local_assigns"=>locals, "@tags"=>%w[blue green], "tile_count"=>tiles.size, "@tiles"=>tiles, "@extra"=>extra, "@tile"=>TILES.first, "active?"=>active, "viewer"=>7 } }
    end
  end
  [cases, expected]
end

abort "Usage: ruby demo/views.rb" unless ARGV.empty?
ENV.update("GOWORK"=>"off", "GOPROXY"=>"off", "GOTOOLCHAIN"=>"local")
cases, expected = samples
Dir.mktmpdir do |dir|
  dest = File.join(dir, "views")
  system("go", "run", "./cmd/shifter", "views", "to-go", ROOT, dest,
         chdir: File.dirname(__dir__), exception: true)
  File.write(File.join(dest, "go.mod"), "module example.invalid/rendered\n\ngo 1.26\n")
  FileUtils.mkdir_p(File.join(dest, "check"))
  FileUtils.cp(File.join(ROOT, "check.go.txt"), File.join(dest, "check/main.go"))
  stdout, status = Open3.capture2("go", "run", "./check", chdir: dest, stdin_data: JSON.generate(cases.as_json))
  abort "Go projection failed" unless status.success?
  results = stdout.lines.map { |line| JSON.parse(line) }
  abort "Different number of documents" unless expected.length == results.length
  expected.each_with_index do |data, index|
    abort "Different JSON document at #{index}" unless data.eql?(results[index])
  end
  puts "#{cases.length} Jbuilder documents matched Go"
end
