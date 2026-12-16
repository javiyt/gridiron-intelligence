# Integration guide

How to embed `gridiron-intelligence` in a Go service, run it over batches and
incremental feeds, and operate it across competitions. Every claim here is
covered by a test in this repository; the test names are given so you can check
them rather than take them on trust.

The library is a **pure, in-process Go package**. There is no server, no
database, no network client and no background goroutine. You call it; it
returns.

---

## 1. Pure-Go integration

```go
package main

import (
	"fmt"
	"log"

	gi "github.com/javiyt/gridiron-intelligence"
)

func main() {
	e, err := gi.New(gi.DefaultConfig())
	if err != nil {
		log.Fatalf("engine: %v", err)
	}

	f, err := e.Extract(gi.Article{
		ID:          "a",
		Competition: gi.NFL,
		Title:       "Dolphins place Malik Washington on injured reserve",
		Content:     "The Miami Dolphins placed wide receiver Malik Washington on injured reserve.",
		PublishedAt: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
	})
	if err != nil {
		log.Fatalf("extract: %v", err)
	}
	for _, ev := range f.Events {
		fmt.Printf("%s %s %s\n", ev.Action, ev.Team, ev.Person.Name)
	}
}
```

### What you get

| Call | Returns | Notes |
| --- | --- | --- |
| `New(cfg)` | `*Engine`, `error` | Validates and deep-copies the configuration. Never mutates what you pass. |
| `Extract(a)` / `ExtractContext(ctx, a)` | `Features`, `error` | One article in, events + teams + warnings + diagnostics out. |
| `Match(a, b)` | `Match` | Pairwise decision: `duplicate`, `same_story`, `related` or `separate`. |
| `Cluster(fs)` / `ClusterContext(ctx, fs)` | `[][]Features` | Duplicate groups as feature sets. |
| `Group(fs)` / `GroupContext(ctx, fs)` | `StoryGroup` | Clusters, partial relationships and diagnostics. Prefer this. |
| `Candidates(f, pool)` | `[]Features` | Review candidates from a caller-supplied pool. Never a decision. |
| `Provenance()` | `ConfigProvenance` | Digests of the exact configuration and catalogues in use. |

`Engine` is safe for concurrent use: it holds immutable state and starts no
goroutine (`ARCHITECTURE.md` A7). Share one engine across workers; do not build
one per request.

### Cost model

`Extract` is linear. `Match` is constant. `Group` and `Cluster` are **quadratic
in the number of feature sets** — measured at roughly 122 ms for 100 articles,
460 ms for 200, 1.56 s for 400 and 6.02 s for 800 on the reference machine
(`BENCH.md`). Chunk your batches accordingly and set `Limits.MaxBatchArticles`
to the size you are willing to pay for.

---

## 2. Batch workflows

Validate the whole batch before processing any of it. This is the only way to
guarantee you never act on a partially valid input:

```go
if err := gi.ValidateArticles(articles); err != nil {
	return fmt.Errorf("batch rejected: %w", err)   // nothing was processed
}
```

Then extract, and group:

```go
feats := make([]gi.Features, 0, len(articles))
for _, a := range articles {
	f, err := e.Extract(a)
	if err != nil {
		return err            // one bad article fails the whole batch
	}
	feats = append(feats, f)
}

g, err := e.GroupContext(ctx, feats)
if err != nil {
	return err               // over the batch bound: no partial grouping
}
```

**A limit is a rejection, never a truncation.** Exceeding
`Limits.MaxBatchArticles`, `MaxArticleBytes`, `MaxFieldBytes` or `MaxEvents`
returns a `*ValidationError` whose cause satisfies `errors.Is(err,
gi.ErrLimitExceeded)`. You get no features and no grouping — you never get a
silently shortened answer:

```go
var ve *gi.ValidationError
if errors.As(err, &ve) && errors.Is(err, gi.ErrLimitExceeded) {
	// Report the bound; do not retry with a smaller batch silently.
}
```

### Bounded diagnostics

Extraction records why it declined to interpret something. The list is bounded
by `Limits.MaxDiagnostics` and any refusals are counted:

```go
if f.DiagnosticsDropped > 0 {
	// The list is incomplete by this many observations. Never treat a
	// diagnostic list as exhaustive without checking this.
}
```

See README "Diagnostics and provenance (ticket #37)" for the code table and
troubleshooting walkthroughs.

---

## 3. Incremental workflows

Story state is **caller-owned**. The library gives you the operations; it keeps
no memory of what it saw.

```go
state := gi.StoryState{}

state, err = gi.StoryAdd(state, newFeatures...)     // fold in a batch
if err != nil { ... }

groups := gi.StoryClusters(cfg, state)              // recompute clusters

delta := gi.StoryReconcile(cfg, prev, next)         // what changed
for _, m := range delta.Merges { /* merge stories */ }
for _, s := range delta.Splits { /* split stories */ }
```

- `StoryAdd` / `StoryCorrect` / `StoryRemove` mutate **your** value and return
  the new one; nothing is shared with the engine.
- `StoryClusters(cfg, state)` is deterministic: the same state always yields the
  same clusters.
- `StoryReconcile` reports merges, splits and relation changes between two
  states, so a consumer can drive an idempotent upsert instead of rebuilding
  everything.

Because state lives in your process, **persistence, deduplication across
runs and delivery guarantees are yours** (`ARCHITECTURE.md` non-goals). The
library's contribution is that the same inputs always produce the same
clusters, so your reconciliation logic can be tested offline.

---

## 4. Cross-league policies

Competition is **mandatory per article** and is never inferred from text.

```go
gi.Article{Competition: gi.NCAA, ...}   // required
```

### Why it matters

Rule activation, team resolution and alias disambiguation are all
competition-scoped:

- **Rule activation.** Ten of the 41 shipped rules are restricted to one
  competition (`activated_from_pup` and `placed_on_pup` to NFL; `committed`,
  `decommitted`, `scholarship_offered`, `transfer_portal_entered` and
  `transfer_portal_exited` to NCAA; `negotiation_list_added` and
  `suspended_list_added` to CFL; `team_option_exercised` to UFL). A pattern that
  matches in the wrong league emits `rule_not_activated` and **no event**.
- **Team resolution.** `Miami` resolves differently per league. An alias that
  matches several teams in one competition resolves to **nothing** and emits
  `ambiguous_team_alias` listing every candidate it refused to choose between.
- **Fingerprints.** `Event.Competition` is part of the fingerprint, so the same
  wording in two leagues never collides.

### Mixing leagues in one batch

A batch may mix competitions freely, but the engine will **not** silently split
it for you — that would hide a mislabeled article. Grouping is over the whole
batch, and two articles only merge when they agree on the facts that matter.

When the two articles resolve to **different teams**, the mismatch is a hard
conflict and is reported, not absorbed:

```go
m := e.Match(nflFeatures, ncaaFeatures)
// m.Decision   == "separate"
// diagnostics: event_conflict tagged "competition" and "team"
```

```go
// Group per league when you want per-league stories.
byLeague := map[gi.Competition][]gi.Features{}
for _, f := range feats {
	byLeague[f.Article.Competition] = append(byLeague[f.Article.Competition], f)
}
for league, fs := range byLeague {
	g, err := e.GroupContext(ctx, fs) // deterministic per league
	_ = league
	_ = g
}
```

> **Known caveat.** Team aliases are matched against the *global* team list, so
> an alias that is unique across all four competitions resolves the same way
> whatever the article declares. "The **Detroit** Lions signed…" in an article
> tagged NCAA still resolves to `nfl.detroit_lions`, and two such articles will
> then agree and merge. Competition is a *required input* that the engine
> validates and reports on; it is not a filter that overrides an unambiguous
> alias. If your feed can mislabel a competition, check `Event.Competition`
> against `Article.Competition` yourself before trusting a merge.
> (`example38_test.go` documents the behavior that *is* guaranteed.)

### Supplying your own catalogues

`Config.Teams`, `Config.Rules` and `Config.Roles` are replaceable. Build from
`DefaultConfig()` and change what you need — never construct a `Config` from
zero, because `WindowHours` and the other required fields will fail validation:

```go
cfg := gi.DefaultConfig()
cfg.WindowHours = 24
cfg.Teams = append(cfg.Teams, myTeam)
e, err := gi.New(cfg)
```

Record `e.Provenance()` with every result you store. `ConfigSHA256`,
`RulesSHA256` and `TeamsSHA256` tell you exactly which bytes produced an answer,
so a catalogue refresh is detectable after the fact rather than only before it.

---

## 5. Command-line adapter

The reference CLI (`cmd/gridiron-intelligence`) is a thin wrapper over the same
public API. It is useful as an example, a smoke test and a batch tool; it is
**not** a service and holds no state.

```
gridiron-intelligence <command> [flags]

  extract    Extract events from a batch of articles
  match      Compare exactly two articles pairwise
  cluster    Group a batch of articles into same-story clusters
  evaluate   Run the offline evaluation corpus and report metrics
  version    Print the CLI, taxonomy, fingerprint and configuration versions
  help       Show usage
```

```sh
# stdin
gridiron-intelligence extract < testdata/dolphins-ir.json

# file in, file out
gridiron-intelligence cluster -input testdata/batch.json -out clusters.json

# configuration overrides
gridiron-intelligence extract -input testdata/batch.json -window-hours 96

# evaluation over the shipped corpus
gridiron-intelligence evaluate -corpus testdata/corpus/corpus.json -split dev
```

### Contracts

- **stdout is data, stderr is diagnostics.** A successful run writes exactly one
  JSON document to stdout and nothing to stderr. A failing run writes **nothing**
  to stdout and one JSON error document to stderr.
- **Exit codes are the machine-readable failure**: `0` success, `1` usage,
  `2` input, `3` configuration, `4` corpus, `5` output.
- **Every document is versioned**: `schema_version`, `cli_version` and the
  engine's `provenance` record travel with the result.
- **No thresholds.** `evaluate` reports metrics and exits 0; establishing release
  thresholds is a consumer decision the library does not make for you.

The pre-ticket-#38 `-mode <name>` form still works and is translated into the
equivalent subcommand, so existing scripts keep running.

---

## 6. Rolling out over an existing clustering

If you already publish stories grouped some other way, you do not have to choose
between shipping this and betting your publication path on it. Run both, publish
only what you publish today, and compare:

```go
incumbent := gi.NewShadowGrouping("current", ids, currentClusters)
candidate := gi.NewShadowGrouping("gridiron-intelligence", ids, clustersOf(g))

report, err := gi.CompareShadow(gi.DefaultShadowConfig(), incumbent, candidate)
verdict := gi.DefaultShadowCriteria().Evaluate(report)
```

`gi.CompareShadow` is a pure function of two groupings, so the comparison costs
one extra pass and changes nothing a reader sees. It reports disagreements in
both directions and keeps its counts exact even when the dispute listing hits
its ceiling.

[SHADOW.md](SHADOW.md) is the full plan: the adapter boundary, what stays in your
repository, the metrics, the review process, the cutover criteria and rollback.
[`huddlescope41_test.go`](huddlescope41_test.go) is a runnable reference
integration — a consumer-shaped record type, the mapper into the public API, and
the named cases as tests. It imports nothing outside the standard library and
this package.

## 7. Migrating an existing integration

[MIGRATION.md](MIGRATION.md) is the step-by-step: how to map your records onto
`Article`, how to inject configuration so you never have to fork the library,
what to do about event dates, which of the two clustering entry points to use for
what, and how to read diagnostics without parsing prose.

It also records what building a **second** consumer turned up about this API —
five findings, each with a recommendation. The one that bites first:
`gi.DefaultConfig()` leaves `Config.ConfigVersion` **empty**, while
`engine.ConfigVersion()` returns the supported version. Record the engine's
answer, or set the field yourself, or you will store a blank version next to your
results and be unable to say later which API produced them.

The reference second consumer is `testdata/consumer/phins-news-engine/`. It has
its own wire field names, its own league codes and two independently written
adapters, and it is built offline against this package alone. To check your own
integration the same way, put it in a module of its own with a `replace` directive
pointing here and build it with `GOPROXY=off`. If it needs an `internal/` package
to compile, that is a bug in this library — report it rather than working around it.

## 8. What the library will not do

Worth restating because it shapes every integration:

- It will not tell you which players, coaches or teams exist beyond the shipped
  catalogues. There is no roster lookup.
- It will not guess a competition, a date or a person. Missing evidence produces
  a diagnostic, not an inference.
- It will not merge what it is not sure about. `related` and candidate
  relationships are evidence for human review; only `duplicate` and `same_story`
  are automatic.
- It will not store anything, call anything over the network, or read the clock.
  Time comes from `Article.PublishedAt` and `Article.Timezone`.
- It contains no learned models. Every decision traces to a versioned rule in
  `internal/catalog/rules.json`.