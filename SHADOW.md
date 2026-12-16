# Shadow-mode integration reference and rollout plan

This document is the plan for a consumer that wants to replace the clustering it
publishes today with `gridiron-intelligence`, without betting its publication
path on the swap. It describes the adapter boundary, the side-by-side
comparison, the metrics that decide a cutover, the review process while the two
run in parallel, and what rollback looks like.

The reference implementation is a Go test file, not a document:
[`huddlescope41_test.go`](huddlescope41_test.go). The comparison itself is a
library feature — `internal/shadow`, re-exported on the public API — so a
consumer can run it from production code rather than reimplementing it.

**Nothing here claims a production cutover.** This is the instrument for
deciding one. No consumer is running this in production, and the shipped
criteria are a starting bar to be re-calibrated against real traffic, not a
promise that any particular consumer is ready.

---

## 1. What stays in the consumer's repository

The library is a pure computation. Everything that touches infrastructure stays
outside it, and the split is enforced rather than asserted:

| Concern | Owner | Why |
|---|---|---|
| Fetching feeds (RSS, Atom, webhooks) | Consumer | Network policy, retry and rate limits are the consumer's operational facts |
| Cleaning HTML into text | Consumer | Markup dialects are the consumer's problem; the API takes clean text |
| Storing articles and clusters (Turso, SQLite, anything) | Consumer | Persistence is I/O; the runtime core performs none |
| Rendering and publishing (Hugo, templates, sitemaps) | Consumer | Presentation is not the library's business |
| Deciding whether to switch over | Consumer | The library supplies evidence, never authority |
| League, article IDs, URLs, timestamps, text | **Consumer, supplied** | Competition is mandatory context the library never infers |
| Extract, match, group, reconcile, compare | **Library** | Deterministic, offline, dependency-free |

`TestT41ReferenceNeedsNoConsumerInfrastructure` and
`TestT41PublicAPIHasNoConsumerDependencies` in
[`huddlescope41_test.go`](huddlescope41_test.go) pin this mechanically: the
reference imports nothing outside the standard library and the public package,
and `go.mod` carries no third-party requirement at all. A consumer-shaped
dependency arriving through the back door fails those tests.

## 2. The adapter

The integration surface is one function: the consumer's record on one side, the
public API on the other. Everything else in the reference is ordinary library
use.

```go
type Record struct {
    ID          string
    Competition string    // league slug exactly as the consumer stores it
    Source      string
    URL         string
    Title       string
    Text        string    // clean text: markup stripped, entities resolved
    Summary     string
    PublishedAt time.Time
    UpdatedAt   time.Time // the consumer's own field; the API has no home for it
    EventDate   string    // verified YYYY-MM-DD, empty when not verified
    Timezone    string
}
```

The mapping rules, all of them pinned by tests:

- **League** is normalised to the library's vocabulary and *refused* when absent
  or unknown. The library never guesses a league, so the adapter never guesses
  one either.
- **Publication time** is mandatory. Every window, ordering and pairing rule
  depends on it, and an article without one is rejected
  (`gi.ErrMissingPublishedAt`).
- **The consumer's update time is not the publication time.** They are
  different facts and the API keeps only the one it needs. An adapter that
  smuggles `UpdatedAt` in as `PublishedAt` silently changes every window.
- **An unverified event date stays empty.** The publication date is not a
  substitute. With no verified date the engine emits
  `CodeMissingEventDate` and the event has no stable fingerprint — which is the
  report saying something true rather than the adapter inventing a fact.
- **A malformed event date is refused**, not dropped: silently discarding it
  would read as "no date verified", which is a different claim.

Run the batch through `gi.ValidateArticles` first, then extract. Nothing is
processed unless all of it is valid, so a bad record cannot half-populate a
story.

## 3. Running the two side by side

A consumer in shadow mode computes both groupings and publishes only the
incumbent's. The candidate is recorded, never shown.

```go
incumbent := gi.NewShadowGrouping("huddlescope-current", ids, currentClusterOf)
candidate := gi.NewShadowGrouping("gridiron-intelligence", ids, clustersOf(engine.Group(features)))

report, err := gi.CompareShadow(gi.DefaultShadowConfig(), incumbent, candidate)
verdict := gi.DefaultShadowCriteria().Evaluate(report)
```

Three properties make this safe to run in production:

- **It is a pure function.** Same two groupings, same report, every time. No
  clock, no random source, no I/O.
- **The dispute order is derived from sorted article ids**, never from map
  iteration, so a repeated run is byte-identical and a stored report can be
  diffed.
- **It stores nothing.** Where the report goes — a table, a log line, a file, a
  pull request — is the consumer's decision.

The article set is the **union** of both groupings. An article the incumbent
clustered and the candidate silently dropped is therefore a dispute rather than
an invisible omission, which is the failure mode a naive comparison misses.

## 4. The metrics

`ShadowReport` carries exact counts. The cells of the comparison treat the
incumbent as the *reference*, not as ground truth:

| Cell | Meaning | Risk if the candidate is right and the incumbent wrong |
|---|---|---|
| `Agreement.Merging` | a pair both implementations placed together | — |
| `ExtraMerges` | candidate merged, incumbent kept apart | **false-merge risk** |
| `MissedMerges` | incumbent merged, candidate kept apart | **recall risk** |
| `Agreement.Apart` | both kept apart | — |

Every cell sums to `Agreement.Pairs`, which is the number of article pairs
compared. `Agreement.Rate` is `Merging / Pairs` and is **nil when there are no
pairs** — an empty corpus produces no ratio rather than a fabricated one.

`Ratios()` derives precision, recall and F1 from those cells, with the same
nil-for-undefined rule. The incumbent is a reference, so this answers *"how far
apart are the two implementations?"*, never *"which one is correct?"*. A
gold-labelled corpus answers the second question, and that is what
`internal/eval` and the release gate in [RELEASE.md](RELEASE.md) are for.

Those invariants are not just documented — they are fuzzed.
`FuzzShadowCompare` and `FuzzShadowTruncation` in
[`internal/shadow/fuzz41_test.go`](internal/shadow/fuzz41_test.go) feed
arbitrary groupings and require the cells to sum to the pair count, the rate to
stay in [0,1] or be absent, the listing to stay within its ceiling and agree
with the counts, the verdict to be derived rather than a second opinion, and the
report to be reproducible. The bounded sweep runs in CI.

**The two directions are not equally dangerous**, and the whole design turns on
that:

- A **missed merge** leaves two stories apart where the incumbent had them
  together. It is visible, a reader sees two articles instead of one, and a
  person can fix it by hand.
- An **extra merge** fuses two stories the consumer was showing separately.
  Readers see one article where there were two, the underlying articles may
  disappear from a listing, and the mistake propagates into whatever downstream
  consumes the published cluster.

So the shipped bar is deliberately asymmetric.

## 5. Cutover criteria

`gi.DefaultShadowCriteria()` is the shipped starting point:

| Bar | Value | Reason |
|---|---|---|
| `AgreementMinimum` | 0.99 | Fewer than 1% of pairs may disagree. A lower rate means the two implementations are answering different questions. |
| `ExtraMergeMaximum` | **0** | Not one fusion of two stories. This is the failure a reader notices and the one that is hardest to undo. |
| `MissedMergeMaximum` | 4 | A small number of splits is tolerable and recoverable by hand. |
| `ReviewLimitIsMet` | true | The dispute listing must not be truncated: every disagreement must have been looked at. |

`Criteria.Evaluate` returns **every** breach it finds, sorted, rather than
stopping at the first — a review needs the whole picture in one pass. A
`Verdict` with `CutOver: true` and no reasons is a bug; a `Verdict` with
`CutOver: false` always names what failed.

These are a starting bar, calibrated on the shapes the test corpus exercises.
`TestT41BarToleratesMissedMergesButNotFusions` pins the asymmetry over 120
articles (7,140 pairs): one missed merge passes, five do not, and a single
fusion does not. The numbers are meant to be re-set from real traffic before
anyone acts on them.

**The agreement floor also bounds how small a corpus can decide anything.** One
missed merge out of one pair is an agreement rate of zero, so a two-article
sample can never open the switch however tolerant the ceilings are. That is
correct: a rate over a handful of articles does not mean anything.

## 6. Review process

Shadow mode produces a queue, not an answer.

1. **Run the comparison on a fixed corpus.** Record the `CorpusVersion` in the
   report so a stored comparison can be tied to the articles it measured.
2. **Store the report** as JSON. It is a value; `ShadowReport` round-trips
   through `encoding/json` including the version header, both implementation
   names and every dispute.
3. **Work the dispute list, kind by kind.** Each `ShadowDispute` names both
   articles, the cluster each implementation placed them in, and a stable `Key()`
   so the same disagreement across two runs is recognisably the same dispute.
4. **Sort by consequence, not by count.** Extra merges first — they are the
   fusions. Then missed merges.
5. **Decide each dispute on the articles**, not on the report. The report says
   two implementations disagree; only a reading of the two articles says which
   is right.
6. **Feed recurring mistakes back as configuration or catalogue changes**, never
   as a special case in the comparison. If the same pair disputes every run,
   that is a signal about the extractor or the taxonomy, and the fix belongs
   there.

The listing is bounded by `ShadowConfig.ReviewLimit` (default 128). When the
ceiling is hit, `Report.Truncated` says how many disputes were dropped and the
**counts stay exact** — a truncated listing never understates the disagreement.
`ReviewLimitIsMet` in the criteria turns that into a decision: a cutover on a
truncated review queue is refused.

## 7. Rollback

Rollback is a property of the consumer's deployment, not of this library, and
the library makes it cheap rather than performing it:

- **The candidate is never published in shadow mode.** There is nothing to roll
  back because nothing changed for a reader.
- **The switch is the consumer's.** `Verdict.CutOver` is a recommendation
  derived from measured numbers. A consumer may ignore it in either direction,
  but ignoring a `false` is the only choice that is safe.
- **Keep the incumbent reachable.** Because the comparison is a pure function of
  two groupings, re-running the incumbent path reproduces the published output
  exactly. Reverting is re-enabling the old path, not repairing damage.
- **Re-open the comparison after any rollback.** A cutover that was rolled back
  should produce a dispute list explaining why, which is the input to the next
  attempt.

## 8. The named cases

The three cases the ticket asks for are runnable tests, run against the
committed corpus in `testdata/batch.json` so the expectations are the library's
real behaviour rather than a fixture written to agree with them.

| Case | Test | Expected |
|---|---|---|
| The Dolphins roster-move pair is the same story | `TestT41RosterMovePairIsTheSameStory` | `gi.SameStory`, one cluster of two articles, a `CodeClusterMerged` diagnostic naming both members |
| Partial coverage is related, never merged | `TestT41PartialCoverageIsRelatedNotMerged` | `gi.Related`, **two** clusters, a `CodePartialRelationship` diagnostic |
| The existing grouping differs and is logged for review | `TestT41ShadowModeLogsADifferingGroupingForReview` | Disputes in both directions against a day-bucketed incumbent, every dispute reviewable, the switch closed |

The second case is worth spelling out, because "related" is the decision most
easily mistaken for a merge. An article reporting one of two moves shares an
event with the article reporting both, so the pair is `gi.Related` — and
**relatedness is never a merge**. Complete-link clustering keeps the two stories
apart and records the partial relationship for a reviewer instead.

`TestT41ShadowComparisonIsDeterministic` additionally reverses the whole corpus
and re-runs the candidate path, requiring a byte-identical report.

## 9. What this reference does not do

- It does not fetch, clean, store or publish anything.
- It does not include HuddleScope's schema, feed list, templates or deployment.
- It does not measure throughput. Cost and latency belong in
  [BENCH.md](BENCH.md), measured on real hardware.
- It does not claim a consumer is ready to cut over. It provides the instrument
  and a starting bar.

Ticket #42 covers validating reuse with a *different* consumer, which is the
real test of whether the adapter boundary generalises.