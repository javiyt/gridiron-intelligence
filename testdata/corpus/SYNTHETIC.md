# The synthetic corpus (ticket #98)

`synthetic-v1.json` is a **generated** regression corpus: 96 articles, 101
labelled events, 49 stories, covering **all 41 rules in all 17 families** of
the rule catalogue, across all four leagues.

It exists because the hand-written corpora could not. `corpus.json` is 18
articles in 5 families and `scaled-v1.json` is 16; the catalogue has 41 rules
in 17 categories. A regression corpus that covers 12% of the taxonomy cannot
tell you whether a change to a rule pattern broke anything outside the handful
of shapes it happens to contain.

## Regenerating it

The corpus is a build artefact, not a hand-maintained file. It is produced by
`cmd/gencorpus` from three inputs and nothing else:

```
go run ./cmd/gencorpus -seed gridiron-synthetic-v1 -out testdata/corpus/synthetic-v1.json
go run ./cmd/gencorpus -check testdata/corpus/synthetic-v1.json
```

The seed is a constant in the CLI, not a flag, so `-check` takes no arguments
and there is no way to verify a corpus against a seed nobody recorded. CI runs
`-check` on every push; a hand edit fails the build with
`not what the generator produces`.

The three inputs are:

1. **`internal/corpusgen/templates.json`** — 41 sentence templates, one per
   catalogue rule, plus the slot pools. This is **source, not data**: editing a
   template changes the corpus and `-check` reports the difference. The test
   set is checked for exact equality against the catalogue, so a rule added
   without a template fails the build rather than silently going uncovered.
2. **The committed catalogues** (`internal/catalog`: rules, teams, roles) —
   the team ids, role prefixes and rule kinds the labels are built from.
3. **`testdata/corpus/coverage.json`** — the article budget per league and the
   rule floor from #96.

There is **no network access, no store connection and no new module
dependency**. `internal/corpusgen` performs no I/O at all: templates are
`//go:embed`-ed, and the catalogue and profile arrive as arguments.

## Determinism

Every slot is drawn from `FNV-1a(seed ‖ article id ‖ slot name)`, never from a
counter and never from `math/rand`, which the runtime core does not use.
Running the generator twice produces **byte-identical** output, asserted by
test.

The article id carries no seed: `nfl-syn-signed-025-a` names a slot, so a
re-seeded corpus stays comparable article-for-article with this one. Only the
*text* changes when the seed changes, never the identity.

## Provenance

Every article is `reconstructed` with an `example.invalid` URL and a
`synthetic` license, exactly as [`README.md`](README.md) requires. No stored
headline or summary from the news store is copied, rewritten or paraphrased;
the generator never sees the store.

## The label follows the template, not the rule

This is the rule that makes the corpus trustworthy, and it is the one worth
explaining.

A template that never puts a club in the prose **labels no club**. A template
that states no person **labels no person**. Filling `team` or `person`
anyway — because the rule's kind says a person is required — would put a claim
in the corpus that the extractor is right not to make, and the corpus would
record the engine's correctness as a miss.

Two consequences of the extractor's real behaviour shaped the templates. Each
was found by generating the corpus and reading it back through `Engine.Extract`
before any of it was labelled:

- **A role prefix must be in `internal/catalog/roles.json`.** An unknown
  prefix poisons the person span (`people()` returns nothing) and the rule
  emits `missing_person`. `snapper` is not in the catalogue; `long snapper`
  is.
- **A rule whose patterns name no club still needs one in context**, either in
  the clause or as the only club named in the title. Templates for those rules
  (`practice_absence`, `practice_return`, `retired`, `transfer_portal_*`)
  carry `{team}` even though the label may not use it.
- **The title is read as well as the content.** A title that restates the fact
  in a different voice produces a *second* event, and one that states no date
  produces an event that can never match exactly — an event with no resolved
  date is excluded from strict fingerprints. Templates therefore keep title and
  content in the same voice and state a date in both.

`game_preview` additionally carries `"status": "planned"`. The article says the
fixture *will* happen; labelling that as `asserted` would be a claim the text
does not make, and the status field exists precisely so a template can say so.

## How it measures against the coverage profile

`scaledcoverage.Measure` against `coverage.json`:

| | `corpus.json` | `scaled-v1.json` | `synthetic-v1.json` |
| --- | --- | --- | --- |
| Articles | 18 / 96 | 16 / 96 | **96 / 96** |
| League targets missed | 4 | 3 | **0** |
| Rules below minimum | 37 | 38 | **0** |
| Unknown actions | 0 | 0 | **0** |

Every league lands exactly on target and every one of the 41 rules clears its
minimum of 2.

Nine families are **1 or 2 articles short** (roster_transaction by 2, eight
others by 1), for a total shortfall of 10 of 96. This is not a bug in the
allocator; it is two proportional views of the same 96 articles that cannot
both be satisfied. `coverage.json` splits the 96 articles proportionally by
*family* and also proportionally by *league* — the family targets sum to
exactly 96 — but the league split is pushed off proportional by the CFL and
UFL floors (#96) and by the 10 rules the catalogue restricts to one
competition. The generator places rules to hit the **league** budgets exactly
and to give every rule its minimum, because a league with no articles and a
rule with no coverage are both absolute gaps, whereas a family one article
light is a mix that is slightly off.

Closing it means making the allocator family-aware, which belongs with #100
where the corpus grows and gains splits. Recording it here rather than hiding
it behind a rounded percentage is the point of the shortfall number.

## What it measures today

`go run ./cmd/gireval -corpus testdata/corpus/synthetic-v1.json -split all`:

| metric | precision | recall | F1 |
| --- | --- | --- | --- |
| extraction, exact | 1.000 | 1.000 | 1.000 |
| extraction, partial | 1.000 | 1.000 | 1.000 |
| pairwise same-story | 1.000 | 0.976 | 0.988 |
| cluster co-membership | 1.000 | 0.872 | 0.932 |

Extraction is exact on all 101 labelled events with nothing spurious emitted.
That is the point of the corpus: **any change that makes the engine miss,
mislabel or invent an event on any of the 41 rules shows up immediately.**
`TestT98CommittedCorpusExtractsEveryLabelledField` holds the same property in
the test suite, comparing every field the label states — action, person, team,
opponent, competition, status and date — and failing when the extractor asserts
anything the article does not say.

Pairwise and cluster recall are not 1.000, and the gap is measured rather than
mysterious. It is six pairs, and they have two causes:

1. **Five of them are the `partial` stories, and the cluster metric counts
   them.** A partial pair is one article reporting a *subset* of the events of
   another, so the two articles do not carry the same event set and a
   co-membership clusterer keeps them apart. Pairwise matching excludes partial
   pairs by design (`partial is never same-story`), which is why pairwise loses
   one and cluster loses six. This is a property of the metric, not a defect.
2. **One is `game_preview`, and that is a real limitation.**
   `conflicts` in `internal/matching/matching.go` refuses to pair unless *both*
   events are `asserted`, so a genuinely `planned` event can never be recognised
   as the same story across two articles. The template says `"status":
   "planned"` because the article says the fixture *will* happen, and the corpus
   will not mislabel it to make a number look better.

**Zero false merges** in both grouping metrics. The corpus is not lenient; it
simply does not yet measure a ceiling the library has not reached.

### The month the generator avoids

[`#109`](https://github.com/javiyt/gridiron-intelligence/issues/109) is open:
`planRE` in `internal/extraction/extraction.go` matches the bare word `may`, and
being case-insensitive it also matches the **month**. An article dated in May is
graded `planned` however it is written, and two articles reporting the same
May-dated result are then refused as the same story.

`syntheticDate` therefore places events in **January–April** only. The generator
will not build a corpus that encodes a known defect as ground truth: labelling a
May-dated result `planned` would be recording the bug as expected behaviour, and
leaving it `asserted` would leave the corpus failing its own strict test. The
month list is a named variable with the issue referenced beside it, so widening
it once the fix lands is one edit and a regeneration.

## What it cannot show

- **Nothing about real prose.** Every article is one synthetic sentence plus
  at most one neutral filler. Extraction from a full report, with quotes,
  bylines and competing claims, is still unmeasured — the store has no article
  bodies (#94).
- **Nothing about people.** The store has no person labels (#94), so every
  name here is drawn from the synthetic pseudonym pool. The corpus cannot tell
  you whether the extractor finds real people in real text.
- **Nothing about ambiguity.** One fact per article, by construction. Hard
  negatives exist (2 of them, both sharing a person or a club across two
  bulletins in the same league) but the corpus is deliberately unambiguous
  everywhere else, so it cannot measure confusion.

It is a **coverage and regression** instrument, not a difficulty benchmark.
#100 turns it into train/dev/test splits, #101 turns the numbers above into
thresholds, and #103 fine-tunes against it — at which point the two ceilings
above should be read first, because five of the six grouping misses are a
property of the cluster metric rather than anything the library can improve.