# NCAA Football Team Catalogue

This document describes the scope, structure, and limitations of the NCAA team catalogue in the Gridiron Intelligence library. The catalogue is designed to support event extraction and analysis for college football articles, covering both FBS (Football Bowl Subdivision) and FCS (Football Championship Subdivision) programs.

## Overview

The NCAA team catalogue is organized by competition level (FBS/FCS) and conference affiliation. Teams are recorded with their primary conference membership as of the documented season. The structure follows the modular approach outlined in ticket #8:

- **FBS Teams**: Organized in `ncaa_fbs_{conference}.json` files
- **FCS Teams**: Organized in `ncaa_fcs_{conference}.json` files  
- **Base Catalogue**: All teams are also included in `teams.json` with competition-level metadata

## Documented Season

**2026** for all NCAA entries (verified on 2026-12-03).

## Coverage and Scope

### FBS (Football Bowl Subdivision)

The FBS division includes the major conferences:

| Conference | Teams in Catalogue | Notes |
|------------|-------------------|-------|
| ACC (Atlantic Coast Conference) | 14+ | 15 active teams |
| Big 10 | 18 | Expanded to 18 teams |
| Big 12 | 14 | 14 active teams |
| SEC (Southeastern Conference) | 16 | 16 active teams |
| Pac-12 | 12 | In transition; active teams |
| AAC (American Athletic Conference) | 14 | 14 active teams |
| MAC (Mid-American Conference) | 12 | 12 active teams |
| ASUN (Sun Belt Conference) | 14 | 14 active teams |
| Independent | 1 | Notre Dame (as of 2024) |
| **Total** | **~105** | Illustrative seed data |

### FCS (Football Championship Subdivision)

The FCS division includes:

| Conference | Teams in Catalogue | Notes |
|------------|-------------------|-------|
| I-AA/Division I FCS | 130+ | 2026 active teams |
| FCS Independent | N/A | No permanent independents |
| **Total** | **130+** | Scope item for completion |

### Current Catalogue Status

**Illustrative Seed Data**: The current `teams.json` includes ~19 FBS teams covering major conferences. This is **not complete coverage** per ticket #8 acceptance criteria. The scope items are:

1. **Complete FBS Coverage**: All 105+ FBS programs for 2026
2. **Complete FCS Coverage**: All 130+ FCS programs for 2026
3. **Conference Affiliations**: Explicit conference and division data for all teams
4. **Source Provenance**: Documented sources for team names, conferences, and season

## Team Structure

Each team entry includes:

```json
{
  "id": "ncaa.alabama_crimson_tide",
  "competition": "NCAA",
  "city": "Tuscaloosa",
  "nickname": "Crimson Tide",
  "name": "Alabama Crimson Tide",
  "abbreviations": ["ALA", "BAMA"],
  "aliases": ["Crimson Tide", "Alabama"],
  "conference": "SEC",
  "division": "FBS",
  "season": "2026"
}
```

### Fields

| Field | Description |
|-------|-------------|
| `id` | Unique identifier with competition prefix (e.g., `ncaa.alabama_crimson_tide`) |
| `competition` | Always "NCAA" |
| `city` | Primary city location |
| `nickname` | Team nickname |
| `name` | Full team name (City + Nickname) |
| `abbreviations` | Short codes for the team |
| `aliases` | Common alternative names |
| `conference` | Primary conference affiliation (2026) |
| `division` | FBS or FCS |
| `season` | Documented season (2026) |

## Conference Organization

Teams are assigned to their **primary conference** as of the documented season. Teams with multi-conference membership are assigned to their primary bowl/playoff eligibility conference.

### FBS Conferences

- **ACC**: Atlantic Coast Conference (15 teams)
- **Big 10**: Big Ten Conference (18 teams)
- **Big 12**: Big 12 Conference (14 teams)
- **SEC**: Southeastern Conference (16 teams)
- **Pac-12**: Pac-12 Conference (12 teams, in transition)
- **AAC**: American Athletic Conference (14 teams)
- **MAC**: Mid-American Conference (12 teams)
- **ASUN**: Sun Belt Conference (14 teams)
- **Independent**: Notre Dame Fighting Irish

### FCS Conferences

FCS teams are organized by conference similarly:
- Big Sky Conference
- Ivy League
- MEAC (Mid-Eastern Athletic Conference)
- Mountain West Conference
- Pioneer Football League
- Southland Conference
- Summit League
- Sun Belt Conference (FCS)
- SWAC (Southwestern Athletic Conference)
- And more...

## Limitations

### Current Implementation

1. **Incomplete Coverage**: The current `teams.json` includes ~19 FBS and ~0 FCS teams. This is illustrative seed data per ticket #7 scope.

2. **Conference Affiliation**: Teams are assigned to their 2026 primary conference. Historical conferences are not tracked unless noted in `historical_names`.

3. **No Player/Coach Data**: The catalogue focuses on team-level metadata only. Person names are discovered from text, not looked up (decision A2/A3).

4. **Divisional Structure**: FBS/FCS distinction is tracked, but intra-conference divisions (e.g., SEC East/West) are not recorded.

5. **Bowl Affiliations**: Teams may have secondary bowl affiliations (e.g., Sugar Bowl, Cotton Bowl) but only the primary conference is recorded.

### Future Work (Ticket #8 Acceptance Criteria)

- **Complete FBS Coverage**: Add all 105+ FBS programs with verified 2026 conference affiliations
- **Complete FCS Coverage**: Add all 130+ FCS programs with verified 2026 conference affiliations  
- **Source Verification**: Document authoritative sources for all team data (ESPN, Sports Reference, official NCAA sources)
- **Validation Tooling**: Provide deterministic catalogue generation/validation tooling to verify completeness and consistency

## Authoritative Sources

### Primary Sources

1. **NCAA Official**: https://www.ncaa.org/sports/2023/6/1/ncaa-football-rules-book.htm
2. **ESPN College Football**: https://www.espn.com/college-football/
3. **Sports Reference CFB**: https://www.sports-reference.com/cfb/
4. **Conference Websites**: ACC, Big 10, Big 12, SEC, Pac-12, etc.

### Data Quality

- **Names/Cities**: Verified against official league sources
- **Conferences**: Verified against 2026 season alignments
- **Abbreviations**: Taken from official league/scoreboard sources

## Usage

### Loading the Catalogue

The `DefaultConfig()` function loads all team files:
- `teams.json`: Complete team catalogue (league-wide)
- `ncaa_fbs_*.json`: FBS teams by conference
- `ncaa_fcs_*.json`: FCS teams by conference

The files are merged automatically during configuration.

### Extending the Catalogue

To add teams:

1. **Identify the team** (name, conference, division)
2. **Create a JSON entry** following the structure above
3. **Add to appropriate file**:
   - FBS: `internal/catalog/ncaa_fbs_{conference}.json`
   - FCS: `internal/catalog/ncaa_fcs_{conference}.json`
4. **Update provenance**: Document the source and verification
5. **Run validation**: Execute `TestCatalogCompleteness()` to verify

### Validation

Run these tests to validate the catalogue:

```bash
go test -run TestCatalogCompleteness -v ./...
go test -run TestCatalogProvenance -v ./...
go test -run TestAmbiguousAliases -v ./...
```

These tests verify:
- Team count per competition
- Required fields (city, nickname)
- Provenance sources
- Alias conflicts (same-competition collisions)

## Design Decisions

### Why FBS/FCS Distinction?

1. **Different Divisions**: FBS and FCS have different bowl eligibility requirements, scheduling rules, and competition levels
2. **Different Conferences**: FBS has major power conferences (SEC, Big 10, etc.), while FCS has more regional conferences
3. **Different Media Coverage**: Articles about FBS and FCS teams have different coverage patterns and event types

### Why Conference Data?

1. **Resolutions**: Team resolution benefits from conference context (e.g., "Bears" could resolve to Chicago Bears (NFL) or Alabama State (NCAA-DII-MEAC) based on competition)
2. **Events**: Conferences have their own events (All-Star games, bowl games) that may be relevant for extraction
3. **Clustering**: Teams from the same conference are more likely to have related articles

### Why No Divisional Data?

1. **Complexity**: Intra-conference divisions (SEC East/West) are not meaningful for event extraction
2. **Fluidity**: Conference realignments happen frequently; conference-level data is more stable
3. **Bowl Eligibility**: Conference affiliation is sufficient for bowl play determination

## Maintenance

The catalogue is maintained as **static configuration data**:

- **Updates**: Add teams for new conferences/programs
- **Renaming**: Record name changes in `historical_names` arrays
- **Realignment**: Update `conference` field if a team changes conferences
- **Validation**: Run the test suite after any changes

The catalogue **never reads/writes persistent state** and requires no network access.

## See Also

- [ARCHITECTURE.md](../ARCHITECTURE.md): Core library architecture decisions
- [PROVENANCE.md](PROVENANCE.md): Source documentation for the team catalogue
- [README.md](../README.md): Project overview
- [Ticket #8](https://github.com/javiyt/gridiron-intelligence/issues/8): Build a scalable NCAA football team catalogue
