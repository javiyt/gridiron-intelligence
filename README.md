# gridiron-intelligence

Experimental deterministic Go library for American football news event extraction,
matching and conservative story clustering. NFL, NCAA, CFL and UFL are supported
competition identifiers. No player or coach catalogue, LLM, external service,
database or third-party dependency is required.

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

The fixture reproduces the facts of two Dolphins stories using reconstructed text;
it is not a copy or a live scrape of the original articles. The match command
should return `same_story`, two matching event pairs, Jaccard and overlap of 1.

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
    a := fe.Article{
        ID: "a", Competition: fe.NFL,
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

`gridiron-intelligence` is a provisional local module path. Before publishing, change
`go.mod` and the CLI import to the actual GitHub module path. For a local consumer,
use `go mod edit -require=gridiron-intelligence@v0.0.0 -replace=gridiron-intelligence=/absolute/path/to/gridiron-intelligence`.
No remote repository or release has been created.

## Processing contract

- Competition, publication timestamp and text are required. The consumer supplies
  a clean English title, description and article body (not HTML). Classification,
  scraping and persistence are outside the library.
- `EventDate` is optional and means independently established event date in
  YYYY-MM-DD format; do not copy publication date into it. Currently article-wide;
  omit when the article covers multiple dates. Strict SHA-256 fingerprints require
  a known date and sufficient structured attributes.
- Rules use Go RE2 expressions. `{{team}}`, `{{origin}}`, `{{opponent}}` and
  `{{person}}` expand to named capture groups. Names are recognized through action
  patterns, capitalized tokens and role prefixes; no lookup of people is used.
- Rules are evaluated for the supplied league. Explicit full team names may resolve
  outside it for rules marked `cross_league`. An ambiguous team alias is not assigned
  an ID. The supplied league is retained in each event as `article_competition`.
- Each extracted event includes its rule, matched text, field, actor/participants,
  reported status and primary/context flag. `asserted` is a linguistic status,
  **not** independent verification. Status and prominence are heuristic.
- The default time window is 48 hours for person events lacking verified dates.
  Repeated events within this interval may still be ambiguous. Game events require
  verified dates before an automatic match.
- `Match` returns one of: `duplicate`, `same_story`, `related`, `candidate`,
  `separate`. Shared subsets are related, never a full story merge. Text-only
  cosine similarity of binary uni/bi/trigrams yields review candidates only.
  Contradictory structured events are not overridden by lexical similarity.
- `Cluster` uses a sorted greedy complete-link policy: every pair in a cluster must
  match as a duplicate or same story. It does not merge transitively. Supply stable,
  unique IDs. `Candidates` scans a supplied feature pool; no persistent index is
  implemented. Use bounded batches; this is not a high-volume indexed engine yet.

## Catalogues and configuration

`catalog/teams.json` contains 32 NFL, 9 CFL, 19 illustrative NCAA teams and one
illustrative UFL team. These are seed data, not a verified current roster of
competitions, especially NCAA/UFL. Complete and validate those catalogues before
production. No player or coach files exist.

`catalog/rules.json` contains 23 initial action rules. `DefaultConfig()` loads the
embedded catalogue and role dictionary. A caller may extend or replace `Config.Teams`,
`Config.Rules` and `Config.Roles` before calling `New`. The CLI accepts
`-config path.json` (a JSON configuration overriding defaults by top-level field).

## Roadmap and known limitations

This is a proof of concept, not a production-ready event coreference engine.

- Expand the gridiron event taxonomy (contracts, injuries, practice squad,
  coaching roles, recruiting, rules, game identity, awards and more); add
  qualifiers for contract, roster destination, injury type and draft selection.
- Improve rule grammar, bullet lists, capitalization variants, surname-only and
  pronoun resolution, historical mentions, quotation and negation scope.
  Full-name normalization is present; contextual surname linking is not yet
  implemented. One event can have more than one person via separate atomic events;
  this does not model every complex relation.
- Primary status uses title/description and first three body clauses; this can
  miss events later in articles or include incidental early mentions. No general
  independent NER component is included. English only at this stage.
- Replace simple text similarity with an optional deterministic corpus-snapshot
  TF-IDF index; keep statistical-only matches non-merging by default.
- Implement stable event identities with temporal and qualifier resolution,
  better one-to-one assignment, candidate indexing and incremental reconciliation.
- Label a real multi-league corpus with positive and difficult negative pairs;
  measure precision, recall and F1, by league and action. Evaluate on Raspberry Pi
  and macOS ARM64. Current automated tests check behavior on synthetic fixtures;
  coverage is not extraction accuracy.
- Run in shadow mode alongside HuddleScope before using automatic story merges.

No license has been selected yet. Choose one before publishing this as open source.
