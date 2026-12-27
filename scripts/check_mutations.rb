# frozen_string_literal: true

require "json"
require "open3"
require "tmpdir"

# Give Go a private replacement for one source file, including go:embed inputs.
Mutation = Data.define(:file, :before, :after, :package, :test, :assertion) do
  def check
    path = File.expand_path(file)
    source = File.read(path)
    return :invalid_site if before.empty? || before == after || source.scan(before).size != 1
    return :invalid_baseline unless run == :passed

    Dir.mktmpdir("shifter-mutation") do |dir|
      replacement = File.join(dir, File.basename(path))
      overlay = File.join(dir, "overlay.json")
      File.write(replacement, source.sub(before) { after })
      File.write(overlay, JSON.generate("Replace" => { path => replacement }))
      result = run("-overlay", overlay)
      result == :passed ? :survived : result
    end
  rescue SystemCallError, JSON::ParserError => error
    warn "#{test}: #{error.class}"
    :invalid_run
  end

  private

  def run(*flags)
    pattern = test.split("/").map { |name| "^#{Regexp.escape(name)}$" }.join("/")
    env = { "GOMAXPROCS" => "1", "GOPROXY" => "off", "GOWORK" => "off" }
    output, _, status = Open3.capture3(env, "go", "test", "-p=1", "-count=1", "-timeout=30s",
                                      "-json", "-run", pattern, *flags, package)
    events = output.lines.map { |line| JSON.parse(line) }
    target = events.select { |event| event["Test"] == test }
    actions = target.map { |event| event["Action"] } - ["output"]
    return :passed if status.success? && actions == %w[run pass]

    # A panic can emit a test failure too. Require normal package termination
    # and the specific assertion from the selected test.
    finished = events.any? { |event| !event["Test"] && event["Output"] == "FAIL\n" }
    log = target.filter_map { |event| event["Output"] }.join
    return :killed if status.exitstatus == 1 && actions == %w[run fail] && finished && assertion.match?(log)

    :invalid_run
  end
end

# A missing mutation cannot report its own absence. Keep a separate
# inventory of the expected checks, including the exact subtest names.
def complete_inventory?(checks)
  expected = %w[
    ./internal/routes/TestNumericParametersMustBeWholeAndUnique
    ./internal/native/compiler/TestRejectUnsafeControllerConcerns/overridden_action_name
    ./internal/app/railsinput/TestRailsPrefixedWriteConflict
    ./internal/gorails/assets/TestSharedBudget/bytes
    ./internal/gorails/startup/TestUnverifiedParse/guard_effect
    ./internal/native/inspection/TestAuditRailsBlockedAndUncheckedRoutes
    ./cmd/shifter/TestIndependentSchema
    ./internal/native/compiler/TestRejectUnsupportedMethodArguments/missing_keyword
    ./internal/native/TestRejectCasePatterns
    ./internal/native/inspection/TestAuditBaseReadAndWriteShareAnAction
    ./internal/native/inspection/TestAuditDistinguishesMissingViews
    ./internal/native/TestNativeHTMLResponses
  ]
  actual = checks.map { |check| "#{check.package}/#{check.test}" }
  actual.sort == expected.sort
end

def mutation_checks
  [
    Mutation.new(
      file: "internal/routes/routes.go",
      before: "if !r.validDigits() {", after: "if false {",
      package: "./internal/routes", test: "TestNumericParametersMustBeWholeAndUnique",
      assertion: /routes_test\.go:\d+: accepted \[id id\]$/
    ),
    Mutation.new(
      file: "internal/native/compiler/declarations.rb",
      before: "send_action action_name action_name=", after: "send_action action_name=",
      package: "./internal/native/compiler", test: "TestRejectUnsafeControllerConcerns/overridden_action_name",
      assertion: /concerns_test\.go:\d+: want a source-free rejection, got "func .+", <nil>$/
    ),
    Mutation.new(
      file: "internal/app/railsinput/write/record_write.rb",
      before: 'part.end_with?(":" + key, "*" + key)', after: '[":" + key, "*" + key].include?(part)',
      package: "./internal/app/railsinput", test: "TestRailsPrefixedWriteConflict",
      assertion: /rails_write_test\.go:\d+: prefixed write conflict: got 3 endpoints, 0 issues$/
    ),
    Mutation.new(
      file: "internal/gorails/assets/load.go",
      before: "io.LimitReader(f, b.bytes+1)", after: "io.LimitReader(f, b.bytes)",
      package: "./internal/gorails/assets", test: "TestSharedBudget/bytes",
      assertion: /load_test\.go:\d+: accepted unsupported embedded templates$/
    ),
    Mutation.new(
      file: "internal/gorails/startup/setup.go",
      before: "guard.Init != nil || guard.Else != nil", after: "guard.Else != nil",
      package: "./internal/gorails/startup", test: "TestUnverifiedParse/guard_effect",
      assertion: /setup_test\.go:\d+: accepted unverified template setup$/
    ),
    Mutation.new(
      file: "internal/native/inspection/reader.rb",
      before: "next n if @failed_methods[method]", after: "next n if false",
      package: "./internal/native/inspection", test: "TestAuditRailsBlockedAndUncheckedRoutes",
      assertion: /report_test\.go:\d+: unexpected route coverage:/
    ),
    Mutation.new(
      file: "cmd/shifter/schema.go",
      before: '"schema.sql": ddl', after: '"schema.sql": nil',
      package: "./cmd/shifter", test: "TestIndependentSchema",
      assertion: /schema_test\.go:\d+: incomplete SQLite schema$/
    ),
    Mutation.new(
      file: "internal/native/compiler/emitter/parameters.rb",
      before: 'reject(node, "missing keyword") unless (required_keys - keys).empty?', after: "nil",
      package: "./internal/native/compiler", test: "TestRejectUnsupportedMethodArguments/missing_keyword",
      assertion: /arguments_test\.go:\d+: expected rejection without partial code/
    ),
    Mutation.new(
      file: "internal/native/compiler/emitter/cases.rb",
      before: 'reject(node, "unsupported case pattern")', after: "nil",
      package: "./internal/native", test: "TestRejectCasePatterns",
      assertion: /case_test\.go:\d+: expected case rejection for "Custom"$/
    ),
    Mutation.new(
      file: "internal/native/compiler/controllers/base.rb",
      before: "verbs - %w[GET HEAD]", after: "verbs - %w[GET HEAD POST]",
      package: "./internal/native/inspection", test: "TestAuditBaseReadAndWriteShareAnAction",
      assertion: /report_test\.go:\d+: expected only the unsafe method to be blocked:/
    ),
    Mutation.new(
      file: "internal/native/inspection/reader.rb",
      before: "inspector.available_views = views", after: "inspector.available_views = {}",
      package: "./internal/native/inspection", test: "TestAuditDistinguishesMissingViews",
      assertion: /report_test\.go:\d+: expected only the missing view to block generation:/
    ),
    Mutation.new(
      file: "internal/native/browser/runtime.go.txt",
      before: "return htmlEntities.Replace(str(x))", after: "return str(x)",
      package: "./internal/native", test: "TestNativeHTMLResponses",
      assertion: /html_test\.go:\d+: GET .+: unexpected HTML response: 200/
    )
  ]
end

if $PROGRAM_NAME == __FILE__
  Dir.chdir(File.expand_path("..", __dir__))
  mutations = mutation_checks
  abort "unexpected mutation inventory" unless complete_inventory?(mutations)
  results = mutations.map do |mutation|
    result = mutation.check
    puts "#{result} #{mutation.test}"
    result
  end
  exit !results.empty? && results.all?(:killed)
end
