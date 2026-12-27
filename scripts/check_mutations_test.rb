# frozen_string_literal: true

require_relative "check_mutations"

# Exercise the detector against actual go test events, including failures
# that must never count as evidence of a regression.
def expect(mutation, expected)
  actual = mutation.check
  abort "#{mutation.test} (#{mutation.after}): expected #{expected}, got #{actual}" unless actual == expected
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
    if ARGV.any?
      # The parent runs one case per changed detector, never the entire suite.
      value, expected = ARGV
      expect(probe.with(after: "= #{value}"), expected.to_sym)
      exit
    end
    expect(probe, :killed)
    expect(probe.with(after: "= 5"), :survived)
    expect(probe.with(test: "TestAbsent"), :invalid_baseline)
    expect(probe.with(before: "= 9"), :invalid_site)
    %w[2 3 4 undefined].each { |value| expect(probe.with(after: "= #{value}"), :invalid_run) }
    abort "changed the original file" unless File.read("probe.go") == source

    File.write("probe.go", source + "// another value = 0\n")
    expect(probe, :invalid_site)
    File.write("probe.go", source.sub("= 0", "= 1"))
    expect(probe.with(before: "= 1", after: "= 0"), :invalid_baseline)
  end
end
puts "Mutation detector checks passed."
