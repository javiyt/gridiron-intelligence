# Contributing to gridiron-intelligence

Thank you for your interest in contributing to gridiron-intelligence! Before contributing, please read these guidelines.

## Project Scope

gridiron-intelligence is an **experimental** deterministic Go library for American football event extraction, matching, and conservative story clustering. It supports NFL, NCAA, CFL, and UFL competition identifiers.

### Mandatory Requirements

- **English-language input only**: All text processing assumes English content. Other languages are not supported.
- **Mandatory competition specification**: Every article must declare its competition (NFL, NCAA, CFL, UFL). The library does not infer this.
- **No person or coach catalogue**: The library does not maintain or look up player, coach, or team rosters. Use provided seed data in `catalog/` but do not expect these to be comprehensive.
- **No LLM usage**: The library is entirely deterministic. No machine learning or large language models are used.
- **No persistence or scraping dependencies**: The library is stateless and does not store data. It does not support web scraping. Consumers handle persistence, scraping, and data collection outside the library.

## How to Contribute

### Reporting Bugs

Open an issue on GitHub with:
- Clear description of the bug
- Steps to reproduce
- Expected and actual behavior
- Version information (Go version, platform)

### Suggesting Features

Open an issue with:
- Problem statement
- Proposed solution
- Use case or example
- Any relevant references

### Submitting Pull Requests

1. Fork the repository
2. Create a branch from `main`
3. Make your changes
4. Run the local quality checks (mirrors CI):
   ```sh
   test -z "$(gofmt -l .)"
   go vet ./...
   go test -race ./...
   go test -coverprofile=coverage.out .   # core package: must stay >= 85%
   golangci-lint run
   go run ./cmd/gencatalog -validate
   ```
5. Add an entry to the `Unreleased` section of [CHANGELOG.md](CHANGELOG.md) if
   the change is user-visible (see below)
6. Submit a pull request with a clear description

### Changelog entries

Every user-visible change lands with its changelog entry **in the same pull
request**, under `## [Unreleased]`. This is not a formality: `girelease check`
refuses to pre-flight a version whose `CHANGELOG.md` section does not exist, so
a release with no notes cannot be cut. Write the entry for a reader of the
released version — what changed, what it affects and what a consumer must do —
not for a reviewer of the diff.

Use the Keep a Changelog heading shape (`### Added`, `### Changed`, `### Fixed`,
`### Removed`), because the release tooling parses those sections to build the
release notes. A pull request that changes behaviour without a changelog entry
is incomplete.

### Code Style

- Follow Go formatting standards (`gofmt`)

## Quality Gates

CI runs on every pull request and push to `main`:

- **Quality job**: `gofmt` verification, `go vet`, full test suite with `-race` and `-coverpkg=./internal/...`, and a statement-coverage gate of at least **85% for the internal core** (`go tool cover -func` total).
  - Intentional exclusion: the `cmd/` binaries are thin adapters (argument parsing, I/O and JSON encoding) and are measured through `-coverpkg=./internal/...` rather than excluded. `cmd/gridiron-intelligence`'s behaviour is additionally pinned by `cli38_test.go`, which builds the real binary once per package run with `GOPROXY=off` and asserts its exit codes, stdout/stderr separation and no-partial-output guarantees; the shared wiring lives in `internal/pipeline` and is covered by `internal/pipeline/pipeline38_test.go`.
- **Lint job**: pinned `golangci-lint` with `errcheck` on top of the standard linters (see `.golangci.yaml`).
- **Security job**: pinned `gosec` static analysis and `go mod verify`. The project has no external Go dependencies today; `go mod verify` guards against dependency tampering if modules are added later.
- **Catalogue job**: offline schema/contract validation of every catalogue document (`go run ./cmd/gencatalog -validate`: strict JSON, canonical byte form, canonical ordering, cross-file contracts — see `schemas/README.md` and ARCHITECTURE.md A6) plus a deterministic-regeneration check (`go run ./cmd/gencatalog -check internal/catalog`) that re-runs `cmd/gencatalog` from the embedded standings snapshots, requires byte-identical output against the committed team files and reports the affected team ids on any missing, unexpected, duplicate or misclassified entry. No network access.
- **Corpus job**: the corpus regression gate (ticket #102). `cmd/corpusgate` runs the pipeline over every gated split of `synthetic-v1.json` and `scaled-v1.json` and compares the confusion counts of every scored axis — overall, by competition and by rule family — against the committed baselines in `testdata/corpus/`. Any axis that moved fails the check with the family or competition named in the axis key; the baseline is re-recorded with `-update` only in the pull request that changed the library. The job runs with `GOPROXY=off` (no network, ever) and prints the per-split wall-clock it measured (~22s + ~7s on the reference machine, ~165 MiB peak — recorded in `testdata/corpus/README.md`). It is a dedicated job so a corpus regression is visible on its own and does not hide behind the coverage gate; the fuzz and smoke jobs stay untouched.
- **Build matrix**: Linux (`ubuntu-latest`, amd64) and macOS (`macos-latest`, ARM64) native builds with tests, plus cross-compilation checks for `linux/arm64`, `linux/amd64`, `darwin/arm64`, and `darwin/amd64`.
- **Fuzz job**: a bounded smoke sweep of every Go fuzz target (`-fuzztime` per target, a few minutes total), so malformed text, invalid UTF-8, malformed configs/JSON and malformed rule patterns stay panic-free. See the fuzzing section below.

All third-party actions are pinned to commit SHAs (the version tag is kept in a trailing comment), workflows run with least-privilege permissions (`contents: read`), and Dependabot is configured for the `gomod` and `github-actions` ecosystems.

### Fuzzing and concurrency

The fuzz targets assert the documented contracts (no panics, deterministic output, machine-verifiable evidence spans) and bound their input size, so a run cannot become an input-amplification test:

```sh
# Seed corpus only (what plain `go test` runs, and what CI's normal jobs run).
go test -run 'Fuzz' ./...

# Bounded smoke sweep of one target.
go test . -run '^$' -fuzz FuzzArticleText -fuzztime 30s

# Longer local sweep before shipping a change to extraction or normalization.
go test . -run '^$' -fuzz FuzzArticleText -fuzztime 10m
go test ./internal/normalization -run '^$' -fuzz FuzzNorm -fuzztime 10m
```

A failing input is written by the go tool to `testdata/fuzz/<FuzzName>/<hash>` and is **retained as a seed**: every later run replays it, so a fixed crash cannot come back silently. When you triage a failure, keep the seed and add a focused unit test that documents the contract it violated.

Concurrency and determinism are asserted by `concurrency35_test.go`, which must pass under the race detector (CI runs it):

```sh
go test -race -run 'TestT35' .
```

### The public API contract (ticket #40)

The exported surface is pinned as a document, because `go doc` stops at an alias
and hides the methods a consumer actually calls. See
[COMPATIBILITY.md](COMPATIBILITY.md) and ARCHITECTURE.md B13.

**If your change adds, removes or changes an exported name, signature, error
sentinel, diagnostic code or JSON field, you must regenerate the pinned
documents and read the diff.** An intended addition and an accidental deletion
look identical in a build log.

```sh
# Public API surface. Fails on any undocumented change to the exported names.
go test ./internal/apicontract -count=1

# Regenerate it after an intentional change, then read the diff.
go test ./internal/apicontract -run TestT40UpdateGolden -update
git diff internal/apicontract/testdata/api-v1.txt

# JSON wire format of the types a consumer stores. Same rule: regenerate and read.
go test . -run 'TestT40WireFormatIsPinned|TestT40CommittedGoldenFixtures' -count=1
go test . -run TestT40UpdateWireFixture -update
git diff testdata/compat/v1.json

# The boundary, checked from a module outside this repository: an external
# program must compile against the facade and must be refused when it imports
# internal/. Network is off in all of these.
go test . -run 'TestT40External' -count=1 -v

# The release evaluation gate: the committed report must meet the thresholds.
go run ./cmd/girelease gate
```

Two rules apply to every test here. A guard that says "this must never happen"
needs a companion test that makes it happen — `TestT40LeakDetectionFires` and
`TestT40ExternalModuleRejectsInternalImports` exist for exactly that reason,
because a gate that only ever passes proves nothing. And `-update` is off by
default: `TestT40UpdateGolden` fails if it rewrote nothing, so a broken
extractor cannot pass silently.

### Shadow-mode comparison (ticket #41)

A change to `internal/shadow` or to the criteria must not quietly move the bar
anyone is measured against.

```sh
go test ./internal/shadow -count=1 -cover
go test . -run 'TestT41' -count=1 -v
go test ./internal/shadow -run '^$' -fuzz FuzzShadowCompare -fuzztime 30s
go run ./cmd/girelease gate
```

Three rules apply:

- **The criteria table is a published number.** Changing
  `DefaultCriteria` changes what every consumer is told to do, so a change to it
  needs a test that shows the *consequence*: which disagreement now passes and
  which now fails. `TestT41BarToleratesMissedMergesButNotFusions` is that test,
  and it isolates each bar on a corpus large enough that the others cannot mask
  it — if you loosen one bar, add the case that proves the loosening.
- **Never let an undefined ratio become a number.** `Agreement.Rate` and
  `Ratios()` are nil when the denominator is zero. "No pair of that kind" is a
  measurement, and turning it into `0` or `1` turns a gap into a result.
- **A comparison that only ever agrees proves nothing.** Every new invariant in
  `internal/shadow` needs a fixture that actually disagrees — in *both*
  directions, because a reviewer acting on the wrong label fuses stories that
  were correctly apart.
- **The accounting invariants are fuzzed**, because they are what a rollout
  decision rests on: `FuzzShadowCompare` requires the cells to sum to the pair
  count, the rate to stay in [0,1] or be absent, the listing to be bounded and
  consistent with the counts, and the report to be reproducible. Note that
  `Agreement.Rate` is a `*float64`, so comparing two `Agreement` values with
  `==` compares pointers — use `reflect.DeepEqual` or compare the fields.

The reference integration in `huddlescope41_test.go` is the contract with
consumers, so it stays free of infrastructure: `TestT41ReferenceNeedsNoConsumerInfrastructure`
parses its own imports and refuses anything that is not the standard library or
the public package. A test that needs a database to compile belongs in a
consumer's repository, not here.

### Reuse verification (ticket #42)

`testdata/consumer/phins-news-engine/` is a second consumer, and it is the only
honest test of whether the facade is a library API or one application's data
model wearing a package name.

```sh
go test . -run 'TestT42' -count=1 -v
```

- **Change the facade and this fixture must still build.** It imports the
  package and nothing else. If a change forces the consumer to reach for an
  `internal/` package, the change is a leak, not a refactor.
- **Keep the two adapters genuinely independent.** They must not be called twice
  or share a mapper. Their disagreement about ordering is what makes the
  equivalence check mean something: `TestT42TwoAdaptersConvergeOnOneAPI` fails if
  they ever start agreeing about order.
- **Compare by identifier, never by position.** Ordering is the consumer's
  business; the library normalises it internally. A position-sensitive
  comparison turns a legitimate difference into a false alarm and hides a real
  one.
- **A guard needs a companion that trips it.** `TestT42BoundaryCheckCanFail`
  writes a throwaway internal package that imports what the boundary check
  forbids and requires the scan to reject it. Without it, a scan that quietly
  stopped reading the dependency graph would look like a pass.
- **Record findings, do not smooth them over.** The five API findings in
  MIGRATION.md are measured, and two of them are pinned by test
  (`TestT42ConfigInjectionReachesTheEngine`, `TestT42MigrationFindingsAreDocumented`)
  so a finding cannot silently become a trap for the next consumer.

### Catalogue maintenance (teams, rules, roles, taxonomy, provenance)

Catalogue documents follow the machine-readable schemas in `schemas/` (conventions: `schemas/README.md`). After editing or regenerating any of them:

```sh
# 1. Regenerate the team files deterministically from the reviewed sources
#    (standings snapshots + verified metadata; -live fetches fresh snapshots)
go run ./cmd/gencatalog

# 2. Offline validation: canonical byte form, ordering, cross-file contracts;
#    every offending path and field is reported
go run ./cmd/gencatalog -validate
```

The committed team files must stay byte-identical to the `cmd/gencatalog` output (CI enforces this). `rules.json`, `roles.json`, `taxonomy.json` and `provenance.json` are reviewed data edited by hand; keep them in canonical form (2-space indent, struct field order, trailing newline, arrays sorted per `schemas/README.md`) and bump their `version` per the schema conventions.
- Write clear, concise comments
- Add tests for new functionality
- Keep functions focused and small
- Document complex logic

### Pull Request Process

1. Ensure all tests pass
2. Update documentation if needed
3. Add the changelog entry described above
4. Include a description of changes
5. Reference any related issues
6. Wait for maintainer review

Releases are cut by a maintainer from a tag, never automatically; the procedure,
the compatibility promise and rollback are in [RELEASE.md](RELEASE.md).

## Code of Conduct

Be respectful and inclusive in all interactions. Constructive feedback is appreciated.

## Questions?

Open an issue for any questions about contributing.
