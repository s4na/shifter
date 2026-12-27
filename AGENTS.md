# Contributing to a public repository

Shifter is open source. Treat file contents and names, branches, commits, issues,
pull requests, reviews, attachments and CI output as public.

## Keep application data private

- Use original, synthetic examples and tests. Never publish input applications,
  their translated code, real routes, schemas, identifiers, business rules,
  credentials, personal information, internal names, URLs or local paths.
  Redaction alone does not make an input suitable for publication.
- Keep checkouts, generated files, traces, logs and reports outside version
  control. Do not upload them to external services or paste them into issues,
  reviews or PRs. Use reserved domains in examples.
- Only EVALUATIONS.md may identify public applications used for evaluation.
  Include public revision links, aggregate counts, method and limitations there.
  Check licenses and provenance before reusing any third-party material.
- Before pushing, review the entire diff, filenames, author and committer
  metadata, commit messages and PR text. Use a public alias and a privacy-safe
  email. Stop publication if provenance or disclosure is uncertain.

## Translate and verify safely

- Keep discovery and conversion local and read-only on the input. Never boot,
  evaluate, import or install the target application during analysis. Use static
  parsers. Keep network access explicit and opt-in.
- Write to a fresh destination. Report unsupported behavior and missing evidence
  explicitly. Never silently drop effects or generate a success response for a
  handler that has not been translated.
- Separate static findings, generated code, successful builds and observed
  behavior. Route correspondence alone cannot establish application equivalence.
  Run only trusted fixtures in isolation with synthetic data and no production
  services. Verify both directions where supported, including negative cases.
- Follow the [development checks](docs/development.md). Run a focused
  regression test for the affected behavior and relevant offline linters
  locally. Use GitHub Actions for full tests, demos, `go vet ./...` and
  builds. Run a larger local check only to reproduce a failure or cover
  a gap in CI. Report the scope of the results and any skipped checks.

## Maintain the guides

- Write the default README and guides in English. Keep the root README pair
  near 40 lines. Use language a ten-year-old could follow, one copyable
  example, the expected result and links to the next tasks. Keep the demo
  README pair focused on setup, running the example and stopping it.
- Document each procedure once per language. Put options, prerequisites,
  supported behavior, limitations and verification steps in the relevant
  [English guide](docs/README.md) and [Japanese guide](docs/README.ja.md).
  Keep `EVALUATIONS.md` at the root as the sole page identifying evaluated
  applications. Link to it without copying project details into guides.
- Pair every English Markdown file under `docs/` with a sibling `.ja.md`.
  The same applies to the root and demo README pairs. Add, update, rename
  or remove both versions together. Link translations in both directions.
  Each README must link to its guide index, and each index must list every
  guide in its language. Use relative inline links and ATX headings. Update
  incoming links whenever a page or heading moves.
- When a command, output, dependency, supported behavior or test procedure
  changes, update both guides in the same PR. Check that the instructions,
  exit codes, limitations and safety notes agree. Keep fenced examples
  identical. Run changed examples on synthetic inputs and check their output.
- Before publishing, run `make lint-readmes BASE=origin/main`. It checks
  paired changes, local links, heading targets and examples offline. Read
  both translations and verify the procedures by hand as well.

## Keep reviews and CI focused

- Combine related implementation, tests and guide updates into one PR
  with a clear outcome. Keep individual commits focused and push the
  reviewed batch together. Keep unrelated changes separate. Use a draft
  for unfinished work.
- Use the language of the current guide for links to other guides, except
  for the link to its translation. The offline check covers these links.
- Check the latest revision's review and CI results before merging.
  Do not repeat successful runs on unchanged code or the same merged
  tree. For transient failures, retry only failed jobs.

## Keep modules small and focused

- Start with the behavior to preserve and the smallest useful contract.
  Judge alternatives by correctness, verification cost and the amount of
  code a contributor must understand. Time already spent on an approach is
  no reason to keep it.
- Give each module one responsibility. Keep data and behavior that change
  together close, pass explicit inputs across boundaries and keep dependencies
  pointing in one direction. A reader should be able to change and test a
  feature without loading the entire project into context.
- Test a module's contract on its own, then check its integration. When an
  interface changes, verify its callers. Keep domain logic out of the CLI.
- Run `make lint-modules BASE=origin/main` before publishing. Use
  `make report-modules` to identify large or tightly coupled areas. Compare
  measurements before and after a refactor and explain remaining tradeoffs.
  The metrics are signals for review. Avoid cosmetic file splits, forwarding
  layers and blanket exceptions just to lower a score.
- Start a change with `make report-modules FOCUS=internal/routes` using the
  relevant module name. Read its files and direct contracts first. Follow
  callers and dependencies as needed to check the behavior. Keep the complete
  module small enough to review even when it spans several files.
- Include embedded parsers and generated runtime templates when estimating
  how much code a change affects. Inspect INCL and the embedded paths in
  the focused report. Keep dependencies explicit when a parser and its
  generated runtime need to evolve independently.
