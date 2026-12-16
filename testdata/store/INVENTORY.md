# News store inventory (ticket #94)

A read-only measurement of the news store that produces this repository's
evaluation corpus, recorded so that #95 (slug mapping), #96 (coverage
profile) and #97 (annotation schema) can be sized against measured facts
rather than assumptions.

**This is a snapshot, not a live view.** The store is continuously
ingesting, so its counts grow. Every number below was measured on
**2026-12-16** and is only reproducible against the store as it stood on
that date. Re-running the queries later yields *larger* totals by design;
what must stay true is that the queries are the ones that produced these
numbers, and that the internal arithmetic below still holds.

## How to reproduce

The queries are committed verbatim; they are read-only and touch nothing:

```bash
turso db shell <your-news-store> < queries.sql
```

The store's host, database identifier and credentials are deliberately not
recorded here. This repository is public. `TestT94InventoryLeaksNoStoreIdentity`
fails if any of them appear in this file.

## Volume

| Measure | Value |
| --- | --- |
| Stories | 25,432 |
| Stories carrying a `story_data` JSON payload | 25,432 (all) |
| Oldest `published_at` | 2026-10-07T21:35:13Z |
| Newest `published_at` | 2026-12-16T16:33:19Z |

The window is roughly ten weeks. It is a single recent season, not a
historical archive: the corpus cannot be used to test behaviour across
seasons or rule-catalogue versions, because the store has no older text.

## The store holds no article bodies

| Table | Rows |
| --- | --- |
| `articles` | 0 |
| `articles_archive` | 0 |
| `sources` | 0 |
| `story_articles` | 0 |
| `stories_archive` | 0 |
| `source_fetches` | 0 |

Every article-shaped table is empty. The only text in the store is the
story-level headline and summary:

| Field | Max length | Mean length |
| --- | --- | --- |
| `title` | 299 characters | 73.5 |
| `summary` | 1,018 characters | 167.7 |

**Consequence for what the corpus can prove.** A corpus built from this
store is *headline plus dek*, not a full article. Nothing in it can
demonstrate extraction from body text — a result buried in paragraph four
of a real report has no counterpart here. Any document or test that
implies otherwise is overclaiming. This is the constraint #97 has to size
its schema work against, and it is why #94 records it rather than leaving
it to be rediscovered.

## The store has no person labels

| Measure | Value |
| --- | --- |
| Stories with a non-empty `teams` array | 16,350 |
| Stories with a non-empty `people` array | **0** |

`people` is empty in every one of the 25,432 stories. Person names occur
only as inline text inside headlines and summaries.

This library deliberately ships **no person catalogue** (README.md,
"Mandatory requirements"), so a person name in text is not an entity the
library is meant to resolve. For the corpus that is convenient: names are
noise to be removed, not labels to be preserved. It also means the
de-identification work in #99 cannot be driven from structured labels and
has to work on text.

## Competition distribution

| `competitions.primary` | Stories | Share |
| --- | --- | --- |
| `nfl` | 11,798 | 46.4% |
| *(unset)* | 8,605 | 33.8% |
| `ncaa-fbs` | 4,848 | 19.1% |
| `cfl` | 82 | 0.3% |
| `ncaa-fcs` | 81 | 0.3% |
| `ufl` | 18 | 0.1% |
| **Total** | **25,432** | 100% |

Two things follow:

- **A third of the store has no competition.** This library requires
  competition context (invariant A1), so those 8,605 stories cannot become
  corpus articles as they stand. That is a finding about the store, and it
  is not something the corpus may paper over by guessing a league.
- **The thin leagues cannot be imitated proportionally.** `cfl` (82),
  `ncaa-fcs` (81) and `ufl` (18) together are 0.7% of the store. Scaling
  that proportionally would put a handful of CFL and UFL articles in a
  corpus of thousands. #96 must set floors for them instead of shares.

## Team slugs

| Measure | Value |
| --- | --- |
| Distinct team slugs across the 16,350 labelled stories | 210 |
| Stories with both team labels and competition context | 14,177 |

The store labels teams with slugs of its own form rather than this
repository's canonical catalogue ids, so #95 exists to map them.

Measured against `DefaultConfig()` on 2026-12-16, over those 210 slugs:
205 resolved by direct normalized match, 4 resolved only by nickname (and
are therefore ambiguous without competition context), and 1 —
`rhode-island-breakers`, 3 stories — has no catalogue team at all. The
catalogue is generated from official NCAA standings, so a missing
professional program is not something `gencatalog` can add; #95 has to
record that exclusion rather than leave it implicit.

## Source distribution

215 distinct sources, summing to all 25,432 stories. The top five carry
60.9% of the volume:

| Source | Stories |
| --- | --- |
| `yahoo-sports-nfl` | 6,740 |
| `yahoo-college-football` | 3,405 |
| `sportsillustrated` | 2,321 |
| `pfn` | 1,964 |
| `pft-nbc` | 1,069 |

Below those are 126 `official-*` team-site feeds and 32 `pff-*-team`
feeds, each contributing anywhere from 241 stories (`pff`) down to a
single story for most individual college athletics sites.

Source identity is a property of the store, not of the corpus: the corpus
is reconstructed and its URLs use `example.invalid` (#98, #99). What the
source distribution is good for is #96 — the *shape* of coverage, i.e.
which report types dominate, is worth mirroring even though the source
names themselves carry no meaning for a reconstructed corpus.

## An incidental corroboration of #64

The `official-*` source names encode team identities, and four of them
end in `-lions`:

```
official-southeastern-louisiana-lions
official-east-texas-a-m-lions
official-north-alabama-lions
official-lindenwood-lions
```

That independently confirms the two Southland corrections shipped in #64:
Southeastern Louisiana and East Texas A&M are both the Lions, which is
exactly why a bare "Lions" mention must stay ambiguous. The store also
labels North Dakota as `official-north-dakota-fighting-hawks`, agreeing
with the corrected catalogue entry.

This is a coincidence of the inventory rather than a goal of it, but it
is worth recording: two independent sources now agree on a correction
that #64 had to justify from the programs' own athletics sites.

## What the store contributes to the corpus

**Vocabulary and distribution — never text.**

The store tells #95 which teams exist, #96 which report shapes and
competitions dominate, and #98 what date range is plausible. It does not
contribute a single sentence of prose. See `testdata/corpus/README.md`
for the licensing decision that follows from this.

## Queries

```sql
-- Q1 story volume and payload coverage
SELECT COUNT(*)                                                    AS stories,
       SUM(CASE WHEN story_data IS NOT NULL AND story_data <> ''
                THEN 1 ELSE 0 END)                                 AS with_story_data,
       MIN(published_at)                                           AS oldest,
       MAX(published_at)                                           AS newest
FROM stories;

-- Q2 which tables are empty (the store holds no article bodies)
SELECT 'articles'           AS tbl, COUNT(*) FROM articles
UNION ALL SELECT 'articles_archive',  COUNT(*) FROM articles_archive
UNION ALL SELECT 'sources',           COUNT(*) FROM sources
UNION ALL SELECT 'story_articles',    COUNT(*) FROM story_articles
UNION ALL SELECT 'stories_archive',   COUNT(*) FROM stories_archive
UNION ALL SELECT 'source_fetches',    COUNT(*) FROM source_fetches;

-- Q3 available text: headline and summary length bounds
SELECT MAX(length(title))  AS max_title,
       AVG(length(title))  AS avg_title,
       MAX(length(summary)) AS max_summary,
       AVG(length(summary)) AS avg_summary
FROM stories;

-- Q4 structured labels actually present
SELECT SUM(CASE WHEN json_array_length(COALESCE(json_extract(story_data,'$.teams'),'[]')) > 0
                THEN 1 ELSE 0 END) AS with_teams,
       SUM(CASE WHEN json_type(story_data,'$.people') = 'array'
                 AND json_array_length(json_extract(story_data,'$.people')) > 0
                THEN 1 ELSE 0 END) AS with_people
FROM stories;

-- Q5 competition partition (must sum to the Q1 story count)
SELECT COALESCE(json_extract(story_data,'$.competitions.primary'),'(unset)') AS competition,
       COUNT(*) AS stories
FROM stories GROUP BY competition ORDER BY stories DESC;

-- Q6 distinct team slugs
SELECT COUNT(DISTINCT j.value) AS distinct_slugs
FROM stories, json_each(story_data,'$.teams') j;

-- Q7 usable pool: team labels AND competition context
SELECT COUNT(*) AS usable
FROM stories
WHERE json_array_length(COALESCE(json_extract(story_data,'$.teams'),'[]')) > 0
  AND COALESCE(json_extract(story_data,'$.competitions.primary'),'') <> '';

-- Q8 source distribution
SELECT json_extract(story_data,'$.source') AS source, COUNT(*) AS stories
FROM stories GROUP BY source ORDER BY stories DESC;
```