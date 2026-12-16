# Team catalogue provenance

This file documents the sources the embedded team catalogue
(`internal/catalog/*.json`) was verified against, and the documented season
each entry is valid for. The machine-readable record ships as
`provenance.json` (embedded in the build, exposed via
`catalog.Provenance()` / the public `CatalogProvenance()`).

## Documented season

**2026** for all competitions (verified on **2026-12-16**).

| Competition | Entries | Status |
| --- | --- | --- |
| NFL | 32 | Verified against the ESPN 2026 team roster |
| CFL | 9 | Verified against the 2026 CFL season roster |
| UFL | 8 | Verified against the 2026 UFL season roster |
| NCAA FBS | 138 | Verified against the official NCAA.com 2026 FBS standings |
| NCAA FCS | 127 | Verified against the official NCAA.com 2026 FCS standings |

## File layout

One embedded JSON file per league and per NCAA conference/subdivision:

- `nfl.json` (32), `cfl.json` (9), `ufl.json` (8)
- `ncaa_fbs_<conference>.json` — 12 FBS files (11 conferences + Independents)
- `ncaa_fcs_<conference>.json` — 13 FCS files (13 conferences + Independents)
- `rules.json`, `provenance.json`
- `snapshots/fbs.html`, `snapshots/fcs.html` — the exact official standings
  HTML the NCAA team files were generated from (generator inputs)

The loader merges the files in a deterministic order (pro leagues first,
then FBS conferences sorted, then FCS conferences sorted).

## Sources

| Source | URL | Used for |
| --- | --- | --- |
| NCAA.com — 2026 FBS Football Standings (official) | https://www.ncaa.com/standings/football/fbs | Authoritative FBS 2026 team set (138 programs) and primary conference per program |
| NCAA.com — 2026 FCS Football Standings (official) | https://www.ncaa.com/standings/football/fcs | Authoritative FCS 2026 team set (127 programs) and primary conference per program |
| ESPN site API — college football teams (unofficial, community-documented) | https://site.web.api.espn.com/apis/site/v2/sports/football/college-football/teams?limit=1000 | NCAA metadata enrichment: institution names, cities, nicknames, abbreviations |
| ESPN site API — NFL teams (unofficial, community-documented) | https://site.web.api.espn.com/apis/site/v2/sports/football/nfl/teams | NFL 2026 team set, cities, nicknames, abbreviations |
| Wikipedia — 2026 UFL season | https://en.wikipedia.org/wiki/2026_UFL_season | UFL 2026 team set (8 teams), cities, rebrands, non-returning 2025 teams |
| Wikipedia — 2026 CFL season | https://en.wikipedia.org/wiki/2026_CFL_season | CFL 2026 team set (9 teams) |
| Wikipedia — Incarnate Word Cardinals football | https://en.wikipedia.org/wiki/Incarnate_Word_Cardinals_football | UIW metadata: University of the Incarnate Word Cardinals, San Antonio, Southland (not in the ESPN endpoint). Replaces the earlier Texas A&M International University citation, which named the wrong program |
| Southeastern Louisiana Athletics — Southeastern Louisiana at East Texas A&M | https://slusports.com/news/2026-10-29/football-men-southeastern-louisiana-at-east-texas-a-m/ | Southeastern Louisiana's team is the Lions (Hammond, Louisiana); the 2026 Southland fixtures against East Texas A&M and UIW |
| Wikipedia — North Dakota Fighting Hawks football | https://en.wikipedia.org/wiki/North_Dakota_Fighting_Hawks_football | North Dakota is in Grand Forks, not Fargo |
| Wikipedia — Indiana State Sycamores football | https://en.wikipedia.org/wiki/Indiana_State_Sycamores_football | Indiana State is in Terre Haute, not South Bend |
| Wikipedia — Western Carolina Catamounts football | https://en.wikipedia.org/wiki/Western_Carolina_Catamounts_football | Western Carolina is in Cullowhee, not Cullman |
| Wikipedia — University of Texas Rio Grande Valley | https://en.wikipedia.org/wiki/University_of_Texas_Rio_Grande_Valley | UTRGV Vaqueros metadata (not in the ESPN endpoint) |
| Standard league historical records | — | NFL historical name windows; Edmonton Elks/Eskimos rebrand; Houston Roughnecks/Gamblers windows |

The ESPN endpoints are unofficial but are ESPN's own web data feed (ESPN is
an authoritative sports data distributor); they are used for the 2026 roster
facts and scoreboard abbreviations only. The official NCAA.com standings
pages are authoritative for the NCAA team set and conference membership.

## Generation

The team files are produced by the deterministic tool `cmd/gencatalog`:

1. `internal/cataloggen/parse.go` parses the official NCAA standings HTML
   (the committed `snapshots/*.html` are the exact generator inputs).
2. `internal/cataloggen/enrichment.go` holds the verified metadata table
   (school, city, nickname, abbreviation, aliases) for every 2026 standings
   team; `pro.go` holds the verified professional rosters.
3. `internal/cataloggen/generate.go` merges the parsed standings with the
   metadata, validates the result (roster counts, missing metadata,
   duplicate ids, unused metadata entries) and writes the JSON files with a
   stable serialization.

Identical inputs produce byte-identical output; regenerating the tool with
the same snapshots leaves every committed file unchanged. The test
`internal/catalog.TestGeneratorDeterminism` re-runs the generator against the
embedded snapshots and fails if any committed team file does not match the
tool output.

Run with `go run ./cmd/gencatalog` (from committed snapshots) or
`go run ./cmd/gencatalog -live` (fetch the current official standings,
refresh the snapshots, regenerate).

## Decisions recorded in the data

- **NCAA field convention.** `school` is the institution/program name,
  `city` is the geographic city, and `name` is `school + " " + nickname`.
  Professional teams have no `school` and `name` is `city + " " + nickname`.
- **Division is NCAA-only.** NCAA teams carry `division` = `FBS` or `FCS`;
  professional teams have an empty division and no conference (the earlier
  placeholder `"conference": "NFL Power"`, `"division": "FBS"` values on
  professional entries are removed).
- **Primary conference only.** Each NCAA team records its single primary
  conference for the documented season, exactly as grouped by the official
  standings page (Independents are their own group).
- **Abbreviations are metadata, not live aliases.** Short codes such as
  `NO` or `SF` collide with ordinary English words in free text, so
  `abbreviations` are validated by `ValidateConfig` and exposed to
  consumers as metadata, but are not indexed as matchable aliases.
- **Historical names carry validity windows.** Long-standing historical name
  changes on the professional franchises (Raiders, Rams, Chargers,
  Commanders, Patriots, Colts, Titans; Edmonton Elks/Eskimos; Houston
  Gamblers/Roughnecks) are recorded in `historical_names` with `from`/`to`
  season years; NCAA entries focus on current names.
- **Ambiguous nicknames resolve to nothing.** A bare nickname shared by
  multiple programs in one competition (e.g. `Tigers` across the NCAA) is
  reported by `AmbiguousAliases` and resolves to nothing in that competition
  by design; cross-competition collisions (e.g. `Lions` in NFL, CFL and NCAA)
  are resolved by the article's declared competition.

## Metadata corrections (ticket #64)

Five 2026 FCS entries shipped with wrong metadata. All five were fixed in
`internal/cataloggen/enrichment.go` — the source of truth — and the team files
were regenerated with `go run ./cmd/gencatalog`. **The committed JSON is never
edited by hand:** `TestGeneratorDeterminism` re-runs the generator against the
embedded snapshots and fails if a hand-edited team file drifts from the tool
output.

| Program | Was | Now |
| --- | --- | --- |
| UIW | Texas A&M International Dustdevils, Laredo | Incarnate Word Cardinals, San Antonio |
| Southeastern Louisiana | Fires | Lions, Hammond |
| North Dakota | Fargo | Grand Forks |
| Indiana State | South Bend | Terre Haute |
| Western Carolina | Cullman | Cullowhee |

The UIW entry was not a misspelled program: it named a *different* university
(Texas A&M International of Laredo), which is not in the 2026 FCS standings at
all. The other four were metadata errors on the right program.

### Two ids changed; three did not

`id` is derived from `school + " " + nickname`, so a corrected identity
necessarily changes the id:

- `ncaa.texas_a_m_international_dustdevils` → `ncaa.incarnate_word_cardinals`
- `ncaa.southeastern_louisiana_fires` → `ncaa.southeastern_louisiana_lions`

The three city-only corrections change no id:
`ncaa.north_dakota_fighting_hawks`, `ncaa.indiana_state_sycamores` and
`ncaa.western_carolina_catamounts` keep their ids, because the program and
nickname were already right.

**Migration.** No released release artifact, test corpus, golden fixture or
persisted record in this repository references either replaced id, so no stored
record needs rewriting — the correction is data, not a schema move. A consumer
that hard-codes one of the old ids will see it fail to resolve and must adopt
the replacement; the two id changes are recorded here and in
`provenance.json` so that check is a documentation lookup rather than a guess.

### Aliases

Aliases introduced by the wrong identities are removed, not carried over:
`Texas A&M International`, `Dustdevils` and `Fires` are no longer indexed
anywhere in the NCAA catalogue. `UIW` stays indexed, because it is the real
short form of the University of the Incarnate Word and a consumer writing
`UIW` must resolve to the Cardinals.

Correcting the nickname creates one new real collision: `Lions` now names two
Southland programs, Southeastern Louisiana and East Texas A&M. A bare
`Lions` scoped to the Southland therefore resolves to **nothing**, exactly as a
bare `Tigers` does, and `AmbiguousAliases` reports it. Only the full names
resolve, each to a distinct team. That is the intended outcome: a wrong but
deterministic guess about which Lions a consumer meant is worse than an honest
ambiguity diagnostic.
