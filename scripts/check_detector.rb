# frozen_string_literal: true

require "open3"
require "rbconfig"
require "tmpdir"

# Each fault must reach the assertion in the real detector test. A syntax
# error, missing Go tool or unrelated test failure cannot satisfy this check.
source = File.read(File.join(__dir__, "check_mutations.rb"))
test = File.read(File.join(__dir__, "check_mutations_test.rb"))
cases = [
  ["actual.sort == expected.sort", "actual.all? { |name| expected.include?(name) }", "inventory", "accepted omission"],
  [" && distinct.size == checks.size", "", "inventory", "repeated edit"],
  [":survived : result", ":killed : result", "survivor", "expected survived, got killed"],
  ["assertion.match?(log)", "true", "assertion", "expected invalid_run, got killed"],
  ["&& finished &&", "&&", "panic", "expected invalid_run, got killed"],
  ["status.success? && actions == %w[run pass]", "status.success?", "missing", "expected invalid_baseline, got survived"]
]
Dir.mktmpdir("shifter-detector-check") do |dir|
  driver = File.join(dir, "check_mutations_test.rb")
  File.write(driver, test)
  cases.each do |old, replacement, name, diagnostic|
    abort "ambiguous detector mutation" unless source.scan(old).one?
    File.write(File.join(dir, "check_mutations.rb"), source.sub(old) { replacement })
    _, stderr, status = Open3.capture3(RbConfig.ruby, driver, name)
    unless status.exitstatus == 1 && stderr.lines(chomp: true).include?("#{name}: #{diagnostic}")
      abort "did not detect an incorrect verdict for probe #{name}"
    end
    puts "killed detector mutation #{name}"
  end
end
