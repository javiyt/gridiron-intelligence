# gridiron-intelligence

[![CI](https://github.com/javiyt/gridiron-intelligence/actions/workflows/ci.yml/badge.svg)](https://github.com/javiyt/gridiron-intelligence/actions/workflows/ci.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/javiyt/gridiron-intelligence)](https://goreportcard.com/report/github.com/javiyt/gridiron-intelligence)
[![MIT License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Experimental deterministic Go library for American football news event extraction, matching and conservative story clustering. Supports NFL, NCAA, CFL and UFL competition identifiers. No player or coach catalogue, LLM, external service, database or third-party dependency is required.

## Quick start

Requires Go 1.23 or later (tested with Go 1.23.2, Linux amd64).

```sh
go test ./...
go test -race ./...
go vet ./...
go run ./cmd/gridiron-intelligence -mode extract < testdata/dolphins-ir.json
go run ./cmd/gridiron-intelligence -mode match < testdata/dolphins-ir.json
go run ./cmd/gridiron-intelligence -mode cluster < testdata/dolphins-ir.json
```

The fixture reproduces the facts of two Dolphins stories using reconstructed text; it is not a copy or a live scrape of the original articles. The match command should return `same_story`, two matching event pairs, Jaccard and overlap of 1.

## Mandatory requirements

### English-language input only

All text processing assumes English content. The library does not support other languages.

### Mandatory competition specification

Every article must declare its competition (NFL, NCAA, CFL, UFL). The library does not infer this from text.

### No person or coach catalogue

The library does not maintain or look up player, coach, or team rosters. The NFL, CFL and UFL team catalogues are complete for the documented 2026 season with source provenance (`internal/catalog/PROVENANCE.md`); the NCAA entries remain illustrative seed data and are not comprehensive.

### No LLM usage

The library is entirely deterministic. No machine learning or large language models are used.

### No persistence or scraping dependencies

The library is stateless and does not store data. It does not support web scraping. Consumers handle persistence, scraping, and data collection outside the library.

## Extract mode example

Given `testdata/dolphins-ir.json`:

```json
[
  {
    "id": "a",
    "competition": "NFL",
    "source": "The Phinsider",
    "title": "Dolphins place two players on IR",
    "content": "The Miami Dolphins placed wide receiver Malik Washington and safety Ronnie Harrison Jr. on injured reserve. Quarterback Malik Willis is expected to start against the Denver Broncos.",
    "published_at": "2026-12-02T01:10:00Z"
  },
  {
    "id": "b",
    "competition": "NFL",
    "source": "Miami Dolphins",
    "title": "Dolphins make roster moves",
    "content": "The Miami Dolphins placed safety Ronnie Harrison Jr. and wide receiver Malik Washington on injured reserve.",
    "published_at": "2026-12-01T21:00:00Z"
  }
]
```

Run extraction:

```sh
go run ./cmd/gridiron-intelligence -mode extract < testdata/dolphins-ir.json
```

Expected output extracts events for both articles:

```
Event from article a: IR placement, Malik Washington (WR), Ronnie Harrison Jr. (S)
Event from article a: Game expectation, Malik Willis (QB)
Event from article b: IR placement, Ronnie Harrison Jr. (S), Malik Washington (WR)
```

## Match mode example

Run matching to identify identical events across articles:

```sh
go run ./cmd/gridiron-intelligence -mode match < testdata/dolphins-ir.json
```

Expected output:

```
Decision: same_story
Pairs: 2
Jaccard: 1.0
Overlap: 1.0
```

The library identifies both IR placement events as matching across the two articles.

## Cluster mode example

Run clustering to group articles about the same story:

```sh
go run ./cmd/gridiron-intelligence -mode cluster < testdata/dolphins-ir.json
```

Expected output:

```
Clusters: 1
Cluster 1: [a, b]
```

Articles a and b cluster together as duplicates of the same story.

## Library API

```go
package main

import (
    "fmt"
    "time"
    gridironintelligence "github.com/javiyt/gridiron-intelligence"
)

func main() {
    e, err := gridironintelligence.New(gridironintelligence.DefaultConfig())
    if err != nil { panic(err) }
    a := gridironintelligence.Article{
        ID: "a", Competition: gridironintelligence.NFL,
        Title: "Dolphins place two players on IR",
        Content: "Miami Dolphins placed WR Malik Washington and safety Ronnie Harrison Jr. on injured reserve.",
        PublishedAt: time.Date(2026, 12, 1, 21, 0, 0, 0, time.UTC),
    }
    b := a
    b.ID = "b"
    b.Title = "Dolphins make roster moves"
    b.Content = "Dolphins placed Ronnie Harrison Jr. and Malik Washington on IR."
    x, err := e.Extract(a)
    if err != nil { panic(err) }
    y, err := e.Extract(b)
    if err != nil { panic(err) }
    fmt.Println(e.Match(x, y).Decision) // same_story
}
```

## Processing contract

Competition, publication timestamp and text are required. The consumer supplies a clean English title, description and article body (not HTML). Classification, scraping and persistence are outside the library.

### Input and configuration validation

`New(Config)`, `Extract(Article)` and `ValidateArticles([]Article)` enforce the public contracts and never panic. Failures are returned as `*ValidationError` with a dotted `Field` path (e.g. `teams[3].id`, `articles[1].id`, `event_date`) and a `Message` stating what is accepted. Errors wrap sentinel classes checkable via `errors.Is`: `ErrInvalidCompetition`, `ErrMissingText`, `ErrMissingPublishedAt`, `ErrInvalidEventDate`, `ErrDuplicateID` and `ErrInvalidConfig`.

Article contract, enforced by `ValidateArticle` / `Extract`:

- `competition` must be one of `NFL`, `NCAA`, `CFL`, `UFL`; it is never inferred.
- `published_at` is required and must not be the zero time.
- At least one of `title`, `description`, `content` must contain non-whitespace text.
- `event_date`, when present, must be a real `YYYY-MM-DD` date (independently established event date; do not copy the publication date into it).

Batch contract, enforced by `ValidateArticles` (and by the CLI on its stdin input): duplicate non-empty article ids are rejected, because `Cluster` and the match/cluster modes require stable, unique ids. Articles without ids are accepted.

Configuration contract, enforced by `ValidateConfig` (used by `New`):

- `window_hours` must be greater than zero; `text_threshold` must be a number in `(0, 1]` (NaN rejected).
- `teams`, `rules` and `roles` are required and non-empty.
- Teams need a non-empty `id` (unique) and non-whitespace `name`, with a valid `competition`.
- Rules need a non-empty `id` (unique), non-whitespace `category`, at least one non-empty `patterns` entry (Go RE2, compiled with `{{team}}`, `{{origin}}`, `{{opponent}}`, `{{person}}` expansion), `kind` in `person`, `team_pair`, `team`, `league` (empty defaults to `person`), and valid `competitions`.
- Roles must be non-whitespace strings; an empty role would corrupt the role regular expression and is rejected.

### Determinism and compatibility

The library is a pure function of its inputs: no I/O, no clocks, no randomness, no external services and no learned models. Go's RE2 guarantees linear-time pattern compilation and matching. `Extract` emits events sorted by a stable key, `Cluster` sorts its input before the greedy complete-link pass, and `Fingerprint` is SHA-256 over the sorted event key, so identical inputs always produce identical outputs across runs and platforms. Requires Go 1.23 or later.

A regression baseline (fixtures, golden outputs, coverage and benchmark figures) is recorded in [BASELINE.md](BASELINE.md); fixture provenance is in [`testdata/PROVENANCE.md`](testdata/PROVENANCE.md).

`EventDate` is optional and means independently established event date in YYYY-MM-DD format; do not copy publication date into it. Currently article-wide; omit when the article covers multiple dates. Strict SHA-256 fingerprints require a known date and sufficient structured attributes.

Rules use Go RE2 expressions. `{{team}}`, `{{origin}}`, `{{opponent}}` and `{{person}}` expand to named capture groups. Names are recognized through action patterns, capitalized tokens and role prefixes; no lookup of people is used.

Rules are evaluated for the supplied league. Explicit full team names may resolve outside it for rules marked `cross_league`. An ambiguous team alias is not assigned an ID. The supplied league is retained in each event as `article_competition`.

Each extracted event includes its rule, matched text, field, actor/participants, reported status and primary/context flag. `asserted` is a linguistic status, **not** independent verification. Status and prominence are heuristic.

The default time window is 48 hours for person events lacking verified dates. Repeated events within this interval may still be ambiguous. Game events require verified dates before an automatic match.

`Match` returns one of: `duplicate`, `same_story`, `related`, `candidate`, `separate`. Shared subsets are related, never a full story merge. Text-only cosine similarity of binary uni/bi/trigrams yields review candidates only. Contradictory structured events are not overridden by lexical similarity.

`Cluster` uses a sorted greedy complete-link policy: every pair in a cluster must match as a duplicate or same story. It does not merge transitively. Supply stable, unique IDs. `Candidates` scans a supplied feature pool; no persistent index is implemented. Use bounded batches; this is not a high-volume indexed engine yet.

## Catalogues and configuration

`internal/catalog/teams.json` contains 32 NFL, 9 CFL and 8 UFL teams verified for the documented 2026 season (cities, nicknames, common abbreviations, aliases, applicable historical names with validity metadata — see `internal/catalog/PROVENANCE.md`), plus 19 illustrative NCAA teams. The NCAA entries are seed data, not a verified roster; complete and validate that catalogue before production. No player or coach files exist.

`internal/catalog/rules.json` contains 23 initial action rules. `DefaultConfig()` loads the embedded catalogue and role dictionary. A caller may extend or replace `Config.Teams`, `Config.Rules` and `Config.Roles` before calling `New`. The CLI accepts `-config path.json` (a JSON configuration overriding defaults by top-level field).

## Architecture and non-goals

See [ARCHITECTURE.md](ARCHITECTURE.md) for the recorded architecture decisions (mandatory league context, static team catalogues, discovered person mentions, deterministic rule-based processing), the module boundaries (catalogues, extraction, normalization, matching, clustering, optional indexing) and the explicit non-goals that keep network, database, RSS and Hugo integration outside the core library.

## Known limitations

This is a proof of concept, not a production-ready event coreference engine.

- Expand the gridiron event taxonomy (contracts, injuries, practice squad, coaching roles, recruiting, rules, game identity, awards and more); add qualifiers for contract, roster destination, injury type and draft selection.
- Improve rule grammar, bullet lists, capitalization variants, surname-only and pronoun resolution, historical mentions, quotation and negation scope. Full-name normalization is present; contextual surname linking is not yet implemented. One event can have more than one person via separate atomic events; this does not model every complex relation.
- Primary status uses title/description and first three body clauses; this can miss events later in articles or include incidental early mentions. No general independent NER component is included.
- Replace simple text similarity with an optional deterministic corpus-snapshot TF-IDF index; keep statistical-only matches non-merging by default.
- Implement stable event identities with temporal and qualifier resolution, better one-to-one assignment, candidate indexing and incremental reconciliation.
- Label a real multi-league corpus with positive and difficult negative pairs; measure precision, recall and F1, by league and action. Evaluate on Raspberry Pi and macOS ARM64. Current automated tests check behavior on synthetic fixtures; coverage is not extraction accuracy.
- Run in shadow mode alongside HuddleScope before using automatic story merges.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for contribution guidelines.

## Security

See [SECURITY.md](SECURITY.md) for security policy and known vulnerabilities.

## License

[MIT License](LICENSE)
