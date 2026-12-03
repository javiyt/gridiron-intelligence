# Architecture and non-goals

This document records the architecture decisions of the core library (`gridironintelligence`) and the explicit boundaries between the core and consumer applications. It is a proof-of-concept record, not a specification: where the code and this document disagree, the code (and its tests) win and this document should be corrected.

## Design goals

1. **Deterministic.** The same input always produces the same output: no I/O, no clocks, no randomness, no external services, no learned models.
2. **Stateless and dependency-free.** The library is a pure function of its inputs; it never reads or writes persistent state and has no third-party Go dependencies (RE2 via `regexp` only).
3. **Explainable.** Every extracted event carries evidence (field, matched text, rule id), and every match/cluster decision carries human-readable reasons.

## Core architecture decisions

### A1. Mandatory league (competition) context

Every article must declare its competition: `NFL`, `NCAA`, `CFL` or `UFL`. The library **never infers** competition from text and rejects articles without it (`ErrInvalidCompetition`).

Why:

- Team names are ambiguous across leagues (e.g. a shared alias could resolve to different team IDs). The declared league disambiguates resolution: `resolve()` prefers names in the article's league and only allows resolution outside it for rules explicitly marked `cross_league`.
- Scoping rules per league (`Rule.Competitions`) is only meaningful with a known league.
- The league is preserved on every event as `article_competition` (the article's declared league) alongside `competition` (the canonical action competition, e.g. a draft event under an NFL team article), so consumers can audit both.

Consequence: consumers must classify each article's league before calling the library (see non-goal N4).

### A2. Static, embedded team catalogues; no person catalogues

Teams are a **static, caller-supplied catalogue** (`Config.Teams`), embedded in the build via `internal/catalog/teams.json` and loaded by `DefaultConfig()`. Each team is `{id, competition, city, nickname, name, abbreviations, aliases, historical_names, season}`; the engine compiles a normalized alias→team index at `New()` time. The NFL, CFL and UFL catalogues are complete for the documented **2026 season** with source provenance (`internal/catalog/PROVENANCE.md`); NCAA entries remain illustrative seed data.

Rules are likewise a static catalogue (`internal/catalog/rules.json`, `Config.Rules`), and the role dictionary (`Config.Roles`) is a static list used to recognize positional names in person spans.

**There is no player or coach catalogue, by design.** Person names are discovered, not looked up (A3). The NFL, CFL and UFL seed catalogues are complete and validated for the documented 2026 season with source provenance (`internal/catalog/PROVENANCE.md`); the NCAA entries remain illustrative and must be completed and validated before production use. Callers may extend or replace `Config.Teams`, `Config.Rules` and `Config.Roles` before calling `New`; the engine deep-copies its config so a live engine can never be mutated by a caller.

Why:

- Gridiron team sets change slowly and are enumerable; a static JSON catalogue is auditable, versioned with the code, and requires no network access.
- Player/coach rosters are large, churn constantly, and would turn the library into a data-maintenance burden. Instead, the library treats person names as *mentioned text* and lets matching operate on normalized person keys.

### A3. Discovered person mentions (no lookup)

Person names are discovered from text, not from a roster:

- Rule patterns reference `{{person}}`, which expands to a **grammatical name list**: one or more capitalized-name tokens (initials, apostrophes, hyphens and Roman-numeral suffixes permitted), optionally prefixed/suffixed with a configured role, joined by commas and "and".
- Discovered spans are then *cleaned*: a leading team name is stripped (e.g. "Dolphins QB John Smith"), a configured role prefix is captured separately, and spans that normalize to a known team alias are discarded (a person is not a team).
- Each person is reduced to a stable `Person{Name, Key, Role}` where `Key` is a normalized, case-folded, punctuation-stripped form used for event keying and matching. Contextual surname-only linking (resolving "Harrison" to "Ronnie Harrison Jr." later in the same article) is a known limitation, not part of the current design.

Why: deterministic name *structure* is far more tractable than identity lookup, and it keeps the library free of roster data (A2). The cost — accepted and documented — is that surname-only and pronoun references are not resolved.

### A4. Deterministic, rule-based processing

Event extraction is a finite, shipped set of **RE2 regex rules** (`internal/catalog/rules.json`, 23 initial rules) matched over sentence clauses, with no learned components:

- Rules declare `category`, optional `competitions`, RE2 `patterns` with `{{team}}`/`{{origin}}`/`{{opponent}}`/`{{person}}` expansions, `cross_league`, and `kind` (`person`, `team_pair`, `team`, `league`; empty defaults to `person`).
- Matching operates on **clauses** (sentences split on terminal punctuation), with per-field clause scoping: title and description clauses are always primary; only the first three content clauses are primary, and clauses containing historical markers ("last year", "previously", years) are never primary.
- Each match is classified into a **linguistic status** — `asserted`, `planned`, `rumored`, `negated` — from clause markers (negation outranks rumor outranks plan). `asserted` is a property of the reporting language, not independent verification of the fact.
- Events are deduplicated on a stable `eventKey` (competition|action|team|opponent|origin|person-key|status|date) and emitted sorted by that key; evidence lists accumulate on merged duplicates.
- RE2 guarantees linear-time compilation and matching (no backtracking), which is required for deterministic, predictable behavior on any platform.

Team resolution inside a clause is conservative: an explicit `{{team}}` span that cannot resolve is dropped (an ambiguous alias is never assigned an ID); a person span without a team span falls back to the unique team mentioned in the clause (person spans removed first, so "Malik Washington" is not read as the team Washington), else to the single team named in the title for primary clauses.

Consequence: the event taxonomy is fixed by the shipped rules; adding actions means editing `internal/catalog/rules.json` (or supplying a config). The known-limitations list in README tracks the taxonomy and grammar gaps this design currently leaves open.

## Module boundaries

The pipeline is: **ingest (consumer) → validation → extraction → normalization → matching → clustering → (optional) candidate indexing (consumer-supplied pool)**. The library owns everything from validation through clustering; ingestion and persistence are outside it.

The core is organized as a hexagonal architecture. The root package `gridironintelligence` is the **public API port**: a thin facade of type aliases and constructor/validator wrappers (`api.go`), so external consumers see one flat surface while the whole model stays behind the module's `internal/` boundary. The internal packages form the application core with a strict inward dependency direction (outer layers import inner layers; `domain` imports nothing else):

- `internal/domain` — value objects and entities (article, team, rule, config, event, features, match). No behavior beyond value checks.
- `internal/normalization` — shared deterministic text normalization (norm, person keys, clauses, tokens).
- `internal/validation` — boundary contracts: sentinels, `ValidationError`, article/batch/config validation.
- `internal/catalog` — embedded seed catalogues and `DefaultConfig`.
- `internal/rules` — rulebook compilation: RE2 patterns, alias/name indexes, role grammar.
- `internal/extraction` — event extraction over clauses (person discovery, team resolution, status classification, dedup and ordering).
- `internal/matching` — fingerprints, pairwise compatibility, `Match`, `Cluster`, `Candidates`, text similarity.
- `internal/engine` — the application service that owns the rulebook and delegates the pipeline steps.

The CLI (`cmd/gridiron-intelligence`) is the one adapter in the repository; consumers of the library use the root facade directly.

### B1. Validation (`validate.go`)

The boundary between consumer and library. `ValidateConfig`, `ValidateArticle` and `ValidateArticles` enforce the public contracts and never panic: every failure is a `*ValidationError` with a dotted `Field` path and a sentinel `Cause` checkable via `errors.Is`. Nothing in the pipeline assumes inputs beyond these contracts.

### B2. Catalogues (`internal/catalog`, `internal/rules`, `catalog/*.json`)

Embedded, static, validated at construction (`New` fails closed on missing/malformed catalogues, unknown competitions, duplicate team/rule ids, empty patterns, or an empty role list). The catalogues are *configuration*, not *state*: an engine instance is immutable with respect to them. Boundary rule: catalogues contain teams, rules and roles — and nothing about individual people or live sports data.

### B3. Extraction (`internal/extraction`)

Input: one validated `Article`. Output: `Features{Article, Events, Teams, Warnings}`. Pure, side-effect-free, deterministic (sorted output, deduplicated events). Extraction never talks to the network, never reads files, and does not depend on any other article — cross-article reasoning belongs to matching/clustering.

### B4. Normalization (`internal/normalization`)

A deliberately thin layer shared by extraction and matching: case-folding, curly-quote replacement, whitespace collapse, person-key reduction, clause splitting (with initial/suffix dot protection), and stop-worded uni/bi/trigram tokenization for the text-similarity signal. No locale tables, no external NER, no stemming. If a normalization change would alter behavior, it must be covered by tests and reflected in the baseline.

### B5. Matching (`internal/matching`: `Match`, `compatible`, `Fingerprint`)

Pairwise decision between two `Features`: `duplicate` (same canonical URL, or identical normalized title+body), `same_story` (every primary event pair-compatible), `related` (some primary events shared, but not all), `candidate` (text similarity only, above `text_threshold`, within the time window, same competition — a review candidate, never an auto-merge), or `separate`.

Boundary rules:

- Matching is **structured-first**: lexical similarity can never override or create a match when structured events disagree.
- `compatible` requires matching action, competition, team, opponent, kind, asserted status, primary flag, identical person key, and (for person events) publication within `window_hours`; team-pair/league/team events never auto-match, and game events require verified dates to distinguish repeated opponents.
- `Fingerprint` (SHA-256 over the event key) is strict: it only issues an identity for `asserted`, `primary` person events with a known real event date and sufficient structure. Fingerprints are content-derived, not stored — there is no identity store.

### B6. Clustering (`internal/matching.Cluster`)

Greedy **complete-link** over sorted (time, id, url, title) input: an article joins a cluster only if it matches as `duplicate`/`same_story` with **every** member. No transitive merging — shared subsets stay separate stories. Input is bounded batches; `Cluster` is not an incremental engine.

### B7. Optional candidate indexing (`internal/matching.Candidates`)

The *only* "index" concept, and it is **not an index in the library**: `Candidates(f, pool)` scans a consumer-supplied feature pool restricted to recent same-league articles plus explicit cross-league compatible events. Any persistent, incremental or corpus-scale indexing (e.g. a deterministic TF-IDF snapshot index) is a consumer responsibility built on top of `Match`/`Fingerprint`. Bounded batches only.

## Explicit non-goals (out of scope for the core library)

The following are excluded from the core library **by design**; consumers implement them outside:

- **N1. Network access.** No HTTP clients, no fetching, no scraping of articles or rosters. Articles arrive as clean English text (title/description/content, not HTML).
- **N2. Persistence.** No databases, key-value stores, caches or file I/O in the library (the only file reads are the embedded catalogues at build time). Consumers own storage, reconciliation history, and identity stores.
- **N3. RSS/Atom ingestion.** No feed parsing or scheduling. Consumers fetch feeds, decode them into `Article` values (including classifying the league), and pass them to the library.
- **N4. Content classification, HTML processing, and source handling.** Competition declaration is mandatory (A1); consumers supply clean text and correct metadata.
- **N5. Hugo integration.** No content generation, templating, site build hooks or publication pipeline. Consumers consume `Match`/`Cluster`/`Fingerprint` results however they like; the library is agnostic to downstream publishing.
- **N6. Machine learning / LLMs.** No learned models of any kind (see A4); determinism is a core guarantee.
- **N7. Person or coach catalogues, and general NER.** People are discovered mentions only (A3); there is no roster lookup, no entity store, no contextual surname resolution.
- **N8. Non-English input.** All processing assumes English.
- **N9. High-volume indexed operation.** The library processes bounded batches in memory; it is not a streaming or indexed engine (B6/B7).

## Repository layout

```
gridiron-intelligence/
  doc.go                     package documentation
  api.go                     public API facade: type aliases, sentinels, constructors, validators
  internal/
    domain/                  value objects and entities (competition, article, team, rule, config, event, features, match)
    normalization/           norm, person keys, clause splitting, tokenization
    validation/              boundary contracts: ValidationError, sentinels, Validate* entry points
    catalog/                 embedded seed catalogues (teams.json, rules.json) + DefaultConfig
    rules/                   rulebook compilation: RE2 patterns, alias/name indexes, role grammar
    extraction/              clause extraction, person discovery, team resolution, status classification
    matching/                Fingerprint, compatibility, Match, Cluster, Candidates, text similarity
    engine/                  application service: owns rulebook + config, delegates pipeline steps
  cmd/gridiron-intelligence/ CLI adapter: extract | match | cluster over stdin JSON, optional -config
  testdata/                  fixtures + provenance (see testdata/PROVENANCE.md)
```

Cross-cutting guarantees: no goroutines, no I/O beyond the embedded catalog, no global mutable state, `go vet`/`golangci-lint` clean, and behavior pinned by the regression baseline in `BASELINE.md`.
