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
- Run the relevant checks in README.md and go vet ./... before submitting code.
  Update usage, prerequisites, limits and verification instructions with changes.
  Report any skipped checks and the scope of the results.
