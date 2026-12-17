# Catalogue schemas

Machine-readable schemas (JSON Schema, draft 2020-12) for every catalogue
document shipped by `gridiron-intelligence` (ticket #12, ARCHITECTURE.md A6):

| Schema | Document | Version carrier |
| --- | --- | --- |
| `v1/team.schema.json` | `internal/catalog/nfl.json`, `cfl.json`, `ufl.json`, `ncaa_fbs_*.json`, `ncaa_fcs_*.json` | per-record `season` (documented season year) |
| `v1/rules.schema.json` | `internal/catalog/rules.json` | `version` (semver) |
| `v1/roles.schema.json` | `internal/catalog/roles.json` | `version` (semver) |
| `v1/taxonomy.schema.json` | `internal/taxonomy/taxonomy.json` | `version` (semver) |
| `v1/provenance.schema.json` | `internal/catalog/provenance.json` | `verified_on` (date) |
| `v2/corpus.schema.json` | `testdata/corpus/corpus.json`, `testdata/corpus/scaled-v1.json` | `version` (`1` or `2`) |

## Versioning

- Schemas are versioned by their `$id` path (`schemas/v1/...`). A new major
  document format (renamed/removed/retyped fields) ships as `schemas/v2/`
  with a new set of `$id`s; the embedded loader and validator are updated in
  the same change.
- Documents carry their own versions independently: catalogue documents are
  `version` semver strings (bump minor when entries are added, major when an
  id or pattern changes meaning); team records carry the documented `season`;
  the provenance record carries `verified_on`.
- The evaluation corpus is the one document here that keeps its **old** version
  readable (#97). Schema v2 adds optional fields only — an opponent, score,
  venue and date on an event, and expected diagnostics, a cluster and evidence
  spans on an annotation — so a v1 corpus still validates and a consumer
  holding one is not broken. Both committed corpora were migrated to v2 anyway,
  so the repository shows the new shape in use rather than only describing it.
- The event **identity schema** — the `EventKey` serialization hashed by
  `Fingerprint` (ARCHITECTURE.md B5) — is code, not a catalogue document, and
  is versioned separately by `FingerprintVersion` (`internal/matching`),
  deliberately not by these document versions: a taxonomy or catalogue-only
  release never churns fingerprints. A future split of the schema into a
  document ships as `schemas/v2/`.

## Canonical form and ordering

Every catalogue document must be in the canonical byte form: 2-space-indent
JSON in the struct field order declared by the Go types (`internal/domain`,
`internal/taxonomy`), with a trailing newline. Catalogue arrays use a fixed
canonical order:

- team files: records sorted by `id`
- `rules.json`: rules sorted by `id` (pattern order within a rule is meaningful)
- `roles.json`: roles byte-sorted, unique case-insensitively
- `taxonomy.json`: `families`, `roles` and `events` sorted by `id`; `statuses` in the fixed canonical order
- `provenance.json`: sources in review order; map keys in sorted order
- `corpus.json`: article order is meaningful (it is the order the pipeline
  runs); no array is re-sorted

Cross-file contracts: team ids are unique across all team files and match
the filename metadata (competition, subdivision, conference); rule ids are
canonical taxonomy event ids with compatible category/kind/cross_league/
competitions; every role resolves to a canonical taxonomy role; the full
configuration assembled from the documents passes `ValidateConfig` and RE2
rule compilation.

## Enforcement

The schemas are the contract; enforcement is offline and deterministic:

- `go run ./cmd/gencatalog -validate` — validates every catalogue document
  on disk (strict JSON with unknown fields rejected, canonical byte form,
  canonical ordering, per-document and cross-file contracts). Reports every
  offending path and field. CI runs it on every pull request.
- `go run ./cmd/gencatalog` — deterministic regeneration of the team files
  from the reviewed sources (standings snapshots + verified metadata);
  identical inputs produce byte-identical files. CI regenerates into a
  scratch directory and compares byte-for-byte against the committed files.
- The embedded loader (`internal/catalog.DefaultConfig`) and the taxonomy
  loader (`internal/taxonomy.Load`) fail closed at build/run time on the
  same contracts.

The Go validator (`internal/catalogcheck`) is a faithful Go mirror of the
schemas; because the project has no third-party dependencies, both are
shipped and CI runs the Go mirror. Third-party JSON Schema tools may
validate the same documents against the `v1` schemas directly.

There is no player or coach catalogue by design (ARCHITECTURE.md A2/A3);
none of the schemas admit person records. Person names appear in the corpus
only as synthetic fixture text inside an article, and the scaled corpus
replaces them with deterministic pseudonyms.

## The corpus vocabulary belongs to the catalogue

`corpus.schema.json` deliberately does **not** enumerate annotation families
or event actions. Those vocabularies are `internal/catalog/rules.json`, and
`internal/evalcorpus.Validate(c, cfg)` checks every family and every action
against it. A schema that repeated the list would be a second source of truth
that drifts the moment a rule is added; the catalogue is the one list.

What an event must name follows the rule's kind, which also comes from the
catalogue: a `person` rule requires a person, a `team_pair` rule requires a
team and an opponent, and a `league` rule requires neither. A score requires a
date, because a score with no date cannot be placed against another game.
