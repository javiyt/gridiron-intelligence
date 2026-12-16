# Migrating an existing integration

How an application that already groups stories on its own moves onto this
library, what it will find at each step, and what building a **second** consumer
turned up about the public API.

The companion document [SHADOW.md](SHADOW.md) covers the rollout decision — how
far apart two groupings are, and when the switch may open. This document covers
the mechanics: what a consumer actually writes, in what order, and where the
edges are.

Both were written against `APIContractVersion` = `v1`. The contract itself is
pinned in [COMPATIBILITY.md](COMPATIBILITY.md) and enforced by
`internal/apicontract`.

---

## 1. What stays in your repository

The library extracts, matches, clusters and explains. It does not fetch, store,
publish or schedule. Everything in the left column is yours:

| Your repository | This library |
| --- | --- |
| Feed readers, crawlers, sitemaps | Canonical URL comparison |
| Database schema and migrations | Structured event extraction |
| Publication, CMS writes, cache invalidation | Pairwise matching and conservative clustering |
| Retry queues, backfill, dead letters | Structured, coded diagnostics |
| Rate limits and ingest policy | Bounded work per engine call |
| Review queues and editorial tooling | Cutover criteria over two groupings |

There is no I/O, no clock and no goroutine inside the runtime core, so none of
those concerns can leak in by accident. `go list` over every `internal/` package
reports no `net/http`, no `database/*`, no `os/exec` — the only `net/` import in
the whole core is `net/url`, used for canonical URL comparison.

## 2. The five steps

### Step 1 — map your records onto `Article`

Your wire format is not the library's format, and the library has no opinion
about it. Write the mapping yourself and keep it in your repository.

```go
article := gi.Article{
    ID:          record.GUID,
    Competition: gi.Competition(leagueCode(record.League)),
    Source:      "your-publication",
    Title:       strings.TrimSpace(record.Headline),
    Description: strings.TrimSpace(record.Standfirst),
    Content:     strings.TrimSpace(record.Body),
    PublishedAt: publishedAt.UTC(),
    EventDate:   verifiedEventDay, // optional, see step 3
    Timezone:    record.Zone,      // optional IANA name
}
if err := gi.ValidateArticle(article); err != nil {
    return fmt.Errorf("story %s: %w", record.GUID, err)
}
```

Refuse rather than guess. An unmappable league, an unparsable timestamp and an
unverified event date are all things your code should reject or leave empty; the
library will not fill them in for you.

Two mapping strategies are worth having, and both are exercised by the reference
integration: a **streaming** path that converts and validates one record at a
time so a single bad record cannot stop the stream, and a **batch** path that
converts into an intermediate shape, validates the whole batch with
`gi.ValidateArticles` (which is where a duplicate id is caught), and only then
hands articles over.

### Step 2 — inject configuration, do not fork the library

```go
cfg := gi.DefaultConfig()
cfg.Limits = gi.DefaultLimits()
cfg.WindowHours = 24                          // your editorial window
cfg.WindowHoursByKind = map[string]int{"team": 6}
cfg.ConfigVersion = gi.SupportedConfigVersion // see finding 1
engine, err := gi.New(cfg)
```

Configuration reaches the engine boundary and changes results visibly. In the
reference integration a tightened `MaxFieldBytes` is **refused** with
`*gi.ValidationError` whose `Cause` is `gi.ErrLimitExceeded`, and a window
narrowed from 48 to 1 hours turns a `same_story` pair into `separate`. Neither
needs a rebuild, a fork, or a patch.

A limit is a rejection, never a truncation: the engine will not quietly drop the
tail of your batch to fit.

### Step 3 — extract, and decide about event dates

```go
features, err := engine.Extract(article)
```

`features.Events` is what the library could structure; `features.Diagnostics`
says what it could not, and `features.DiagnosticsDropped` says whether that
list is complete.

**`EventDate` is yours to supply.** It is the consumer's verified calendar date
for the event, not the publication date. Without it an event has no stable
fingerprint and the engine reports `missing_event_date` — documented behaviour,
not a defect. Supply it when your pipeline has verified one; leave it empty when
it has not.

### Step 4 — match, cluster, persist

```go
match := engine.Match(a, b)             // one pair
group := engine.Group(features)         // a bounded batch
```

`Group` returns `[]StoryCluster` — a stable id (`"c:"` plus the lowest article
id) and per-member reasons. `Cluster` returns bare `[][]Features`. Use `Group`
for anything you persist, because its ids are stable across runs; see finding 2.

Matching takes an **ordered** pair. It is symmetric — the reference integration
measures this rather than assuming it, and reports the decision, the reasons and
the scores for both directions of the strongest pair in the batch — so you may
store one decision per unordered pair.

Persistence is entirely yours. The reference integration marshals the values it
was given into a JSON document in a directory it owns, sorts the entries so two
runs produce byte-identical files, and reads them back to prove the round trip.
That whole file is the consumer's; nothing in the library knows it exists.

### Step 5 — read the diagnostics, not the prose

Every `Diagnostic` carries a `Code` from `gi.DiagnosticCodes()`, a `Severity`,
an `ArticleID`, a `Field`, and an `EventIndex` that is always present (`-1` means
"not about one event"). `Message` is generated for humans and is **not** part of
the machine-readable contract: switch on `Code`, display `Message`, never parse
it. No diagnostic ever contains source article text.

The codes a migrating consumer meets first:

| Code | What it means |
| --- | --- |
| `missing_event_date` | The event has no consumer-verified date, so it has no stable fingerprint |
| `no_structured_event` | Nothing in the article could be structured as an event |
| `cluster_merged` | A cluster merged more than one article — the entry point for investigating a false merge |
| `partial_relationship` | Two clusters were deliberately kept apart; evidence for review |
| `ambiguous_team_alias` | A team mention could resolve more than one way |
| `team_alias_suppressed` | An ambiguous alias was not used, and why |
| `unresolved_team_reference` | A team was named that the catalogue does not know |
| `event_conflict` | Two events disagree about something that must be single-valued |
| `candidate_window_rejected` | A candidate was rejected by the publication window |

## 3. Findings from building a second consumer

One consumer can be served by an API that accidentally mirrors that consumer's
schema. A second, differently shaped consumer — different field names, different
league codes, different ingest paths, different ordering — is the only honest way
to find out whether the public surface is a library API. These are what it
turned up. All five are measured by `consumer42_test.go`, not asserted here.

**1. `Config.ConfigVersion` is empty after `DefaultConfig()`, while
`Engine.ConfigVersion()` returns `"1"`.** A consumer that records
`cfg.ConfigVersion` next to its results stores a blank version and cannot later
tell which API produced them. *Recommendation:* record `engine.ConfigVersion()`,
or set `cfg.ConfigVersion = gi.SupportedConfigVersion` explicitly. The reference
integration reports both values side by side so the difference stays visible.

**2. Two names for one idea.** `Engine.Cluster` returns `[][]Features` and
`Engine.Group` returns `[]StoryCluster` with an id and per-member reasons.
Nothing in the API says which to reach for. *Recommendation:* `Group` for
anything persisted (stable ids), `Cluster` for ad-hoc analysis. The reference
integration has to absorb the mismatch in a `clusterIDs` helper — the cost is
real but small, and it is the consumer's to pay.

**3. `Article.Source` is free text with no vocabulary.** One consumer's two
pipelines disagreed about whether to encode the ingest path there
(`live`/`nightly`) or the publication name. Both are defensible; the API gives no
guidance. *Recommendation:* `Source` names the publication, not the pipeline
stage. The reference integration records the ingest path in its own summary
instead of in the article, and the equivalence check depends on that choice.

**4. A limit error names the field checked first, not the field that is largest.**
With `MaxFieldBytes = 16` the engine reported `title` even though `content` was
the larger field, because `title` exceeded the bound first. The message is
precise and useful; the field is just not the one you would guess. *Recommendation:*
log `ValidationError.Field` as given and do not infer which field was worst.

**5. A story that extracts nothing tells you *that*, not *why*.** The reference
feed contains a transfer-portal story that produces `no_structured_event` and no
hint about which rule would have matched. For a review queue that is enough to
route the story; for tuning the rulebook it is not. *Recommendation:* offline
evaluation with a gold-labelled corpus (`gireval`) is where that belongs; the
runtime deliberately stays a describer of what it did, not a simulator of what
it might have done.

None of these is a defect and none changes the contract. They are the shape of
the friction a second consumer meets, recorded so the next one meets it
deliberately rather than accidentally.

## 4. Verifying your own integration

The reference integration is `testdata/consumer/phins-news-engine/`, copied into
a throwaway module at test time and built with `GOPROXY=off`, `GOSUMDB=off`,
`GOWORK=off` and `GOTOOLCHAIN=local` — a build that needs to fetch anything
fails instead of reaching out.

```sh
go test . -run 'TestT42' -count=1 -v          # the second consumer
go list -f '{{.ImportPath}} {{.Imports}}' ./internal/...   # the boundary check
```

To check your own integration the same way, put your consumer in a module of its
own with a `replace` directive pointing at this repository, and build it with the
network off. If it needs an `internal/` package to compile, that is the library's
bug — report it rather than working around it.