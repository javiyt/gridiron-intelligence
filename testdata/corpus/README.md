# Labeled multi-competition evaluation corpus (ticket #31)

Versioned, license-safe evaluation corpus for matching and story-grouping
quality across **NFL, NCAA, CFL and UFL**. The corpus is data consumed by
tests and by downstream evaluation harnesses; the library core never reads
it at runtime.

## Files

- `corpus.json` — the versioned corpus (schema version `2`): articles with
  provenance, ground-truth event annotations and labeled story pairs.
- `scaled-v1.json` — the first scaled regression batch, rewritten from the
  news store. See [`SCALED.md`](SCALED.md).
- `synthetic-v1.json` — the generated corpus covering all 41 catalogue rules
  in all 17 families, with pinned train/dev/test splits and cluster labels.
  See [`SYNTHETIC.md`](SYNTHETIC.md) and `internal/corpusgen`.
  Their committed regression-gate baselines — the confusion counts of every
  scored axis, per split — live in `../eval/` (they are metric documents, not
  corpora): `../eval/synthetic-v1.baseline.json` and
  `../eval/scaled-v1.baseline.json`. See the corpus regression gate section
  below and [`internal/corpusgate`](../../internal/corpusgate).
- `coverage.json` — the coverage profile a scaled corpus must match, with the
  reason for every number. See [`COVERAGE.md`](COVERAGE.md) and
  `internal/scaledcoverage`.
- `DEIDENTIFIED.json` — the committed record of what the re-identification
  audit found in each corpus above, and the ticket that clears each recorded
  finding. See [`DEIDENTIFICATION.md`](DEIDENTIFICATION.md).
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

- Player and coach names are drawn from the committed pseudonym pools in
  `internal/scaledcorpus`, and the audit in `internal/reidentify` rejects any
  name they cannot compose. See
  [`DEIDENTIFICATION.md`](DEIDENTIFICATION.md).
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

### The news store contributes vocabulary, never text (ticket #94)

The scaled corpus planned in #98–#100 is generated from the news store
(see [`../store/INVENTORY.md`](../store/INVENTORY.md)). The store's part
to play is fixed and narrow:

- **It supplies vocabulary and distribution** — which teams exist, which
  competitions and report shapes dominate, which date range is plausible.
- **It supplies no prose.** No stored headline or summary may be copied
  into the corpus, **rewritten or not**.

That second rule is the one worth stating plainly, because paraphrasing is
the tempting shortcut and it does not work here. A light rewrite of a
167-character summary is still a derivative of a copyrighted text; it
inherits whatever is wrong with the original; and it hands us ground truth
we did not choose, because the facts we end up asserting are the original
author's rather than ones we picked so the label is unambiguous. Rebuilding
from facts is both cleaner legally and better for the library.

For the same reason the scaled corpus is `reconstructed` **only**. The
`permitted_snippet` and `link_only` kinds the validator accepts stay valid
for hand-written articles, but neither may be used for generated ones: an
excerpt is stored text, and a link resolves to a real article.

Note what this does *not* claim. `internal/evalcorpus.Validate` checks
that a licensing record exists; it does not pin the policy string, and it
does not enforce the `example.invalid` domain. Both are conventions held
by test, not by the validator.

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
      "family": "a rule catalogue category, e.g. roster_transaction | game",
      "events": [{
        "action": "catalogue rule id",
        "person": "synthetic name (required when the rule kind is person)",
        "team": "catalogue team id",
        "opponent": "catalogue team id (required when the rule kind is team_pair)",
        "score": "27-10 (optional; requires date)",
        "venue": "Harbor Field (optional)",
        "date": "2026-09-14 (optional, YYYY-MM-DD)",
        "competition": "must equal the article competition",
        "status": "asserted"
      }],
      "diagnostics": [{"code": "a code internal/diagnostics can emit", "rule": "optional", "note": "optional"}],
      "cluster": "expected cluster id (optional)",
      "spans": [{"field": "title | content | description", "start": 0, "end": 12}]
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
  (both "signed Ramys Y. Gathrshire").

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

The annotation family **is** the rule catalogue category: there is no second
list to keep in sync (#97). `internal/evalcorpus` checks every family and
every event action against `internal/catalog/rules.json`, so a rule added to
the catalogue without corpus coverage is visible rather than silently absent.

| family             | leagues represented                                  |
| ------------------ | ---------------------------------------------------- |
| roster_transaction | NFL (signed/waived), CFL, UFL                        |
| injury_transaction | NFL (multi- and single-player IR)                    |
| transfer_portal    | NCAA (transfer portal entry)                         |
| coaching           | NCAA (coordinator hires)                             |
| game               | NFL (result with opponent, score, venue and date)    |

`scaled-v1.json` adds a sixth: `contract`.

### What this coverage cannot show (tickets #94, #97)

The corpus is 18 articles across 5 families and 21 events. The rule
catalogue has **41 rules in 17 categories**, so the honest reading of the
table above is that 12 of the 17 categories carry no event here at all.

Ticket #97 widened the schema so a game result can name its opponent, score,
venue and date, and the corpus now carries **1** `team_pair` event: a
`game_win` with opponent, score, venue and date. The other three
`team_pair` rules (`game_loss`, `game_preview`, `game_prediction`) still
carry **zero** events, and 11 of the 17 categories carry none at all.

Two further limits come from the store, not from this corpus (#94):

- **No article bodies exist upstream.** The store's article-shaped tables
  are empty; only headlines and summaries do, averaging 168 characters.
  Nothing here can demonstrate extraction from body text, and adding
  articles by hand does not change that the *shape* being evaluated is a
  headline plus a dek.
- **No person labels exist upstream.** `people` is empty in all 25,432
  stories. Every annotated person today is synthetic and hand-invented.

A high score on this corpus is therefore a statement about matching and
grouping over short fixture text. It is not evidence about extraction from
full reports. #97 widened the schema so the *shape* of the missing coverage
can be labelled; #98 filled the *taxonomy* gap by generating
`synthetic-v1.json`, which carries an event for every one of the 41 rules in
all 17 families. The report-shape gap is still open: no corpus here contains
a full report, because the store has no article bodies.

| corpus | articles | events | families | rules covered |
| ------ | -------- | ------ | -------- | ------------- |
| `corpus.json` | 18 | 21 | 5 | 6 of 41 |
| `scaled-v1.json` | 16 | 14 | 6 | 6 of 41 |
| `synthetic-v1.json` | 97 | 104 | 17 | **41 of 41** |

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

## Corpus regression gate (ticket #102)

CI runs the pipeline over both scaled corpora, split by split, offline, and
compares every scored axis — overall, by competition and by rule family —
against the committed baselines `synthetic-v1.baseline.json` and
`scaled-v1.baseline.json`:

```
go run ./cmd/corpusgate -corpus testdata/corpus/synthetic-v1.json \
  -baseline testdata/eval/synthetic-v1.baseline.json
go run ./cmd/corpusgate -corpus testdata/corpus/scaled-v1.json \
  -baseline testdata/eval/scaled-v1.baseline.json
```

The gate compares **confusion counts, not ratios**: any axis that moved —
regression or improvement alike — fails the check with the family or the
competition named in the axis key (for example
`extraction.by_family.roster_transaction.exact`), so a regression is triaged
from the CI log alone. The baseline is re-recorded with `-update` only in the
pull request that changed the library, which makes the baseline diff the
reviewed record of what the change did to every axis. This is the instrument
#103 tunes against: it tunes on train and dev and reports on test, and the
gate keeps every axis it did not intend to move from moving.

The run is deterministic — counts are integers and the gate never reads the
clock — and offline: CI executes it with `GOPROXY=off`, the same invariant
the consumer tests assert.

### Measured budget (before any corpus-driven tuning)

Recorded 2026-12-18 on the reference machine (darwin/arm64), reproduced by
the commands above; CI prints the same per-split wall-clock on every run:

| Corpus | train | dev | test | Total | Peak RSS |
| --- | --- | --- | --- | --- | --- |
| `synthetic-v1.json` (97 articles) | 7.5s | 7.5s | 7.5s | ~22s | ~165 MiB |
| `scaled-v1.json` (16 articles) | 2.3s | 2.3s | 2.3s | ~7s | ~152 MiB |

Peak RSS includes the Go toolchain; the corpora are small enough that memory
never matters at this scale. The dedicated `Corpus` CI job keeps the gate out
of the Quality job, so a corpus regression is visible on its own and does not
hide behind the coverage gate. The pinning test
(`corpusgate102_test.go`) re-runs the gate over both corpora inside
`go test ./...`, adding ~29s to the root package suite.
