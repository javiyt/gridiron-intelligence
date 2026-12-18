# The synthetic corpus (tickets #98 and #100)

`synthetic-v1.json` is a **generated** regression corpus: 97 articles, 104
labelled events, 56 stories, 99 labelled pairs, covering **all 41 rules in all
17 families** of the rule catalogue, across all four leagues, and split into
**train, dev and test**.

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
| Articles | 18 / 96 | 16 / 96 | **97 / 96** |
| League targets missed | 4 | 3 | **0** |
| Family targets missed | 9 | 8 | **0** |
| Rules below minimum | 37 | 38 | **0** |
| Unknown actions | 0 | 0 | **0** |

Every league, every family and every one of the 41 rules clears its target.
`TestT100CorpusMeetsEveryProfileMinimum` holds that in the test suite and names
the axis it missed rather than reporting one number.

### Why 97 and not the 96 the profile states

The profile's `article_target` is 96 and the corpus is one article longer. That
is arithmetic the catalogue forces, not slack in the generator, and it is worth
writing down because it is the kind of number that looks like a bug.

The catalogue restricts ten of the 41 rules to a single competition, and the
two CFL-only rules — `negotiation_list_added` and `suspended_list_added` — are
the **whole** of the `league_transaction` family. That family's target is five
articles, so the CFL must carry five, and the profile's CFL target of four
cannot be met exactly: a family target is a shared minimum, and the league
holding all of its rules holds all of its articles.

The family targets carry five articles of slack over the rule minimums (96
against 82 at the floors), and the CFL floor forces one more, so the smallest
corpus that satisfies every stated minimum is **97**. The deal reports the
conflict instead of hiding it: `corpusgen.verifyPlan` fails the build if a rule,
a family or a league comes in under, so a future catalogue edit that makes the
minimums unsatisfiable is a build failure rather than a quietly smaller corpus.

### How the deal works

Each rule is broken into whole two-article stories plus one bulletin-only story
when its minimum is odd, because a rule needing three articles cannot be carried
by whole stories alone. Rules confined to one league go there and reserve their
articles from that league's budget; the rest are dealt to whichever league has
the most room left, so the thin leagues are filled first rather than last. The
one-article remainder between the 96 minimums and the 97 budgets is dealt as
bulletin-only stories of rules the profile already covers.

The deal is exact arithmetic over the catalogue and the profile. It consults no
counters, so editing a template does not shift the articles that follow.

## The splits

`evalcorpus.SplitFor` maps a story id to a split by FNV-1a modulo 10: buckets
0–6 are **train**, 7–8 **dev**, 9 **test**. The mapping is a pure function of
the story id, so no hand edit can move an article from one split to another —
that is what makes the splits *pinned* rather than conventional.

A hash does not know about leagues, though. Hashing 56 story ids left the dev
split with no NCAA story and the test split with no UFL story, and a test split
blind to a competition cannot report on it — which is exactly what #103 does
with the test split. So the generator **names each story to land in the split
its league's rotation calls for**, searching numeric suffixes until the hash
agrees (`corpusgen.stratify`). The rotation is a fixed pattern read from the
front, which is what gives a thin league the coverage it can offer: it opens
train, test, dev, so a league with three stories lands one in each split.

| split | stories | articles | NFL | NCAA | CFL | UFL |
| --- | --- | --- | --- | --- | --- | --- |
| train | 32 | 56 | 35 | 17 | 2 | 2 |
| dev | 12 | 22 | 15 | 5 | 2 | — |
| test | 12 | 19 | 11 | 5 | 1 | 2 |

**UFL is the one gap and it is arithmetic, not oversight.** Four articles is
two stories, and two stories cannot cover three splits; the rotation gives it
train and test. `TestT100EveryLeagueIsRepresentedInEveryUsableSplit` asserts
this exactly, including the exception, so a change to the rotation has to
revisit the record rather than silently widen it.

`TestT100SplitsAreDisjoint` fails if any story appears in two splits, and
`TestT100EverySplitIsUsable` fails if a split drops below 10% of the stories,
which is the point at which reporting on it stops meaning anything.

## The cluster labels

Every article carries `annotation.cluster`, set to its story id. That labels
grouping without hand-written pairs: articles sharing a cluster must be grouped
together, and no article of another story may join them. It also makes the
adversarial negatives checkable, because two stories that look alike but carry
different clusters must stay apart.

The three shapes a matcher has to get right are all present:

- **duplicates** — the bulletin and the report of one story, 34 positive pairs;
- **near-duplicates** — the same story in two voices, the report adding a
  second event the bulletin does not state;
- **adversarial negatives** — `corpusgen.lookalikes` forces a same-club,
  different-person, different-fact pair into **every league**, which is the
  shape that trips a matcher that matches on club alone. Five hard negatives
  are labelled.

The substitution happens before any article is rendered and before any label is
built, so the text and the ground truth still agree: the label states what the
article states, whichever club that turns out to be.

## What it measures today

`go run ./cmd/gireval -corpus testdata/corpus/synthetic-v1.json -split all`:

| metric | precision | recall | F1 |
| --- | --- | --- | --- |
| extraction, exact | 1.000 | 1.000 | 1.000 |
| extraction, partial | 1.000 | 1.000 | 1.000 |
| pairwise same-story | 1.000 | 0.971 | 0.985 |
| cluster co-membership | 1.000 | 0.805 | 0.892 |

Extraction is exact on all 104 labelled events with nothing spurious emitted.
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
- **Nothing about ambiguity.** One fact per article, by construction. Five hard
  negatives exist, one per league, each a same-club/different-person lookalike
  across two bulletins, but the corpus is deliberately unambiguous everywhere
  else, so it cannot measure confusion.
- **Nothing from the dev split's UFL.** Two UFL stories cannot cover three
  splits. See the splits table above.

It is a **coverage and regression** instrument, not a difficulty benchmark.
#101 turns the numbers above into thresholds and #103 fine-tunes against the
splits — at which point the two ceilings above should be read first, because
eight of the nine grouping misses are a property of the cluster metric rather
than anything the library can improve.