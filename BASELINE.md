# Regression baseline

This file records the regression baseline for the supplied deterministic
event engine (ticket #5). It is measured against the committed fixtures
(`testdata/dolphins-ir.json`, `testdata/batch.json`, `testdata/dates-ticket23.json` and the golden files in
`testdata/golden/`); fixture provenance is documented in
`testdata/PROVENANCE.md`.

## What the baseline guards

- The reconstructed Dolphins IR fixture and its expected two-event
  `same_story` match (golden: `testdata/dolphins-ir-result.json`).
- Negative, partial-overlap and cross-league match-decision cases
  (`TestMatchDecisions` in `engine_test.go`) and the undated-game case.
- Golden outputs for extraction (`testdata/golden/batch-extract.json`),
  matching (`testdata/golden/batch-match-related.json`) and clustering
  (`testdata/golden/batch-cluster.json`), checked by `baseline_test.go`.
- Stable output for repeated runs and for reordered batch inputs
  (`TestGoldenStability`), plus the existing clustering invariance checks.

## Measured values

Recorded 2026-12-03 on macOS arm64 (Apple M1 Pro) with Go 1.27.4
(`go env GOVERSION`). CI additionally runs on Linux amd64 (ubuntu-latest);
absolute numbers will differ per platform, so treat these as order-of-magnitude
baselines, not guarantees.

| Metric | Value |
| --- | --- |
| Core package statement coverage | 89.4% (CI gate: >= 85%; ticket #24 evidence-span tests added 0.2%) |
| `BenchmarkExtract` (one medium article, default catalogue) | ~2.59 ms/op — **stale, see the correction below** |
| `BenchmarkMatch` (two extracted feature sets) | ~16.7 us/op |
| `BenchmarkCluster` (8-article pool) | ~514 us/op |

### Correction (ticket #34)

The `BenchmarkExtract` figure above no longer reproduces. Re-measured on the
same platform (darwin/arm64, Apple M1 Pro) with Go 1.27.4 it is
**~66 ms/article** — roughly 23x the recorded value — because the compiled
rule patterns have grown with the catalogue (314 teams, 857 aliases, 122
patterns) since this baseline was recorded. `BenchmarkMatch` and
`BenchmarkCluster` still reproduce within noise.

The current, fully measured baseline — including throughput, allocations,
peak memory, candidate-pool scaling, the bottleneck analysis and the list of
platforms that were **not** measured — is in [BENCH.md](BENCH.md). The raw
output of the recorded run is checked in at
[`benchmarks/t34-darwin-arm64.txt`](benchmarks/t34-darwin-arm64.txt).

```sh
go test -run '^$' -bench 'BenchmarkT34' -benchmem -benchtime=3x -timeout 25m .
```

Reproduce:

```sh
go test -race ./...
go test -race -coverpkg=./internal/... -coverprofile=coverage.out ./...
go tool cover -func=coverage.out | tail -1
go test -run XXX -bench . -benchtime 2s .
```

## Limits of this baseline

- Statement coverage is a measure of test breadth, **not** extraction,
  matching or clustering accuracy on real news. No corpus-level accuracy,
  precision, recall or F1 claim is made or implied here.
- The fixtures are reconstructed or synthetic; they are not a labeled
  multi-competition corpus. Labeled-corpus evaluation is tracked separately
  (tickets #31-#33).
- Benchmark figures are single-platform (darwin/arm64) and depend on the
  Go toolchain and host. Cross-platform (amd64 and ARM64) benchmarks are
  tracked as ticket #34; see [BENCH.md](BENCH.md) for what has and has not
  been measured.
