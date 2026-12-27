# frozen_string_literal: true

# Offline checks for the Markdown subset used in our bilingual guides.
require "open3"
require "pathname"
require "set"

Dir.chdir(File.expand_path("..", __dir__))

def git(*args)
  result, status = Open3.capture2("git", *args)
  abort "Cannot read Git history. Fetch the base revision or set BASE." unless status.success?
  result
end

def paired?(name)
  name.match?(%r{\A(?:(?:demo/)?README(?:\.ja)?|docs/.+)\.md\z})
end

def english(name)
  name.sub(/\.ja\.md\z/, ".md")
end

def japanese(name)
  english(name).sub(/\.md\z/, ".ja.md")
end

def translated(name, ja)
  ja ? japanese(name) : english(name)
end

def read_page(path)
  text = File.read(path, encoding: "UTF-8")
  examples = []
  prose = text.gsub(/^```([^\n]*)\n(.*?)^```[ \t]*$/m) do
    examples << [Regexp.last_match(1), Regexp.last_match(2)]
    ""
  end
  abort "#{path}: unclosed code block" if prose.match?(/^```/)
  links = prose.gsub(/`[^`\n]+`/, "").scan(/\[[^\]]*\]\(([^)]+)\)/).flatten.filter_map do |url|
    next if url.match?(%r{\A(?:https?://|mailto:)})
    target, anchor = url.split("#", 2)
    name = target.empty? ? path : Pathname.new(path).dirname.join(target).cleanpath.to_s
    [name, anchor]
  end
  headings = prose.scan(/^\#{1,6} +(.+)$/).flatten.map do |heading|
    heading.downcase.gsub(/[^\p{L}\p{M}\p{N}_ -]/, "").tr(" ", "-")
  end
  { links:, headings:, examples: }
end

base = git("rev-parse", "--verify", "--end-of-options", "#{ENV.fetch('BASE', 'origin/main')}^{commit}").strip
changed = git("diff", "--name-only", "--no-renames", "-z", "--merge-base", base).split("\0")
changed.concat(git("ls-files", "--others", "--exclude-standard", "-z").split("\0"))
changed = changed.select { |name| paired?(name) }.to_set

files = %w[README.md README.ja.md demo/README.md demo/README.ja.md] + Dir.glob("docs/**/*.md")
pages = files.to_h { |name| [name, File.file?(name) && read_page(name)] }
errors = []
(files + changed.to_a).map { |path| english(path) }.uniq.each do |en|
  ja = japanese(en)
  if changed.include?(en) != changed.include?(ja)
    errors << "#{en}: update both translations"
  end
  next unless pages.key?(en) || pages.key?(ja)
  unless pages[en] && pages[ja]
    errors << "#{en}: missing English or Japanese file"
    next
  end
  errors << "#{en}: examples differ" unless pages[en][:examples] == pages[ja][:examples]
  [en, ja].each do |path|
    page = pages.fetch(path)
    other = path == en ? ja : en
    destinations = page[:links].map(&:first)
    errors << "#{path}: missing link to #{other}" unless destinations.include?(other)
    index = translated("docs/README.md", path == ja)
    if path.start_with?("docs/") && path != index
      errors << "#{index}: missing link to #{path}" unless pages[index] && pages[index][:links].any? { |link, _| link == path }
    elsif path != index && !destinations.include?(index)
      errors << "#{path}: missing link to #{index}"
    end
    page[:links].each do |file, anchor|
      if paired?(file) && file != other && file != translated(file, path == ja)
        errors << "#{path}: link to the matching translation of #{file}"
      elsif file.start_with?("/", "../") || !File.file?(file)
        errors << "#{path}: missing local file #{file}"
      elsif anchor && !anchor.empty? && file.end_with?(".md")
        target = pages[file] || read_page(file)
        errors << "#{path}: missing heading #{file}##{anchor}" unless target[:headings].include?(anchor)
      end
    end
  end
end

abort errors.join("\n") unless errors.empty?
puts "Checked #{files.size / 2} English and Japanese guide pairs."
