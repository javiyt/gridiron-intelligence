# Public API compatibility contract

This document is the compatibility promise for `github.com/javiyt/gridiron-intelligence`
at contract version **v1**. It says what is guaranteed, what is not, how a
break is detected, and what a consumer must do when the version moves.

It is a promise, not a wish. Every claim below is either enforced by a test in
this repository or explicitly marked as not enforced. Where a claim is not
enforced, the document says so rather than implying a guarantee that does not
exist.

The runnable form of this document lives in [`contract40_test.go`](contract40_test.go):
each example there has an expected output, so `go test` fails when a documented
behaviour changes.

## What the contract covers

| Surface | Pinned by | Guaranteed |
| --- | --- | --- |
| Exported names and signatures | `internal/apicontract` + `testdata/api-v1.txt` | Yes |
| Error sentinels | `compat40_test.go` | Yes |
| Diagnostic codes | `compat40_test.go` | Yes |
| JSON field names of stored types | `testdata/compat/v1.json` | Yes |
| Configuration migration rules | `compat40_test.go` | Yes |
| Determinism of results | `concurrency35_test.go`, `consumer40_test.go` | Yes |
| Release evaluation thresholds | `internal/release` gate + `RELEASE.md` | Yes |
| Shadow-comparison report and criteria | `huddlescope41_test.go`, `shadow41_test.go` | Yes |
| Usability by a second, differently shaped consumer | `consumer42_test.go` | Yes |
| No consumer infrastructure in the runtime core | `consumer42_test.go` (real dependency graph) | Yes |
|Behaviour of unexported internals | nothing | **No** |
| Error message text | nothing | **No** |
| Field order in JSON output | nothing | **No** |
| Catalogue team ids and metadata | `internal/catalog/catalog64_test.go` | **No** — versioned data, corrected in place (see [Catalogue data](#catalogue-data)) |

## The exported surface

The package exports **207 declarations**: 27 functions, 33 methods, 8 interface
methods, 60 types, 64 constants and 15 variables. The full list, with exact
signatures, is `internal/apicontract/testdata/api-v1.txt`.

That file exists because `go doc` is not sufficient. Every public type in this
package is an alias of a type defined in `internal/`:

```go
type Article = domain.Article
```

`go doc . Engine` therefore stops at the alias and shows no methods, so a
signature change to `Engine.Extract` is invisible to a reader and to any tool
that trusts the documentation. `internal/apicontract` walks the source instead,
resolves every alias to its origin, and renders the surface a consumer actually
sees:

```
method	Engine.Extract	func (*Engine) Extract(a Article) (Features, error)
iface	ObservedPersonIndex.Resolve	func Resolve(now time.Time, competition Competition, team, role, mention string) (Observation, bool, string)
type	Article	type Article = github.com/javiyt/gridiron-intelligence/internal/domain.Article
```

`TestT40GoldenSurface` diffs the current surface against the committed file, so
an accidental addition, removal or signature change fails a test rather than a
consumer's build. `TestT40SurfaceIsWiderThanGoDoc` keeps the alias-resolving
behaviour from regressing.

An interface method set is contract too. A consumer that implements
`CandidateIndex` or `ObservedPersonIndex` must match the signatures exactly, so
each method is an entry of kind `iface`. An embedded interface is recorded rather
than dropped, because a consumer implementing the interface still has to satisfy
whatever it embeds.

### What counts as a change

| Change | Compatible |
| --- | --- |
| Adding an exported function, method, type, constant or variable | Yes |
| Adding an interface method | **No** — it breaks every external implementation |
| Changing a parameter or return type | **No** |
| Removing or renaming any exported name | **No** |
| Moving a type between internal packages, keeping the alias | Yes |
| Changing an error message | Yes |
| Adding a JSON field | Yes |
| Renaming or removing a JSON field | **No** |
| Adding a diagnostic code | Yes |
| Removing or reusing a diagnostic code | **No** |

Moving a method between internal packages is compatible because which package
defines it is not consumer-visible. The contract records the origin for
diagnosis, and `TestT40EveryAliasResolves` checks the origin is real, but the
origin is not part of the encoded document.

### Leaks

A *leak* is a signature that names a type from a package inside this module but
outside the facade. A consumer cannot write that type's name, so it cannot
construct or inspect the value. `TestT40LeakDetectionFires` proves the detector
works; `TestT40GoldenSurface` requires **zero** leaks.

The detector only considers packages under this module. A standard-library type
in a signature — `context.Context`, `time.Time`, `error` — is nameable by a
consumer and is not a leak. Reporting those would be noise, and noise in a gate
is how real leaks get ignored.

### Platform sensitivity

`TestT40SurfaceHasNoPlatformSensitiveTypes` requires that no signature exposes
`unsafe.`, `uintptr`, a channel, an anonymous struct or an anonymous interface.
That is what makes the "builds and runs on every supported platform" claim
checkable rather than aspirational: nothing in the API has a machine-dependent
layout, and nothing is goroutine-affine.

Exactly one signature is variadic (`StoryAdd`), and the test pins that count.

## Errors

Errors are classified by sentinel, never by message. Every sentinel below is
pinned by `TestT40SentinelsAndCodesArePinned`:

`ErrInvalidCompetition`, `ErrMissingText`, `ErrMissingPublishedAt`,
`ErrInvalidEventDate`, `ErrInvalidTimezone`, `ErrDuplicateID`,
`ErrInvalidConfig`, `ErrUnknownTaxonomy`, `ErrIncompatibleTaxonomy`,
`ErrLimitExceeded`, `ErrUnsupportedConfigVersion`, `ErrDuplicateCorpusID`,
`ErrEmptyArticleID`, `ErrUnknownArticle`.

Test with `errors.Is`. Message text is prose: it is reworded when it becomes
unclear, and that is not a breaking change.

A limit rejection carries a `*ValidationError` naming the field it rejected,
with `ErrLimitExceeded` as its cause. Exceeding a limit is always a rejection,
never a truncation — silently dropping text or events would make output depend
on a bound the consumer cannot see.

## Diagnostic codes

Twelve codes, returned sorted by `DiagnosticCodes()`:

`ambiguous_team_alias`, `candidate_window_rejected`, `cluster_merged`,
`event_conflict`, `missing_event_date`, `missing_person`,
`no_candidate_events`, `no_structured_event`, `partial_relationship`,
`rule_not_activated`, `team_alias_suppressed`, `unresolved_team_reference`.

Switch on the code, never on the message. A code's meaning never changes and a
retired code is never reused.

## JSON wire format

A consumer stores, diffs and compares these documents, so the field names are
part of the API even though no Go signature covers them. A renamed field is a
breaking change that no compiler in a consumer's build will report: the decode
simply yields a zero value and the pipeline quietly produces nothing.

`testdata/compat/v1.json` pins the JSON field names of 19 types, including the
deliberately untagged ones (`CandidateIndexConfig`, `ObservedPersonConfig`,
`StoryState`, `ValidationError`) whose wire names come from the Go field names.
`TestT40WireFormatIsPinned` diffs the committed fixture against the current
struct tags, and `TestT40CommittedGoldenFixturesRoundTrip` decodes the real
committed fixtures in `testdata/golden/` and `schemas/v1/` to prove they still
round-trip.

Field *order* is not contract. Consumers must not depend on it.

## Configuration migration

`Config.ConfigVersion` names the configuration shape a document was written
against. The policy, enforced by `TestT40ConfigMigrationPolicy`:

- A document that **omits** `config_version` is read as `SupportedConfigVersion`
  (`"1"`). This is what an older producer writes, because the field is
  `omitempty` and `DefaultConfig()` leaves it empty.
- A document with the **supported** version is read as-is.
- A document with **any other** version is rejected with an error wrapping
  `ErrUnsupportedConfigVersion`. `New` refuses it rather than guessing.

The reader never silently upgrades a document. A version it does not implement
is a hard error, because a misread configuration produces plausible-looking
wrong output.

`TestT40ConfigRoundTrip` proves an old document survives a marshal/unmarshal
cycle unchanged, and `TestT40LimitsResolveIsPinned` pins how a zero-valued
limit falls back to the shipped default.

## Catalogue data

The embedded team catalogue is **data, not API surface**. It is versioned by
season and verified against named sources, but no v1 guarantee covers a
specific team's id, city or nickname: when the catalogue is wrong, it is
corrected, and a correction can change an id.

A canonical NCAA id is derived from `school + " " + nickname`, so correcting a
program's identity necessarily renumbers it. Ticket #64 did exactly that, twice:

- `ncaa.texas_a_m_international_dustdevils` → `ncaa.incarnate_word_cardinals`
- `ncaa.southeastern_louisiana_fires` → `ncaa.southeastern_louisiana_lions`

What a consumer can rely on instead:

- **Every correction is recorded.** `provenance.json` names the replaced id and
  its replacement, and `internal/catalog/PROVENANCE.md` carries the same table
  with the sources. Looking up an id that stopped resolving is a documentation
  lookup, not a guess.
- **Membership does not move silently.** `TestT64RosterCountsAreUnchanged`
  pins the per-conference and per-subdivision counts, so a correction cannot
  quietly add or drop a program.
- **The generator is the source of truth.** Team files are never hand-edited;
  `internal/catalog.TestGeneratorDeterminism` fails if a committed file drifts
  from what `cmd/gencatalog` produces from the embedded standings snapshots.

If a consumer persists team ids as keys, treat a missing id as a data migration
rather than a crash, and record the replacement alongside it. Correcting the
Southeastern Louisiana nickname also made a bare `Lions` genuinely ambiguous
inside the Southland, so a mention that used to resolve now abstains and reports
`ambiguous_team_alias` — see the changelog entry for ticket #64.

## Determinism

The same inputs always produce the same outputs, including digests, diagnostics
and ordering. This is a product invariant, not an implementation detail, and it
is what makes a stored result comparable across runs.

`consumer40_test.go` runs the same consumer program twice in separate processes
and requires byte-identical output, which checks determinism from outside the
module rather than from inside it.

## Supported platforms and Go versions

The module declares `go 1.23` and has **no third-party dependencies**, so a
consumer's dependency graph is unchanged by adopting it.

The release builds four platform bundles (`release.Platforms()`), and
`TestT40ExternalModuleCrossCompiles` cross-compiles the consumer program with
`CGO_ENABLED=0 GOOS=linux GOARCH=amd64` to prove the API is not platform-bound.

Not measured: `linux/amd64` on real hardware and Raspberry Pi. Those figures
are recorded as **not measured** in [BENCH.md](BENCH.md) rather than estimated.

## Consumer verification

A consumer can verify the boundary itself. `consumer40_test.go` builds a
throwaway module outside this repository with

```
replace github.com/javiyt/gridiron-intelligence => <path to this repository>
```

and runs `go build` and `go run` with the network disabled:

- `TestT40ExternalModuleBuildsAndRuns` compiles and runs a consumer program and
  checks its output twice for determinism.
- `TestT40ExternalModuleRejectsInternalImports` requires the build to **fail**
  with `use of internal package` when the consumer tries to import `internal/`.
  A gate that only ever passes proves nothing, so this test makes the violation
  happen and asserts the rejection.
- `TestT40ExternalModuleCrossCompiles` proves the API cross-compiles.

Nothing in the runtime core performs I/O or starts a goroutine, and the network
is off in every one of these tests.

## Release gate

A tag is a promise, so the evaluation thresholds are checked before a release.
`girelease gate` reads the committed evaluation report and checks it against the
thresholds in `internal/release/gate.go`:

```
gate         2 (17 thresholds)
result       PASS: every threshold is met by the committed report
```

The thresholds and the measured evidence are in [RELEASE.md](RELEASE.md). The
gate exits 7 when a threshold is not met, which is a decision rather than a
malfunction, and it reports every violation it finds rather than stopping at the
first.

An undefined ratio fails the gate. A metric with a zero denominator has no
measured value, and treating "no value" as a pass would let an empty report
satisfy the gate.

## When the version moves

1. Change the code.
2. Run `go test ./internal/apicontract -run TestT40UpdateGolden -update` and
   review the diff. **Read it.** An intended addition and an accidental
   deletion look identical in a build log.
3. Run `go test . -run TestT40UpdateWireFixture -update` if a JSON field
   changed on purpose, and review that diff too.
4. Update `APIContractVersion`, the threshold table if quality moved, and this
   document.
5. Record the change in [CHANGELOG.md](CHANGELOG.md) under a breaking-change
   heading.

A consumer that pins `APIContractVersion` can refuse to run against a build
whose contract it does not implement:

```go
if gi.APIContractVersion != "v1" {
    return fmt.Errorf("built against api contract %q, want v1", gi.APIContractVersion)
}
```

## Not guaranteed

Stated plainly, because an unstated limitation is how a consumer gets hurt:

- **Extraction accuracy.** The committed corpus is 20 events. Meeting the
  thresholds is evidence on that corpus, not a claim about yours.
- **Clustering recall.** The committed report has three known missed matches;
  the recall floor is 0.6 for that reason. See [CALIBRATION.md](CALIBRATION.md).
- **Error message text.** Reworded freely.
- **JSON field order.** Not contract.
- **Unexported behaviour.** Anything not in `api-v1.txt` may change at any time.
- **Performance.** Measured figures are in [BENCH.md](BENCH.md) for one
  platform. No performance threshold is enforced by the gate.