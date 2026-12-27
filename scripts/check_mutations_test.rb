# frozen_string_literal: true

require_relative "check_mutations"

if ARGV.empty? || ARGV.first == "inventory"
  checks = mutation_checks
  abort "inventory: rejected complete list" unless complete_inventory?(checks.reverse)
  abort "inventory: accepted omission" if complete_inventory?(checks.drop(1))
  abort "inventory: accepted duplicate" if complete_inventory?(checks.drop(1) + [checks.last])
  # Keep the expected tests intact while replacing one mutation with a copy.
  first, second, *others = checks
  copy = first.with(package: second.package, test: second.test, assertion: second.assertion)
  abort "inventory: repeated edit" if complete_inventory?([first, copy, *others])
  exit if ARGV.first == "inventory"
end

# Exercise the detector against actual go test events, including failures
# that must never count as evidence of a regression.
def expect(mutation, expected, label = "#{mutation.test} (#{mutation.after})")
  actual = mutation.check
  abort "#{label}: expected #{expected}, got #{actual}" unless actual == expected
end

Dir.mktmpdir("shifter-detector") do |dir|
  Dir.chdir(dir) do
    File.write("go.mod", "module probe\n\ngo 1.26\n")
    source = "package probe\n\nconst value = 0\n"
    File.write("probe.go", source)
    File.write("probe_test.go", <<~GO)
      package probe

      import "testing"

      func TestProbe(t *testing.T) {
          switch value {
          case 1:
              t.Error("accepted invalid value")
          case 2:
              t.Skip("fixture unavailable")
          case 3:
              t.Fatal("missing dependency")
          case 4:
              t.Error("accepted invalid value")
              panic("unexpected failure")
          }
      }
    GO
    probe = Mutation.new(file: "probe.go", before: "= 0", after: "= 1", package: ".", test: "TestProbe",
                         assertion: /probe_test\.go:\d+: accepted invalid value$/)
    cases = {
      "survivor" => [probe.with(after: "= 5"), :survived],
      "assertion" => [probe.with(after: "= 3"), :invalid_run],
      "panic" => [probe.with(after: "= 4"), :invalid_run],
      "missing" => [probe.with(test: "TestAbsent"), :invalid_baseline]
    }
    if ARGV.any?
      # Run just the relevant assertion against a changed detector.
      name = ARGV.fetch(0)
      expect(*cases.fetch(name), name)
      exit
    end
    cases.each { |name, args| expect(*args, name) }
    expect(probe, :killed)
    expect(probe.with(before: "= 9"), :invalid_site)
    %w[2 undefined].each { |value| expect(probe.with(after: "= #{value}"), :invalid_run) }

    # A matching parent or a passing package cannot replace the named test.
    expect(probe.with(test: "TestProbe/absent"), :invalid_baseline)
    expect(probe.with(file: "probe_test.go", before: "func TestProbe", after: "func TestRenamed"), :invalid_run)
    abort "changed the original file" unless File.read("probe.go") == source

    File.write("probe.go", source + "// another value = 0\n")
    expect(probe, :invalid_site)
    File.write("probe.go", source.sub("= 0", "= 1"))
    expect(probe.with(before: "= 1", after: "= 0"), :invalid_baseline)
  end
end
puts "Mutation detector checks passed."
