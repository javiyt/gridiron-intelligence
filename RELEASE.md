# Releasing gridiron-intelligence

This document is the maintainer release contract (ticket #39): how versions are
numbered, how a release is cut, what it publishes, how it is rolled back, and
how catalogue and taxonomy updates stay compatible.

Three rules sit above everything else:

1. **A release is a human decision.** No workflow creates a tag, and no tag is
   cut automatically. Automation only builds and verifies artifacts.
2. **Nothing publishes when a check fails.** The release workflow re-runs the
   required checks on the tagged commit and refuses to upload if any of them is
   not green.
3. **Artifacts are verifiable offline.** Every bundle ships a SHA-256, and the
   manifest records the contract versions the binaries were built against, so a
   consumer never has to trust a download blindly.

## Versioning

Releases use [Semantic Versioning 2.0.0](https://semver.org/spec/v2.0.0.html).
The version numbers the *project* uses and the version numbers the *contracts*
use are deliberately separate:

| | Numbering | Changes when |
| --- | --- | --- |
| Project version | `vMAJOR.MINOR.PATCH`, one git tag | A release is cut. |
| Contracts (`config_version`, `fingerprint_version`, `corpus_version`, CLI `schema_version`) | Plain integers, `"1"`, `"2"`, … | The shape of a document or command changes. |
| Event taxonomy | Its own `MAJOR.MINOR.PATCH` in `internal/catalog/taxonomy.json` | The taxonomy changes, independently of a release. |

The project version answers "which build am I running". The contract versions
answer "which shape of input and output does this build speak". A consumer
depends on both, which is why the release manifest records all of them together.

### What bumps what

| Change | Bump | Examples |
| --- | --- | --- |
| Incompatible change to a shipped contract | **MAJOR** | A new required field in the config document; a diagnostic code removed; the CLI envelope restructured; an event family renamed. |
| Backwards-compatible addition | **MINOR** | A new diagnostic code; a new optional config field; a new CLI flag; a new catalogue rule; a new taxonomy event. |
| Backwards-compatible fix, no contract change | **PATCH** | A matching bug fix; a catalogue data correction; a documentation fix; a dependency or toolchain bump. |

A catalogue or taxonomy correction that changes no shape is a **PATCH**. A
catalogue refresh that adds teams or rules is a **MINOR**, because a consumer
that pinned the previous catalogue may see new resolution results.

### Pre-releases

`v1.0.0-rc.1` and `v1.0.0-alpha.1` are valid tags. They publish the same
artifacts and are marked as pre-releases so consumers on the default channel do
not pick them up. A pre-release never becomes the latest release.

## The changelog

[CHANGELOG.md](CHANGELOG.md) follows Keep a Changelog. The rule that makes
releases safe is simple: **the entry lands in the same pull request as the
change**.

- Consumer-visible changes go under `## [Unreleased]`.
- When a release is cut, the `Unreleased` section is renamed to the version and
  a new empty `Unreleased` section is added above it.
- `girelease check` refuses to package a version whose changelog section does
  not exist, so a release cannot silently ship without notes.

## Cutting a release

1. **Confirm `main` is green.** Every required check passes on the commit you
   are about to tag.
2. **Move the changelog.** Rename `## [Unreleased]` to `## [X.Y.Z] - YYYY-MM-DD`
   and add a fresh `## [Unreleased]` above it.
3. **Commit and merge that as an ordinary pull request.** Do not push to `main`
   directly; the branch protection rules reject it.
4. **Tag the merged commit.**

   ```console
   git checkout main && git pull --ff-only
   git tag -s v1.0.0 -m "gridiron-intelligence v1.0.0"
   git push origin v1.0.0
   ```

   The tag is signed. An unsigned tag is indistinguishable from a forged one to
   a consumer, so signing is not optional.
5. **The release workflow does the rest.** Pushing a `v*` tag triggers
   `.github/workflows/release.yml`, which runs three jobs in order and stops at
   the first failure:
   - `gate` re-runs every required check on the tagged commit and proves the
     commit is reachable from `main`, so only reviewed code can be released;
   - `module` checks that the Go module can be fetched by tag from a clean
     consumer checkout and compiles a program against the fetched copy;
   - `bundle` builds the CLI for Linux and macOS on AMD64 and ARM64 with
     `CGO_ENABLED=0`, packages each build into
     `gridiron-intelligence_<version>_<os>_<arch>.tar.gz` with `girelease
     package`, verifies the result with `girelease verify`, confirms an
     independent `sha256sum -c` agrees, and creates a **draft** GitHub release
     with the bundles, their checksums and the changelog section as notes.
6. **A human publishes the draft.** Review the notes, then click *Publish*.
   The workflow never does this step for you.

## What a release publishes

For version `1.2.3`, the distribution directory holds:

| File | Contents |
| --- | --- |
| `gridiron-intelligence_1.2.3_linux_amd64.tar.gz` | CLI binary + `LICENSE` |
| `gridiron-intelligence_1.2.3_linux_arm64.tar.gz` | CLI binary + `LICENSE` |
| `gridiron-intelligence_1.2.3_darwin_amd64.tar.gz` | CLI binary + `LICENSE` |
| `gridiron-intelligence_1.2.3_darwin_arm64.tar.gz` | CLI binary + `LICENSE` |
| `<bundle>.sha256` | `<digest>  <file>` for one bundle, `sha256sum -c` compatible |
| `SHA256SUMS` | the same for all four bundles, ordered by file name |
| `manifest.json` | the versioned release document |

Bundles are byte-reproducible: entries are sorted, tar headers carry no
timestamps and fixed ownership, and the gzip header is zeroed. Building the
same commit twice produces the same digests.

### The manifest

`manifest.json` is a versioned document (`schema_version: "1"`):

```json
{
  "schema_version": "1",
  "project": "gridiron-intelligence",
  "version": "1.2.3",
  "tag": "v1.2.3",
  "module": "github.com/javiyt/gridiron-intelligence",
  "go_version": "go1.23.0",
  "contracts": {
    "config_version": "1",
    "taxonomy_version": "1.6.0",
    "fingerprint_version": "1",
    "corpus_version": "2",
    "catalogue_schema_version": "v1"
  },
  "artifacts": [
    {
      "goos": "linux",
      "goarch": "amd64",
      "file": "gridiron-intelligence_1.2.3_linux_amd64.tar.gz",
      "checksum": "gridiron-intelligence_1.2.3_linux_amd64.tar.gz.sha256",
      "sha256": "…",
      "size": 3093799
    }
  ]
}
```

A consumer that downloads a bundle can check compatibility without running the
binary: compare `contracts.config_version` against the configuration documents
it produces, and `contracts.catalogue_schema_version` against the schema it
validates catalogues against.

### Verifying a download

```console
shasum -a 256 -c SHA256SUMS          # or: sha256sum -c SHA256SUMS
tar -xzf gridiron-intelligence_1.2.3_linux_amd64.tar.gz
./gridiron-intelligence version
```

`girelease verify -version 1.2.3 -dist DIR` performs the same check against the
manifest, including that each per-bundle `.sha256` agrees with the bundle. It
performs no network access.

## Using the module by tag

The library is a normal Go module with no third-party dependencies:

```console
go get github.com/javiyt/gridiron-intelligence@v1.2.3
```

The release workflow proves this works before the release is published: it
checks out the tag into a clean directory, removes the module cache for the
module path, fetches it with `GOFLAGS=-mod=mod` and builds the CLI from the
fetched copy. A tag that cannot be fetched fails the release.

## Rollback

A release is a tag plus a GitHub release. Rolling back never means deleting
evidence of what shipped.

1. **Stop the bleeding.** Mark the GitHub release as a pre-release or unpublished
   draft so new consumers do not pick it up. Do not delete the tag: a tag that
   disappears makes every consumer's `go.sum` unresolvable.
2. **Yank by documenting.** Add a `## [X.Y.Z] - YANKED` entry to the changelog
   saying what is wrong and which version to use instead.
3. **Fix forward.** Revert the offending commit on `main`, land the fix through
   a normal pull request, and cut the next patch version. Consumers move forward
   to `X.Y.(Z+1)`.
4. **Re-tag only for a typo.** If the tag itself is wrong (a typo, or a release
   cut from the wrong commit), delete the tag, delete the release, and cut a new
   one. Announce it: anyone who already fetched the bad tag has it in their
   cache, and `go.sum` will not update on its own.

Never force-push `main`, and never rewrite a published tag. Both destroy the
only copy of what consumers already verified.

## Catalogue and taxonomy updates

The catalogues (`internal/catalog/*.json`) and the taxonomy
(`internal/catalog/taxonomy.json`) are data, not code, but they change matching
results, so they follow the same rules:

- **Every catalogue document ships a JSON Schema** under `schemas/v1/`. A
  document without a schema is rejected by `gencatalog -validate`.
- **`gencatalog -validate`** checks structure against the schema;
  **`gencatalog -check`** checks cross-file consistency (duplicate IDs, unknown
  references, alias collisions). Both run as required CI checks.
- **Provenance is mandatory.** Each catalogue carries the source, the season and
  the verification date. A change with no provenance is not a change this
  project can ship.
- **A catalogue refresh is a MINOR release**, because it can change which team
  an alias resolves to. A pure data correction that changes no resolution is a
  PATCH.
- **The pinned baseline moves with it.** `BASELINE.md` records the exact
  evaluation results the shipped catalogues produce. A catalogue change that
  moves the baseline must update `BASELINE.md` in the same pull request, and the
  pull request must say what moved and why.
- **The taxonomy version moves independently.** `taxonomy.Version` is recorded in
  every evaluation report, so a taxonomy change is visible in results even
  between releases.

## Compatibility policy

The machine-readable form of the public API promise is
[COMPATIBILITY.md](COMPATIBILITY.md), which lists what is pinned, what counts as
a breaking change, and the tests behind each claim. The product promises below
are the ones a release must keep regardless of API shape.

The project promises the following across releases:

| Promise | Meaning |
| --- | --- |
| Fixed datasets | Evaluation corpora and benchmarks are pinned; a release never silently changes the data a score was measured on. |
| Determinism | The same input, configuration and catalogue produce byte-identical output, on every platform. |
| Competition context | Every result carries the competition it was produced in. Results are never reported stripped of it. |
| Closed diagnostics contract | The 12 diagnostic codes are stable. New codes are added in a MINOR release; a code is never repurposed. |
| No learned models | The engine contains no trained models and no network calls. A release never introduces either. |
| No person or coach catalogue | The project ships no catalogue of people. This is a product boundary, not an oversight. |
| Offline core | The runtime core performs no I/O and starts no goroutines. Network and persistence belong to the caller. |

What is **not** promised:

- The exact set of teams, rules or events in a catalogue. That is data, and it
  is corrected when it is wrong.
- Evaluation scores. They move when catalogues or taxonomy move, which is why
  `BASELINE.md` exists.
- Anything under a MAJOR bump. A MAJOR release may break a contract, and the
  changelog entry for it must say exactly what broke and how to migrate.

## The release gate

A tag is a promise, so the numbers are checked before the promise is made. Three
gates stand between a commit and a published release, and all three must pass.

### Evaluation gate

`girelease gate` reads the committed evaluation report and checks it against the
thresholds in `internal/release/gate.go`. It is pure and offline: the thresholds
live in source next to the code they describe, so a change to one is a diff a
reviewer reads.

```console
$ girelease gate
gate         2 (17 thresholds)
result       PASS: every threshold is met by the committed report
```

| Metric | Minimum | Why |
| --- | --- | --- |
| `extraction.overall.exact.precision` | 1.000 | every extracted event must carry a gold annotation |
| `extraction.overall.exact.recall` | 1.000 | no annotated event may be missed |
| `extraction.overall.partial.precision` | 1.000 | partial matching must not invent events |
| `extraction.overall.partial.recall` | 1.000 | no annotated event may be missed under partial matching |
| `extraction.by_family.<family>.exact.recall` | 1.000 | every rule family must extract exactly; one broken family is not averaged away by strength elsewhere (coaching, game, injury_transaction, roster_transaction, transfer_portal) |
| `pairwise.overall.precision` | 1.000 | no pair may be called same-story without a gold match |
| `pairwise.overall.recall` | 1.000 | every gold same-story pair must be decided |
| `cluster.overall.precision` | 1.000 | no cluster may merge two gold-distinct stories |
| `cluster.overall.recall` | 0.600 | three missed matches are documented in CALIBRATION.md |
| `diagnostics.overall.precision` | 1.000 | the engine must not emit a diagnostic the corpus did not expect |
| `diagnostics.overall.recall` | 1.000 | every expected diagnostic must be emitted; a wrong abstention fails the gate |
| `spans.overall.precision` | 1.000 | the engine must not point an event at a span the corpus did not label |
| `spans.overall.recall` | 1.000 | every expected evidence span must be produced |

The metric path is `<section>.<scope>[.<key>][.<exact|partial>].<ratio>`, where
`<scope>` is `overall`, `by_league` or `by_family`. Gating a scoped metric is
what stops a regression in one league or rule family from being averaged away by
strength elsewhere (ticket #101); the gate is proven to fail on a single-family
regression by a negative test, `TestT101OneFamilyRegressionFailsTheGate`.

The measured evidence, from `testdata/eval/baseline.json`:

| Section | TP | FP | FN | Precision | Recall | F1 |
| --- | --- | --- | --- | --- | --- | --- |
| Extraction, exact | 21 | 0 | 0 | 1.000 | 1.000 | 1.000 |
| Extraction, partial | 21 | 0 | 0 | 1.000 | 1.000 | 1.000 |
| Extraction, exact by family | 3 / 1 / 5 / 9 / 3 | 0 | 0 | 1.000 | 1.000 | 1.000 |
| Pairwise | 5 (+8 TN) | 0 | 0 | 1.000 | 1.000 | 1.000 |
| Clustering | 5 | 0 | 3 | 1.000 | 0.625 | 0.769 |
| Diagnostics | 25 | 0 | 0 | 1.000 | 1.000 | 1.000 |
| Evidence spans | 28 | 0 | 0 | 1.000 | 1.000 | 1.000 |

The clustering recall floor is the only threshold below 1.0, and it is below
1.0 because the committed corpus has three known missed matches. Publishing a
1.0 recall gate would be a claim the evidence does not support, and lowering the
measured number to fit a rounder gate would be worse. `TestT40GateThresholdsAreMeasured`
keeps that the single sub-1.0 threshold is the documented one.

An undefined ratio **fails** the gate. A metric whose denominator is zero has no
measured value, and treating "no value" as a pass would let an empty report
satisfy the gate.

The gate reports **every** violation rather than stopping at the first, because a
release decision needs the whole picture. It exits 7 when a threshold is not
met — a decision, not a malfunction — and 6 when the report cannot be read.

### Quality gate

Enforced by the `quality` job of `.github/workflows/ci.yml` and re-run by the
`gate` job of `release.yml` on the tagged commit:

| Check | Threshold |
| --- | --- |
| `gofmt -l .` | empty |
| `go vet ./...` | no findings |
| `go test -race -timeout 30m ./...` | all packages pass |
| Internal core coverage | **≥ 85%** statements (`-coverpkg=./internal/...`) |
| `golangci-lint` | no findings |
| Catalogue validation | `gencatalog -validate` and `-check` |
| Fuzz targets | every target runs its budget with no new corpus entry |

### Performance gate

**Not enforced automatically.** Throughput is recorded in [BENCH.md](BENCH.md)
for one measured platform (darwin/arm64, Apple M1 Pro) and is compared by hand
against the previous release. `linux/amd64` on real hardware and Raspberry Pi
are recorded as **not measured** rather than estimated.

A gate that cannot be measured is stated as such. Claiming a performance gate
that nothing checks would be worse than having none.

## Checking a release candidate locally

The whole procedure is reproducible on a workstation, with no network access:

```console
# 0. Run the evaluation gate. Nothing else matters if this fails.
girelease gate

# 1. Build one binary per platform into stage/<platform-label>/.
mkdir -p stage/{linux-amd64,linux-arm64,darwin-amd64,darwin-arm64}
GOOS=linux  GOARCH=amd64 CGO_ENABLED=0 go build -o stage/linux-amd64/gridiron-intelligence  ./cmd/gridiron-intelligence
GOOS=linux  GOARCH=arm64 CGO_ENABLED=0 go build -o stage/linux-arm64/gridiron-intelligence ./cmd/gridiron-intelligence
GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 go build -o stage/darwin-amd64/gridiron-intelligence ./cmd/gridiron-intelligence
GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -o stage/darwin-arm64/gridiron-intelligence ./cmd/gridiron-intelligence
cp LICENSE stage/*/

# 2. Prove the version, the stage and the changelog agree.
girelease check -version v1.2.3 -stage stage -changelog CHANGELOG.md

# 3. Package, then verify what was packaged.
girelease package -version v1.2.3 -stage stage -dist dist
girelease verify  -version v1.2.3 -dist dist

# 4. Read the notes that will become the release body.
girelease notes -version v1.2.3 -changelog CHANGELOG.md
```

`girelease` never publishes anything. The draft GitHub release is created by
the workflow, and publishing it is still a human click.