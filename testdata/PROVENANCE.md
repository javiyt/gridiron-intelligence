# Fixture provenance

## `dolphins-ir.json`

Reconstructed test fixture. It reproduces the *facts* of two real Miami
Dolphins stories (a third-party report and the team's own announcement)
about wide receiver Malik Washington and safety Ronnie Harrison Jr. being
placed on injured reserve, using reconstructed text that is **not** a copy
or a live scrape of the original articles. Fields such as `source` and
`published_at` are representative values chosen so the two articles fall
inside the default 48-hour matching window.

Expected regression output:

- `extract`: article `a` yields two primary events (IR placement for
  Malik Washington, IR placement for Ronnie Harrison Jr.); article `b`
  yields the same two events. Article `a` also mentions a game expectation
  that no rule extracts as a structured event.
- `match`: `same_story` with two matching event pairs, `overlap` = 1 and
  `jaccard` = 1. The golden output is `dolphins-ir-result.json`.
- `cluster`: both articles form a single cluster `[a, b]`.

## `batch.json`

Synthetic multi-article batch built from the same fact pattern as
`dolphins-ir.json` plus synthetic edge cases:

| id  | purpose                                                                 |
| --- | ----------------------------------------------------------------------- |
| a, b| Reconstructed Dolphins IR pair; expected `same_story` and one cluster.   |
| c   | NCAA transfer-portal story; must stay a separate cluster (different competition). |
| d   | NFL game result without a verified event date; must stay separate (game events require dates). |
| e   | Partial overlap with `a` (subset of its IR events); expected `related`, never merged into the `a`/`b` cluster. |

The golden outputs in `testdata/golden/` were generated from this engine on
this fixture and guard the regression baseline; see `BASELINE.md`.
