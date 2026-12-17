# The coverage profile

`coverage.json` states the shape the scaled regression corpus must have, and
`internal/scaledcoverage` measures any corpus against it.

It exists because a corpus that over-represents one league or one report shape
tunes the library toward that shape and then reports a number that describes
the corpus rather than the library. Without a stated target, "the score went
up" is not evidence of anything.

## Where the numbers come from

The store was measured on **2026-12-16**:

| | Stories |
| --- | --- |
| All stories | 26,634 |
| With teams | 17,340 |
| With a competition | 18,029 |
| With people | **0** |

Competition breakdown, after folding the two NCAA divisions the way the
library folds them:

| Competition | Stories | Share | Target | Basis |
| --- | --- | --- | --- | --- |
| NFL | 12,503 | 0.69347 | 61 | proportional |
| NCAA | 5,411 | 0.30013 | 27 | proportional |
| CFL | 95 | 0.00527 | 4 | **floor** |
| UFL | 20 | 0.00111 | 4 | **floor** |

Article target: **96**.

### Why CFL and UFL are floors and not proportions

A proportional share of 96 articles gives UFL **0.11 of an article**. Rounding
that to zero would mean the corpus contains no UFL coverage at all, and a
league the library claims to support would go untested. So the thin leagues
carry a stated floor of 4 each, the floors are taken first, and the remainder
is split proportionally between the two large leagues.

This is called out rather than buried: a floor is a decision, and a reader
should be able to see that the CFL and UFL columns are not what the store
says about the world.

### Why the store cannot supply the rest

The store records teams and competitions. It records **no people** and **no
report shapes**. So:

- Rule minimums are **coverage requirements**, not proportions. Every
  targeted rule needs at least 2 labelled examples because a rule with one
  example cannot distinguish a working extractor from a lucky one.
- Family targets are split in proportion to the number of catalogue rules
  each family carries, not to any store frequency, because there is no store
  frequency for a shape. #97 moved the vocabulary from a hand-kept four-family
  list to the catalogue's own categories, so there are now 17 of them and the
  split is computed over all 17 rather than over four.

Claiming these numbers were derived from the store would be a lie, and the
profile says which is which on every entry.

## What is excluded, and why

| Excluded | Stories | Reason |
| --- | --- | --- |
| Stories with no competition | 8,605 | The library requires competition context on every article. These are the largest single group in the store and cannot become corpus articles as they stand. **This is a finding about the store, not a gap in the profile.** |
| People | 0 | The store holds no person labels, so person ground truth cannot come from it. |
| Cross-story clustering labels | — | The store records one article per story and never links two, so no two store stories can be shown to be the same event. |
| A rule for voluntary resignation | — | No coaching rule expresses a coach stepping down of his own accord. |
| A rule for return from retirement | — | No category carries it; portal rules describe a different event. |

The last two were found by measuring the committed corpus against the profile:
two real store stories used actions that are not catalogue rules at all, so
they could never score. Two of the four were remapped to truthful catalogue
rules (`practice_return`, `transfer_portal_exited`); the other two are the
catalogue gaps recorded above.

A sixth exclusion, "families outside the four the schema accepts", was
removed by #97 rather than by a rewrite: the schema now accepts a `game`
family, an expected diagnostic, a cluster and evidence spans, so `award`,
`game` and `rule_change` rules can be labelled.

## The four team_pair rules

`game_win`, `game_loss`, `game_preview` and `game_prediction` are the four
rules that need a fixture naming an opponent, a score, a venue and a date.
**#97 unblocked them.** The annotation schema gained `opponent`, `score`,
`venue` and `date`, and `corpus.json` now carries one `game_win` with all
four. All four rules are targeted, none is blocked.

The distinction #96 established still holds and is still tested: a rule is
either targeted with a reason or blocked with both a blocker and a reason,
never silently absent.

## Every rule is accounted for

All **41** catalogue rules appear in the profile exactly once: 41 targeted at
a minimum of 2, of which **0 are blocked**. None is unmentioned, and a test
fails if the catalogue and the profile drift apart in either direction.

## Current gap

Measured against the committed corpora:

| Corpus | Articles | Rules unmet | Blocked | Unknown actions |
| --- | --- | --- | --- | --- |
| `corpus.json` | 18 / 96 | 37 | 0 | 0 |
| `scaled-v1.json` | 16 / 96 | 38 | 0 | 0 |

The unmet count rose from 30 to 37 because seven rules moved out of `blocked`
and into `unmet`: a blocked rule was waiting on defined work, an unmet rule is
simply not covered yet. That is a more honest picture, not a worse corpus.
The gap is expected. This ticket defines the target and makes it measurable;
filling it is the generator (#98) and the corpus build (#100). What matters
here is that the number is now a measurement rather than an opinion, and that
`Measure` reports the shortfall instead of failing, so a partial corpus is a
finding rather than an error.

## Checking it

```go
p, _ := scaledcoverage.Load("testdata/corpus/coverage.json")
cfg, _ := catalog.DefaultConfig()
err := p.Validate(cfg)          // profile vs catalogue, offline
rep := p.Measure(corpus)        // corpus vs profile, offline
```

`Validate` never looks at a corpus: a profile that disagrees with the catalogue
is wrong whatever the corpus holds. `Measure` never fails: a missing target is
a finding.