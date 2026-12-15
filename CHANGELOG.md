# Changelog

All notable changes to this project are documented here.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## How this file is used

- Every change that a consumer could notice gets an entry under
  `## [Unreleased]` **in the pull request that makes it**, not in a later
  cleanup. A release is only cut from a changelog that already tells the truth.
- `girelease check -version vX.Y.Z` refuses to proceed when the changelog has
  no `## [X.Y.Z]` section, so an empty release cannot be tagged by accident.
- `girelease notes -version vX.Y.Z` extracts the section verbatim for the
  release body.

The versioning rules, the release procedure, rollback and the compatibility
policy live in [RELEASE.md](RELEASE.md).

## [Unreleased]

### Added

- **Release contract** (`internal/release`): semantic version parsing and
  comparison, the supported build matrix, deterministic bundle packaging with
  per-bundle and combined SHA-256 checksums, a versioned release manifest and
  offline verification. See ticket #39.
- **Maintainer CLI** `cmd/girelease` with `package`, `verify`, `check`, `notes`
  and `version` commands, and its own documented exit-code contract. It never
  publishes, never creates a tag and never reaches the network. See ticket #39.
- **Release documentation**: `RELEASE.md` (versioning, the release procedure,
  what a release publishes, how to verify a download, rollback, catalogue and
  taxonomy update policy, the compatibility promise) and this changelog.
  See ticket #39.
- **Tag-triggered release workflow** (`.github/workflows/release.yml`). A `v*`
  tag re-runs every required check on that exact commit, proves the commit is on
  `main`, proves the tag resolves as a Go module from a clean consumer, builds
  Linux and macOS AMD64/ARM64 bundles with `CGO_ENABLED=0`, verifies them
  offline and creates a **draft** release. It never creates a tag and never
  publishes on its own. See ticket #39.

### Changed

- **CLI contract** (`cmd/gridiron-intelligence`): subcommands `extract`,
  `match`, `cluster`, `evaluate`, `version` and `help` replace the single
  `-mode` flag. The legacy `-mode` spelling still works. See ticket #38.
- **Documentation index** in `README.md`, plus a new `INTEGRATION.md` covering
  embedding the library, the cost model, batch workflows and the CLI contract.
  See ticket #38.

## Before the first tagged release

The repository has no tags yet, so there is no released version to describe.
The entries above record the contract as it stands on `main`; the first tag
moves them out of `Unreleased` and into a numbered section.

Every versioned contract below is already fixed and is what a `v1.0.0` release
would ship:

| Contract | Version | Where it is fixed |
| --- | --- | --- |
| Module | `go 1.23`, no third-party dependencies | `go.mod` |
| Configuration | `config_version: "1"` | `internal/domain` (`SupportedConfigVersion`) |
| Engine limits | `MaxFieldBytes`, `MaxArticleBytes`, `MaxEvents`, `MaxBatchArticles`, `MaxCandidates` | `internal/domain` (`DefaultLimits`) |
| Event taxonomy | semantic version in `internal/catalog/taxonomy.json` | `internal/taxonomy` |
| Event fingerprint | `fingerprint_version: "1"` | `internal/matching` |
| Evaluation corpus | `corpus_version: "1"` | `internal/evalcorpus` |
| Catalogue JSON Schemas | `schemas/v1/` | `schemas/README.md` |
| CLI envelope | `schema_version: "1"`, `cli_version: "1"` | `cmd/gridiron-intelligence` |
| Diagnostics | 12 stable codes, closed contract | `internal/diagnostics` |

These are the values a release manifest records, and the ones a consumer checks
before upgrading.