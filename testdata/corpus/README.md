# Labeled multi-competition evaluation corpus (ticket #31)

Versioned, license-safe evaluation corpus for matching and story-grouping
quality across **NFL, NCAA, CFL and UFL**. The corpus is data consumed by
tests and by downstream evaluation harnesses; the library core never reads
it at runtime.

## Files

- `corpus.json` — the versioned corpus (schema version `1`): articles with
  provenance, ground-truth event annotations and labeled story pairs.
- `README.md` — this document: annotation guidelines, licensing, hard
  negatives, split strategy and family coverage.

The structural contract is validated by `internal/evalcorpus`
(`Validate`, `Corpus.Report`, `SplitFor`). `corpus_test.go` and
`ticket31_test.go` fail when the shipped corpus drifts from the contract.

## Licensing and reconstruction policy

No copyrighted article text is redistributed. Every article in
`corpus.json` is **reconstructed synthetic text** that reproduces the
*shape of the facts* common in football-news coverage (a signing report,
an IR placement, a portal entry, a coaching hire) without copying any
real article. Concretely:

- Player and coach names are synthetic (`Malik Washington` aside, which
  reuses the already-public synthetic-fixture name from
  `testdata/PROVENANCE.md`; all others are invented).
- `source.url` always uses the reserved, non-resolving domain
  `example.invalid` (RFC 2606), so no CI run or consumer can reach a
  real source.
- `source.reconstructed` is `true` and `source.license` records the
  reconstruction for every article; the corpus-level `license` block
  states the policy.
- The validator (`internal/evalcorpus.Validate`) requires the licensing
  record on every article and rejects unknown source kinds, so future
  articles can only be added as `reconstructed`, `permitted_snippet` or
  `link_only` — never as a copy of a full copyrighted article.

## Corpus schema (version 1)

```jsonc
{
  "version": "1",
  "license": { "policy": "...", "notes": "..." },
  "articles": [{
    "id": "unique article id",
    "competition": "NFL | NCAA | CFL | UFL",   // mandatory (A1)
    "story_id": "underlying event the article reports",
    "title": "...", "content": "...",
    "source": {
      "kind": "reconstructed | permitted_snippet | link_only",
      "url": "...", "license": "...", "reconstructed": true,
      "published_at": "RFC3339"
    },
    "annotation": {
      "family": "transaction | injury | portal | coaching",
      "events": [{
        "action": "catalogue rule action id",
        "person": "synthetic name",
        "team": "catalogue team id",
        "competition": "must equal the article competition",
        "status": "asserted"
      }]
    }
  }],
  "pairs": [{
    "a": "article id", "b": "article id",
    "label": "positive | partial | negative",
    "story_id": "...",
    "hard_negative": true,          // only for negatives, with a note
    "note": "why this pair is labeled this way"
  }]
}
```

## Annotation guidelines

1. **One story per `story_id`.** Articles sharing a `story_id` report the
   same underlying event (report + team announcement, wire + outlet).
   Different underlying events always get different `story_id`s, even
   when they look identical (see hard negatives).
2. **Events are ground truth, not extraction output.** Annotate the
   events a careful human reader would extract: the atomic action
   (`signed`, `waived`, `placed_on_ir`, `transfer_portal_entered`,
   `hired`, ...), the affected person, the catalogue team id and the
   competition. Status is `asserted` unless the article clearly reports a
   rumor or denial.
3. **Competition context is mandatory.** An annotated event's
   `competition` must equal the article's `competition`; the validator
   enforces this (same rule as the core, A1).
4. **Partial coverage is first-class.** When one article reports a subset
   of the events of another article about the same story, label the pair
   `partial` and keep the union annotated on the fullest article.
5. **Text stays extractable.** Fixture text uses the sentence shapes the
   catalogue rules are written for (team-qualified references, person
   directly after the action verb). This keeps the corpus an evaluation
   of *matching and grouping*, not of regex coverage.

## Hard negatives

A hard negative is a negative pair that a naive matcher could plausibly
merge. Every hard negative carries `"hard_negative": true` and a `note`
explaining why it is hard. The corpus ships these families:

- **Same person, opposite action**: `nfl-sign-a` (signed) vs
  `nfl-waive-washington` (waived) — same team, hours apart.
- **Same team, same action, different person**: `nfl-sign-a` vs
  `nfl-sign-jones`.
- **Same action, different person and school**: `ncaa-portal-a` vs
  `ncaa-portal-hardneg`.
- **Same nickname, different leagues**: `cfl-sign-a` (BC Lions) vs
  `cfl-hardneg-lions` (Detroit Lions).
- **Identical person name, cross-league**: `cfl-sign-a` vs `ufl-sign-a`
  (both "signed Tyler Boyd").

## Split strategy (no leakage)

Splits are assigned from the **underlying story id**, never from the
article: `internal/evalcorpus.SplitFor` is a pure FNV-1a modulo function
(0–6 train, 7–8 dev, 9 test). Consequences:

- Articles of one story always land in the same split, so a positive or
  partial pair can never straddle splits — no leakage.
- Negative pairs deliberately pair cross-story articles and therefore may
  connect a train story to a test story; the report counts a negative
  pair under **both** stories' splits.
- The mapping is deterministic and reproducible on every machine — no
  randomness, no wall clock, no network.

## Event-family coverage

| family      | leagues represented                                  |
| ----------- | ---------------------------------------------------- |
| transaction | NFL (signed/waived), CFL, UFL                        |
| injury      | NFL (multi- and single-player IR)                    |
| portal      | NCAA (transfer portal entry)                         |
| coaching    | NCAA (coordinator hires)                             |

All four leagues, all three pair labels and both partial-coverage shapes
(multi-event IR story, two-hire story) are represented; `Corpus.Report`
fails unless leagues and labels stay covered, and asserts every split is
non-empty.

## Extending the corpus

Add articles and pairs to `corpus.json`, keep ids/stories unique, pick a
`story_id` whose `SplitFor` value fills the split you want, then run
`go test ./...` — `Validate`, the coverage report and the pipeline
agreement tests must stay green.
## Evaluating against the corpus

The evaluation CLI (`cmd/gireval`, ticket #32 / ARCHITECTURE.md B10)
runs the pipeline over this corpus and reports extraction, pairwise and
cluster quality (P/R/F1, confusion counts, false merges and missed
matches by league and family) for any split:

```
go run ./cmd/gireval -corpus testdata/corpus/corpus.json -split all -json
```

`testdata/eval/baseline.json` pins the byte-reproducible baseline report
for `-split all`; a test regenerates it on every run, so any corpus or
pipeline change that alters the metrics fails CI until the baseline is
regenerated deliberately. No release thresholds are set yet: thresholds
are only introduced once this recorded baseline has been reviewed.
