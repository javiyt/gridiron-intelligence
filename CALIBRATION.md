# Calibration report — rules and thresholds (ticket #33)

This document records the measured error analysis and the calibration
decision produced from it. Everything here is reproducible offline from
the shipped corpus and the committed configuration:

```
go run ./cmd/gireval -corpus testdata/corpus/corpus.json -calibrate   # sweep (dev split)
go run ./cmd/gireval -corpus testdata/corpus/corpus.json -split dev   # dev metrics
go run ./cmd/gireval -corpus testdata/corpus/corpus.json -split test  # held-out metrics
```

The sweep and metrics live in `internal/calibrate` and `internal/eval`
(ARCHITECTURE.md B10). Calibration selects configuration only. The **release
thresholds** are a separate decision, recorded in `internal/release/gate.go` and
justified by the measured baseline in §2; the gates are checked offline by
`girelease gate` (RELEASE.md).

## 1. Error analysis method

`eval.Evaluate` enumerates every extraction error with its context —
article, league, annotation family, source format (`Source.Kind`), event
type (action), person and team — and categorizes each as `false_positive`
or `false_negative` under exact matching. Pairwise false positives
(non-same-story pairs decided `duplicate`/`same_story`) and cluster false
merges are listed explicitly by the cluster section. Error categories map
onto pipeline stages:

| Category    | Where it shows up                                            |
|-------------|--------------------------------------------------------------|
| extraction  | `extraction.errors` (FP/FN event list), `extraction.by_action` |
| resolution  | FN (missed gold team) paired with an FP (wrong/extra team) in `extraction.errors` |
| status/date | taxonomy/validation tests (ticket #23); corpus labels cover status; not yet enumerated per-error |
| matching    | `pairwise.overall.fp` (false automatic merges)                |
| clustering  | `cluster.overall.false_merges` / `cluster.overall.missed`     |

## 2. Measured results (shipped corpus, taxonomy 1.6.0)

All-splits baseline (`testdata/eval/baseline.json`):

- Extraction (exact): **21/21 TP, 0 FP, 0 FN** — P/R/F1 = 1.000.
- Extraction by rule family (exact recall): every family — coaching (3), game
  (1), injury_transaction (5), roster_transaction (9), transfer_portal (3) —
  is **1.000**, so a regression in one family is not averaged away (ticket
  #101).
- Pairwise same-story: 5 TP, 0 FP, 0 FN — P/R/F1 = 1.000 (partial pairs
  are never counted as same-story).
- Cluster co-membership: P = 1.000, R = 0.625 — **3 missed matches**, all
  from partial-coverage stories that the conservative complete-link
  grouping deliberately keeps split (B6). Zero false merges.
- Diagnostics (#97): **25 TP, 0 FP, 0 FN** — P/R/F1 = 1.000. Every diagnostic
  the corpus expects is emitted and none the corpus did not expect is.
- Evidence spans (#24): **28 TP, 0 FP, 0 FN** — P/R/F1 = 1.000. Every labelled
  evidence span is produced and none invented.

The zero enumerated extraction errors reflect the corpus being
reconstructed *around* the pipeline's known behavior; §3 records the
systematic failure modes found by hand with the specified edge cases and
pins them as regression fixtures, because a green synthetic corpus is not
evidence of accuracy.

## 3. Systematic failure modes (regression fixtures, ticket33_test.go)

| Fixture | Observed behavior | Category | Status |
|---|---|---|---|
| Ambiguous "Washington" (NCAA) | resolves deterministically to `ncaa.washington_huskies`, never to two teams | resolution | pinned, deterministic |
| Repeated transactions (same person/team, same week) | deduplicated to 1 event | extraction | pinned, no double-count |
| Generic headline ("Dolphins sign receiver John Smith", no body) | **0 events — abstained** | extraction | **known FN, recorded not fixed** |
| Historical mention ("hired … last season") | never a primary current event | status/date | pinned |
| Cross-league nickname (CFL "BC Lions" vs Detroit Lions) | no NFL team ever attributed | resolution | pinned, no cross-league FP |

The generic-headline FN and the historical-mention behavior are the two
honest gaps found. Fixing the headline FN means changing extraction
grammar, which the calibration policy forbids doing without dev-split
evidence that it cannot introduce false merges; it is deferred, not
claimed.

## 4. Calibration sweep (development split only)

`internal/calibrate` sweeps an explicit grid (text threshold × window)
over the dev split with a conservative policy: **any point producing a
pairwise or cluster false automatic merge is rejected**; among accepted
points, cluster F1 wins, then pairwise F1, then smallest deviation from
the base configuration.

Result (dev split, taxonomy 1.6.0):

| Point | TextThreshold | WindowHours | Accepted | Cluster F1 | False merges |
|---|---|---|---|---|---|
| default | 0.45 | 48 | yes | 1.000 | 0 |
| text-0.35 | 0.35 | 48 | yes | 1.000 | 0 |
| text-0.40 | 0.40 | 48 | yes | 1.000 | 0 |
| text-0.50 | 0.50 | 48 | yes | 1.000 | 0 |
| text-0.55 | 0.55 | 48 | yes | 1.000 | 0 |
| window-24h | 0.45 | 24 | yes | 1.000 | 0 |
| window-72h | 0.45 | 72 | yes | 1.000 | 0 |

Every point is accepted and scores identically on the dev split, so the
tie-break keeps the **default configuration (0.45 / 48h) frozen**. No
rule or threshold change is justified by the dev evidence; changing
anything would be a change without measurement, which is exactly what
this process is meant to prevent.

### Before/after

Before = after = default configuration. The calibration outcome is a
*confirmed freeze*, and the deliverable is the reproducible process:
grid, policy, fixtures and report are all re-runnable (`-calibrate`), so
a future corpus or pipeline change produces a fresh decision automatically
(`TestT33CalibrationFreezesDefaultOnDev` fails if the winner is no longer
the default, forcing a conscious re-decision).

## 5. Held-out evaluation (frozen config, test split)

Frozen default on the held-out split: pairwise P = 1.000 (0 false
automatic merges), cluster P = 1.000 with recall < 1 on partial-coverage
stories. **No accuracy claim is made**: the corpus is small and
reconstructed, the missed matches are real, and the generic-headline FN
remains. Held-out numbers are reported by `-split test` and must not be
used for tuning (the split is derived from story ids, ticket #31).

## 6. Unresolved failures and tradeoffs

- Generic headline-only reports are abstained from (recall cost, accepted
  to avoid fabricating events from ambiguous grammar).
- Complete-link grouping keeps partial-coverage stories split (missed
  matches; the conservative direction the issue prioritizes).
- Status/date errors are not yet enumerated per-error in the report; the
  taxonomy and date-resolution test suites cover them today.