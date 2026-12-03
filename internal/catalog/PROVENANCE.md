# Team catalogue provenance

This file documents the sources the embedded team catalogue
(`teams.json`) was verified against, and the documented season each entry
is valid for. The machine-readable record ships as `provenance.json`
(embedded in the build, exposed via `catalog.Provenance()` / the public
`Provenance()`).

## Documented season

**2026** for all verified competitions (verified on **2026-12-03**).

| Competition | Entries | Status |
| --- | --- | --- |
| NFL | 32 | Verified against the ESPN 2026 team roster |
| CFL | 9 | Verified against the 2026 CFL season roster |
| UFL | 8 | Verified against the 2026 UFL season roster |
| NCAA | 19 | Illustrative seed data (ticket #7 scope is NFL/CFL/UFL); carries the 2026 marker for uniform validation |

## Sources

| Source | URL | Used for |
| --- | --- | --- |
| ESPN site API — NFL teams (unofficial, community-documented) | https://site.web.api.espn.com/apis/site/v2/sports/football/nfl/teams | NFL 2026 team set, cities, nicknames, abbreviations |
| ESPN API documentation gist (unofficial) | https://gist.github.com/akeaswaran/b48b02f1c94f873c6655e7129910fc3b | Endpoint shapes for `sports.site.v2` / `sports.core.v2` |
| Wikipedia — 2026 UFL season | https://en.wikipedia.org/wiki/2026_UFL_season | UFL 2026 team set (8 teams), cities, rebrands, non-returning 2025 teams |
| Wikipedia — United Football League (2024–present) | https://en.wikipedia.org/wiki/United_Football_League_(2024%E2%80%93present) | UFL franchise continuity |
| Wikipedia — Houston Gamblers (UFL) | https://en.wikipedia.org/wiki/Houston_Gamblers_(UFL) | Houston Gamblers/Roughnecks name history |
| Wikipedia — 2026 CFL season | https://en.wikipedia.org/wiki/2026_CFL_season | CFL 2026 team set (9 teams) |
| Standard league historical records | — | NFL historical name windows; Edmonton Elks/Eskimos rebrand |

The ESPN endpoints are unofficial but are ESPN's own web data feed (ESPN is
an authoritative NFL data distributor); they are used for the 2026 roster
facts and scoreboard abbreviations only.

## Decisions recorded in the data

- **Abbreviations are metadata, not live aliases.** Short codes such as
  `NO` or `SF` collide with ordinary English words in free text, so
  `abbreviations` are validated by `ValidateConfig` and exposed to
  consumers but are not indexed by the extractor's team resolution.
- **Historical names are validity-window metadata.** They carry
  `from`/`to` seasons and are validated, but they are not live aliases:
  articles about the documented season refer to the current name, and the
  extractor already downgrades clauses with historical markers
  (decision A4).
- **UFL 2026 rebrands.** `Arlington Renegades` (2024–2025) is recorded as a
  historical name of `ufl.dallas_renegades`; `Houston Roughnecks`
  (2024–2025) is recorded as a historical name of
  `ufl.houston_gamblers`.
- **UFL non-returning 2025 teams** (Memphis Showboats, Michigan Panthers,
  San Antonio Brahmas) are intentionally absent from the 2026 catalogue.
- **Cross-competition alias collisions** (e.g. "Lions" in NFL, CFL and
  NCAA; "Los Angeles" for two NFL franchises) are expected: the extractor
  resolves aliases scoped to the article's declared competition, and
  unresolvable spans resolve to nothing rather than guessing.
  `validation.AmbiguousAliases` reports same-competition collisions for
  audit (see `PROVENANCE` tests).
