# frozen_string_literal: true

require "open3"
require "rbconfig"
require "tmpdir"

# Each fault must reach the assertion in the real detector test. A syntax
# error, missing Go tool or unrelated test failure cannot satisfy this check.
source = File.read(File.join(__dir__, "check_mutations.rb"))
test = File.read(File.join(__dir__, "check_mutations_test.rb"))
cases = [
  [":survived : result", ":killed : result", 5, "survived"],
  ["assertion.match?(log)", "true", 3, "invalid_run"],
  ["&& finished &&", "&&", 4, "invalid_run"]
]
Dir.mktmpdir("shifter-detector-check") do |dir|
  driver = File.join(dir, "check_mutations_test.rb")
  File.write(driver, test)
  cases.each do |old, replacement, input, expected|
    abort "ambiguous detector mutation" unless source.scan(old).one?
    File.write(File.join(dir, "check_mutations.rb"), source.sub(old) { replacement })
    _, stderr, status = Open3.capture3(RbConfig.ruby, driver, input.to_s, expected)
    unless status.exitstatus == 1 && stderr.lines.any? { |s| s.chomp == "TestProbe (= #{input}): expected #{expected}, got killed" }
      abort "did not detect a false positive for probe #{input}"
    end
    puts "killed detector mutation #{input}"
  end
end
