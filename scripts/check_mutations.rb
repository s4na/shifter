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
    ./internal/gorails/compiler/TestCheckerIsolatesDeclarations
    ./internal/native/inspection/targets/TestResolveDirectReferences
    ./internal/native/inspection/TestAuditGoSharedDeclaration
    ./internal/gorails/compiler/TestFixedArrayCopies
    ./internal/gorails/TestHTTPRedirect
    ./internal/gorails/TestSignedIntegerConversions
    ./internal/gorails/compiler/TestConstantArrayLength
    ./internal/gorails/TestSum256ArrayValue
    ./internal/gorails/module/TestModuleBoundary
    ./internal/gorails/helper/TestRejectDependencies/shadowed_builtin
    ./internal/gorails/helper/TestInitialization/discard
    ./internal/gorails/TestEscapedText
    ./cmd/shifter/TestLocalHelperInitialization
    ./internal/native/inspection/TestAuditLinkedHelper
    ./internal/gorails/module/TestMuxVersion
    ./cmd/shifter/TestUnreadableLocalImport
    ./internal/native/inspection/TestLocalAdapterCannotReplaceHelper
    ./internal/native/inspection/TestLinkedTypeLocation
    ./internal/native/TestRejectUnsafeAttributes/override
    ./internal/native/inspection/TestAuditOwnActionWithIncompleteModules
    ./internal/native/inspection/TestAuditRelatedRoutes
    ./internal/native/inspection/TestAuditUnexpandedBrowserReply
    ./internal/native/inspection/TestAuditOwnActionWithIncompleteModules
    ./internal/native/inspection/TestUnresolvedModuleCannotMakeAController
    ./internal/native/TestAttributesRequirePlainClasses
    ./internal/native/TestPrivateAttributeReceiver
    ./internal/native/TestRejectIndexAssignment
    ./internal/native/browser/TestLookupRejectsAmbiguousPartial
    ./internal/native/templates/TestRejectNonliteralPartial
    ./internal/native/inspection/TestIndexAssignmentDependencies
    ./internal/native/inspection/TestGeneratedHTTPStillSkipsClasses
    ./internal/native/inspection/TestPartialFrameworkScope
    ./internal/native/inspection/TestScopeRequiresPositiveEvidence
    ./cmd/shifter/TestRejectSkippedClasses
    ./internal/native/inspection/TestUnindexedFrameworkClass
    ./internal/native/TestRejectOverwrittenViewState
    ./internal/gorails/TestGoDeclarationInventory
    ./internal/gorails/TestGoInventoryRequiresEveryKey
    ./internal/gorails/TestGoDeclarationInventory
    ./internal/native/inspection/TestNonHTTPFailureIsUnassigned
    ./internal/native/inspection/TestNonHTTPFailureIsUnassigned
    ./cmd/shifter/TestGoFunctionSelection
    ./internal/native/inspection/TestGoScopeRequiresEvidence
    ./cmd/shifter/TestRejectPartialGoProgram
  ]
  actual = checks.map { |check| "#{check.package}/#{check.test}" }
  distinct = checks.uniq { |check| [check.file, check.before, check.after] }
  actual.sort == expected.sort && distinct.size == checks.size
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
    ),
    Mutation.new(
      file: "internal/gorails/compiler/compiler.go",
      before: "newWriter(p.Isolated(), cfg)", after: "newWriter(p, cfg)",
      package: "./internal/gorails/compiler", test: "TestCheckerIsolatesDeclarations",
      assertion: /checker_test\.go:\d+: expected isolated rejection for two, got <nil>/
    ),
    Mutation.new(
      file: "internal/native/inspection/targets/targets.go",
      before: "obj = selection.Obj()", after: "obj = nil",
      package: "./internal/native/inspection/targets", test: "TestResolveDirectReferences",
      assertion: /targets_test\.go:\d+: wrong declarations for registration 1/
    ),
    Mutation.new(
      file: "internal/native/inspection/gocheck/check.go",
      before: "blocked = true", after: "blocked = false",
      package: "./internal/native/inspection", test: "TestAuditGoSharedDeclaration",
      assertion: /go_actions_test\.go:\d+: incorrect declaration coverage:/
    ),
    Mutation.new(
      file: "internal/gorails/compiler/model/types.go",
      before: " || schema.FixedArray(typ)", after: "",
      package: "./internal/gorails/compiler", test: "TestFixedArrayCopies",
      assertion: /array_test\.go:\d+: unexpected evaluation: <nil> 9,9,29,6,5,22,22,4,0,14,13,1,0$/
    ),
    Mutation.new(
      file: "internal/gorails/web/http.rb",
      before: 'href="#{escaped}"', after: 'href="#{url}"',
      package: "./internal/gorails", test: "TestHTTPRedirect",
      assertion: /redirect_test\.go:\d+: redirect case 0: body differs from net\/http$/
    ),
    Mutation.new(
      file: "internal/gorails/stdlib/integers.rb",
      before: "value.clamp(-limit, limit - 1)", after: "0",
      package: "./internal/gorails", test: "TestSignedIntegerConversions",
      assertion: /integers_test\.go:\d+: ParseInt\("128", 10, 8\): got 0 /
    ),
    Mutation.new(
      file: "internal/gorails/compiler/script/length.go",
      before: "if !schema.FixedArray(kind) {", after: "if kind != \"\" || !schema.FixedArray(kind) {",
      package: "./internal/gorails/compiler", test: "TestConstantArrayLength",
      assertion: /array_test\.go:\d+: unexpected evaluation: <nil> 0,0,1,2,2$/
    ),
    Mutation.new(
      file: "internal/gorails/compiler/signature/packages.go",
      before: 'return []string{"[32]byte"}', after: "return nil",
      package: "./internal/gorails", test: "TestSum256ArrayValue",
      assertion: /sum256_test\.go:\d+: Sum256 array differs from Go: got "45 0 256 256/
    ),
    Mutation.new(
      file: "internal/gorails/module/module.go",
      before: 'dir.Lstat("go.mod")', after: 'dir.Lstat("ignored.mod")',
      package: "./internal/gorails/module", test: "TestModuleBoundary",
      assertion: /module_test\.go:\d+: accepted entry across nested module$/
    ),
    Mutation.new(
      file: "internal/gorails/helper/select.go",
      before: " || globals[n.Name]", after: "",
      package: "./internal/gorails/helper", test: "TestRejectDependencies/shadowed_builtin",
      assertion: /select_test\.go:\d+: accepted an unverified helper$/
    ),
    Mutation.new(
      file: "internal/gorails/helper/init.go",
      before: "len(spec.(*ast.ValueSpec).Values) != 0", after: "len(spec.(*ast.ValueSpec).Values) < 0",
      package: "./internal/gorails/helper", test: "TestInitialization/discard",
      assertion: /select_test\.go:\d+: accepted unverified package initialization$/
    ),
    Mutation.new(
      file: "internal/gorails/stdlib/text.rb",
      before: 'source.tr!("+", " ") if query', after: 'source.tr!("+", " ")',
      package: "./internal/gorails", test: "TestEscapedText",
      assertion: /escaping_test\.go:\d+: text case 0 differs from Go: got /
    ),
    Mutation.new(
      file: "internal/gorails/compiler/model/model.go",
      before: "if plan.Unsafe > 0 {", after: "if plan.Unsafe < 0 {",
      package: "./cmd/shifter", test: "TestLocalHelperInitialization",
      assertion: /package_test\.go:\d+: ignored imported init$/
    ),
    Mutation.new(
      file: "internal/native/inspection/gocheck/check.go",
      before: "if seen[linked] != nil {", after: "if false {",
      package: "./internal/native/inspection", test: "TestAuditLinkedHelper",
      assertion: /go_helpers_test\.go:\d+: lost linked failure: /
    ),
    Mutation.new(
      file: "internal/gorails/module/manifest.go",
      before: "block != \"\" || !modern", after: "block != \"\"",
      package: "./internal/gorails/module", test: "TestMuxVersion",
      assertion: /module_test\.go:\d+: accepted unverified routing defaults: ""$/
    ),
    Mutation.new(
      file: "internal/gorails/module/module.go",
      before: "return importPath == m.name || strings.HasPrefix", after: "return importPath == m.name || validPath(importPath) && strings.HasPrefix",
      package: "./cmd/shifter", test: "TestUnreadableLocalImport",
      assertion: /package_test\.go:\d+: ignored an unreadable local dependency$/
    ),
    Mutation.new(
      file: "internal/gorails/linker/link.go",
      before: 'strconv.Quote("@local/" + full)', after: 'strconv.Quote(full)',
      package: "./internal/native/inspection", test: "TestLocalAdapterCannotReplaceHelper",
      assertion: /go_helpers_test\.go:\d+: used an adapter for a local import$/
    ),
    Mutation.new(
      file: "internal/native/inspection/gocheck/check.go",
      before: "if issue.At < entryEnd {", after: "if entryEnd > 0 {",
      package: "./internal/native/inspection", test: "TestLinkedTypeLocation",
      assertion: /go_helpers_test\.go:\d+: reported a dependency position: /
    ),
    Mutation.new(
      file: "internal/native/compiler/declarations.rb",
      before: "ATTRIBUTE_HOOKS = %w[attr_reader attr_writer", after: "ATTRIBUTE_HOOKS = %w[attr_writer",
      package: "./internal/native", test: "TestRejectUnsafeAttributes/override",
      assertion: /attributes_test\.go:\d+: unsafe attribute declaration: <nil>$/
    ),
    Mutation.new(
      file: "internal/native/inspection/impact.rb",
      before: "direct = id == method && !uncertain", after: "direct = id == method",
      package: "./internal/native/inspection", test: "TestAuditOwnActionWithIncompleteModules",
      assertion: /impact_test\.go:\d+: unresolved include lost its candidates: /
    ),
    Mutation.new(
      file: "internal/native/inspection/impact.rb",
      before: "child = method_key(owner, false, key)", after: "child = nil",
      package: "./internal/native/inspection", test: "TestAuditRelatedRoutes",
      assertion: /impact_test\.go:\d+: incorrect route candidates: /
    ),
    Mutation.new(
      file: "internal/native/inspection/impact.rb",
      before: "check_base_action(binding, owner, method) if base == self.class::BASE", after: "nil",
      package: "./internal/native/inspection", test: "TestAuditUnexpandedBrowserReply",
      assertion: /impact_test\.go:\d+: missing browser checks: /
    ),
    Mutation.new(
      file: "internal/native/inspection/impact.rb",
      before: "@methods, @omitted = methods, omitted", after: "@omitted = omitted",
      package: "./internal/native/inspection", test: "TestAuditOwnActionWithIncompleteModules",
      assertion: /impact_test\.go:\d+: incorrect direct action audit: /
    ),
    Mutation.new(
      file: "internal/native/inspection/reader.rb",
      before: "uncertain = controller?(owner) && chain.any?", after: "uncertain = chain.any?",
      package: "./internal/native/inspection", test: "TestUnresolvedModuleCannotMakeAController",
      assertion: /impact_test\.go:\d+: missed invalid controller: /
    ),
    Mutation.new(
      file: "internal/native/compiler/declarations.rb",
      before: 'if lookup(owner, false, key) || lookup(owner, false, "#{key}=")', after: "if false",
      package: "./internal/native", test: "TestAttributesRequirePlainClasses",
      assertion: /attributes_test\.go:\d+: accepted unsupported attribute owner$/
    ),
    Mutation.new(
      file: "internal/native/engine/dispatch.go.txt",
      before: "if mode == otherReceiver && !def.public {", after: "if mode == otherReceiver && !def.public && recv != c.self {",
      package: "./internal/native", test: "TestPrivateAttributeReceiver",
      assertion: /arguments_test\.go:\d+: unexpected response: 200 "\[5,\[5,9\]\]"$/
    ),
    Mutation.new(
      file: "internal/native/compiler/emitter/expressions.rb",
      before: "args.one? && !node.block", after: "!args.empty? && !node.block",
      package: "./internal/native", test: "TestRejectIndexAssignment",
      assertion: /index_assignment_test\.go:\d+: accepted unsupported index assignment for "items\[0, 1\] &&= 3"$/
    ),
    Mutation.new(
      file: "internal/native/browser/lookup.go",
      before: "len(paths) != 1 ||", after: "len(paths) == 0 ||",
      package: "./internal/native/browser", test: "TestLookupRejectsAmbiguousPartial",
      assertion: /lookup_test\.go:\d+: accepted competing partial _label\.ja\.html\.erb$/
    ),
    Mutation.new(
      file: "internal/native/templates/compile.go",
      before: "strings.Contains(text, \"<%\")", after: "false",
      package: "./internal/native/templates", test: "TestRejectNonliteralPartial",
      assertion: /compile_test\.go:\d+: accepted nonliteral partial "<%= @name %>"$/
    ),
    Mutation.new(
      file: "internal/native/inspection/impact.rb",
      before: "calls[\"[]\"] = calls[\"[]=\"] = true", after: "calls[\"[]\"] = true",
      package: "./internal/native/inspection", test: "TestIndexAssignmentDependencies",
      assertion: /framework_test\.go:\d+: missed indexed helper: /
    ),
    Mutation.new(
      file: "internal/native/inspection/reader.rb",
      before: "skipped = valid.filter_map", after: "skipped = valid.drop(1).filter_map",
      package: "./internal/native/inspection", test: "TestGeneratedHTTPStillSkipsClasses",
      assertion: /framework_test\.go:\d+: missed skipped classes: /
    ),
    Mutation.new(
      file: "internal/native/inspection/reader.rb",
      before: "complete: @issues.empty? && @unchecked.empty?", after: "complete: true",
      package: "./internal/native/inspection", test: "TestPartialFrameworkScope",
      assertion: /framework_test\.go:\d+: incorrect partial inventory: /
    ),
    Mutation.new(
      file: "internal/native/inspection/report.go",
      before: "r.Framework.Complete && r.Framework.Skipped != nil", after: "r.Framework.Complete",
      package: "./internal/native/inspection", test: "TestScopeRequiresPositiveEvidence",
      assertion: /framework_test\.go:\d+: accepted incomplete scope: /
    ),
    Mutation.new(
      file: "cmd/shifter/audit.go",
      before: "if rejectSkipped && !report.NoSkipped() {", after: "if false {",
      package: "./cmd/shifter", test: "TestRejectSkippedClasses",
      assertion: /audit_test\.go:\d+: accepted skipped class$/
    ),
    Mutation.new(
      file: "internal/native/inspection/reader.rb",
      before: " && declared == indexed", after: "",
      package: "./internal/native/inspection", test: "TestUnindexedFrameworkClass",
      assertion: /framework_test\.go:\d+: missed unindexed declaration: /
    ),
    Mutation.new(
      file: "internal/native/compiler/controllers/base.rb",
      before: " || VIEW_STATE.include?(node.name)", after: "",
      package: "./internal/native", test: "TestRejectOverwrittenViewState",
      assertion: /partial_test\.go:\d+: accepted shadowed view state: <nil>$/
    ),
    Mutation.new(
      file: "internal/gorails/generate.go",
      before: "selected := declarations(entry)", after: "selected := declarations(entry)[1:]",
      package: "./internal/gorails", test: "TestGoDeclarationInventory",
      assertion: /inventory_test\.go:\d+: incorrect Go declaration inventory: /
    ),
    Mutation.new(
      file: "internal/gorails/inventory.go",
      before: " && len(remaining) == 0", after: "",
      package: "./internal/gorails", test: "TestGoInventoryRequiresEveryKey",
      assertion: /inventory_test\.go:\d+: accepted incomplete Go inventory$/
    ),
    Mutation.new(
      file: "internal/gorails/generate.go",
      before: "if decl.key != roots[0] {", after: "if decl.key == roots[0] {",
      package: "./internal/gorails", test: "TestGoDeclarationInventory",
      assertion: /inventory_test\.go:\d+: missing Go declarations in all-functions mode: /
    ),
    Mutation.new(
      file: "internal/native/inspection/gocheck/check.go",
      before: "if allFunctions {", after: "if false {",
      package: "./internal/native/inspection", test: "TestNonHTTPFailureIsUnassigned",
      assertion: /go_inventory_test\.go:\d+: lost non-HTTP failure: /
    ),
    Mutation.new(
      file: "internal/native/inspection/gocheck/check.go",
      before: "out.record(sites, failure, 0)", after: "out.record(sites, failure, 1)",
      package: "./internal/native/inspection", test: "TestNonHTTPFailureIsUnassigned",
      assertion: /go_inventory_test\.go:\d+: assigned non-HTTP failure: /
    ),
    Mutation.new(
      file: "internal/native/inspection/report.go",
      before: "d.Skipped != nil && len(d.Skipped) == 0", after: "d.Skipped != nil",
      package: "./cmd/shifter", test: "TestGoFunctionSelection",
      assertion: /functions_test\.go:\d+: accepted a skipped Go function$/
    ),
    Mutation.new(
      file: "internal/native/inspection/report.go",
      before: "d != nil && d.Complete", after: "d != nil",
      package: "./internal/native/inspection", test: "TestGoScopeRequiresEvidence",
      assertion: /go_inventory_test\.go:\d+: accepted incomplete Go scope: /
    ),
    Mutation.new(
      file: "cmd/shifter/audit.go",
      before: "in.AllFunctions = allFunctions", after: "in.AllFunctions = false",
      package: "./cmd/shifter", test: "TestRejectPartialGoProgram",
      assertion: /functions_test\.go:\d+: accepted partial Go program$/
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
