# Fixture provenance

## `dolphins-ir.json`

Reconstructed test fixture. It reproduces the *facts* of two real Miami
Dolphins stories (a third-party report and the team's own announcement)
about wide receiver Malik Washington and safety Ronnie Harrison Jr. being
placed on injured reserve, using reconstructed text that is **not** a copy
or a live scrape of the original articles. Fields such as `source` and
`published_at` are representative values chosen so the two articles fall
inside the default 48-hour matching window. Article `a` additionally carries
three unrelated person mentions (ticket #16): planned starter Malik Willis,
attributed source Adam Schefter ("Reporter Adam Schefter reports ...") and
background mention JuJu Brents — none of them may be extracted as affected
players or yield any event.

Expected regression output:

- `extract`: article `a` yields two primary events (IR placement for
  Malik Washington, IR placement for Ronnie Harrison Jr.); article `b`
  yields the same two events. The unrelated mentions in article `a`
  (Malik Willis, JuJu Brents, Adam Schefter; game expectation and
  attribution/background sentences) are extracted as no events — the
  regression asserts the exact participant set.
- `match`: `same_story` with two matching event pairs, `overlap` = 1 and
  `jaccard` = 1. The golden output is `dolphins-ir-result.json`.
- `cluster`: both articles form a single cluster `[a, b]`.

## `ambiguity.json`

Synthetic single-article fixtures pinning the competition-aware team
resolution contract (ticket #9). Every article is a team-first rule span
with a synthetic name; the only real-world fact pattern reused is the
Commanders/Malik Washington person-vs-team case.

| id                          | purpose                                                                                  |
| --------------------------- | ---------------------------------------------------------------------------------------- |
| lions-nfl                   | Bare `Lions` alias in an NFL article resolves to the Detroit Lions.                        |
| lions-cfl, lions-cfl-bare   | Qualified `BC Lions` and bare `Lions` in a CFL article resolve to the BC Lions.            |
| lions-ncaa-ambiguous        | Bare `Lions` in an NCAA article is ambiguous (four NCAA Lions teams): no event, no team.   |
| tigers-ncaa-ambiguous       | Bare `Tigers` in an NCAA article is ambiguous (ten NCAA Tigers teams): no event, no team.  |
| tigers-ncaa-qualified       | Qualified `LSU Tigers` resolves to the LSU Tigers inside the ambiguous alias set.          |
| eagles-nfl                  | Bare `Eagles` in an NFL article resolves to the Philadelphia Eagles.                       |
| eagles-ncaa-ambiguous       | Bare `Eagles` in an NCAA article is ambiguous (six NCAA Eagles teams): no event, no team.  |
| miami-nfl                   | Bare `Miami` alias in an NFL article resolves to the Miami Dolphins.                       |
| miami-ncaa                  | Bare `Miami` alias in an NCAA article resolves to the Miami Hurricanes (not Miami (OH)).   |
| washington-nfl              | Bare `Washington` alias in an NFL article resolves to the Washington Commanders.           |
| washington-ncaa             | Bare `Washington` alias in an NCAA article resolves to the Washington Huskies.             |
| washington-player-nfl       | Malik Washington is extracted as the event person; the team resolves from context, never from the surname. |
| cross-league-explicit-ncaa  | Fully-qualified `Miami Dolphins` reference inside an NCAA article resolves cross-league; the event keeps the article competition (NCAA) while carrying the team's competition (NFL). |

The expected resolution output is asserted in `ambiguity_test.go`.

## `dates-ticket23.json`

Synthetic single-action NFL fixtures pinning the per-event date model
(ticket #23): every article names the Miami Dolphins with one dated or
date-bearing roster move; all names and dates are synthetic. The fixture
picks publication instants that exercise the DST fall-back day, a UTC
instant that is already the next day in the supplied zone, a year-boundary
week scope, a conflicting consumer `event_date` against the in-text date,
two dated coordinated actions in one article, a `last season` scope and the
UTC fallback when no `timezone` is supplied.

Expected resolution output is asserted in `ticket23_test.go`
(`TestDateAC15FixtureDeterminismAndExpectedValues`); the fixture has no
golden JSON file.

## `ticket25.json`

Synthetic single-action fixtures constructed for issue #25 (versioned event
fingerprints): rephrased IR placements with the same and different verified
dates, the opposite activation action, three game results (two dated, one
undated abstention) between the same teams, cross-league perspectives of one
NFL draft selection (NCAA vs NFL article), and same-text Lions signings with
different canonical team ids (NFL vs CFL). Every name and date is synthetic.

Expected fingerprint output is pinned in
`testdata/golden/ticket25-fingerprints.json` (map of article id + action [+ person]
→ versioned SHA-256 hex under `gpfp:1`, or `null` for the undated-game
abstention) and asserted in `ticket25_test.go`.

## `batch.json`

Synthetic multi-article batch built from the same fact pattern as
`dolphins-ir.json` plus synthetic edge cases:

| id  | purpose                                                                 |
| --- | ----------------------------------------------------------------------- |
| a, b| Reconstructed Dolphins IR pair; expected `same_story` and one cluster.   |
| c   | NCAA transfer-portal story; must stay a separate cluster (different competition). |
| d   | NFL game result without a verified event date; abstains — no structured event is extracted (game results require a game date or a game id, ticket #21). |
| e   | Partial overlap with `a` (subset of its IR events); expected `related`, never merged into the `a`/`b` cluster. |

The golden outputs in `testdata/golden/` were generated from this engine on
this fixture and guard the regression baseline; see `BASELINE.md`.

## `golden/batch-extract.json` re-emitted for ticket #24

`batch-extract.json` was re-emitted by the ticket #24 change (evidence spans
and missing-essentials warnings). The re-emission is a faithful
re-generation on the same fixture: every event's content (keys, persons,
dates, statuses, teams, primaries) is byte-identical to the pre-ticket-#24
golden; the only additions are the `start`/`end` byte offsets on evidence
entries (byte offsets into the matched clause; explicit `0`/`0` for
untracked spans, the same convention as `person.start`/`person.end`) and
`warnings` entries reporting emitted events with no resolved date (the
undated IR and transfer-portal events). No event content was edited by
hand.
