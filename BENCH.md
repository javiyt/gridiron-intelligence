# Performance benchmarks

This document records the measured performance baseline for the extraction,
pair-matching, candidate-retrieval and story-clustering paths (ticket #34).
It reports **measured** numbers on the hardware that was actually available,
and states explicitly which platforms were **not** measured instead of
presenting estimates as results.

The harness lives in [`bench34_test.go`](bench34_test.go). The raw output of
the recorded run is checked in at
[`benchmarks/t34-darwin-arm64.txt`](benchmarks/t34-darwin-arm64.txt).

## Mandatory properties preserved

- **Fixed datasets and versions.** The corpus is synthetic and generated from
  fixed text patterns and fixed seeds — no clock, no randomness, no network.
  `TestT34DatasetDeterministic` asserts byte-identical datasets across runs
  and pins the total input size (9553 bytes for the first 70 articles) so
  template drift cannot silently change the workload between runs.
- **Deterministic results for fixed inputs and configuration.** Every
  benchmark re-runs the same immutable `DefaultConfig()` engine.
- **No person or coach catalogue.** The person pool is a fixed list of
  discovered-name shapes; nothing here adds a catalogue or a learned model.
- **Mandatory competition context.** Every generated article carries an
  explicit `Competition` (NFL or NCAA).
- **No live network in CI.** URLs use the reserved `example.invalid` domain
  and are never fetched; the runtime core performs no I/O.

## Reproducing

```sh
# Full harness (defaults: batches 10/50/150, candidate pools 25/100/300).
go test -run '^$' -bench 'BenchmarkT34' -benchmem -benchtime=3x -timeout 25m .

# Quick smoke run, one iteration per benchmark.
go test -run '^$' -bench 'BenchmarkT34' -benchmem -benchtime=1x .

# Focused area.
go test -run '^$' -bench 'BenchmarkT34Extract' -benchmem .
```

Extraction dominates the cost of every other measurement, so the dataset
scales are environment-tunable. Raise them for a heavier run:

```sh
T34_SMALL=10 T34_MEDIUM=50 T34_LARGE=500 \
T34_POOL_SMALL=50 T34_POOL_MEDIUM=200 T34_POOL_LARGE=1000 \
go test -run '^$' -bench BenchmarkT34 -benchmem -benchtime=1x -timeout 60m .
```

Invalid or non-positive scale values fall back to the defaults, so a typo can
never silently produce a degenerate workload.

Recorded runs take roughly two minutes at `-benchtime=3x` on the reference
machine below. Benchmarks do **not** run in CI: `go test ./...` executes tests
only, and the harness is therefore free on the pull-request path.

## Measured environment

| Property | Value |
| --- | --- |
| Platform | `darwin/arm64` |
| CPU | Apple M1 Pro (8 cores) |
| Memory | 16 GiB |
| OS | macOS 27.2.1 (Build 26B131) |
| Go | `go1.27.4 darwin/arm64` |
| Commit | `8246825` |
| Command | `go test -run '^$' -bench BenchmarkT34 -benchmem -benchtime=3x` |

Host load average was ~4.7 on 8 cores during capture. Absolute numbers are
host- and toolchain-specific; treat them as order-of-magnitude baselines.

## Measured results

`ns/article` is the meaningful per-unit figure for extraction; the framework's
`MB/s` column reads `0.00` because these are short-form articles (~125 bytes
each), so raw byte throughput is necessarily tiny.

### Extraction (throughput, latency, allocations)

| Batch | Latency | Per article | Allocations | Allocs/op |
| --- | --- | --- | --- | --- |
| n=10 | 664 ms | 66.4 ms | 3.42 MB | 6 097 |
| n=50 | 3.35 s | 67.0 ms | 4.85 MB | 19 347 |
| n=150 | 9.84 s | 65.6 ms | 3.90 MB | 50 953 |

Extraction is **linear** in batch size at a stable ~66 ms per article, and
yields exactly one event per article (151 events for n=150).

### Pair matching

| Case | Latency | Allocations | Allocs/op |
| --- | --- | --- | --- |
| same-story | 34.6 µs | 15.5 KB | 130 |
| distinct | 40.3 µs | 16.4 KB | 148 |

### Story clustering

| Batch | `Group` (conservative) | Allocs | `Cluster` (legacy partition) | Allocs |
| --- | --- | --- | --- | --- |
| n=10 | 3.77 ms | 3.08 MB | 0.95 ms | 0.77 MB |
| n=50 | 102 ms | 84.8 MB | 26.2 ms | 21.2 MB |
| n=150 | 799 ms | 672 MB | 199 ms | 168 MB |

### Candidate retrieval (public API, increasing pools)

| Pool | Latency | Candidates returned | Allocs |
| --- | --- | --- | --- |
| 25 | 109 µs | 312 | 0.21 MB |
| 100 | 1.88 ms | 3 636 | 3.48 MB |
| 300 | 19.9 ms | 13 232 | 20.9 MB |

### Bounded candidate index

| Pool | Build | Retrieve | Retained heap | Per article | Alloc volume (build) |
| --- | --- | --- | --- | --- | --- |
| 25 | 4.55 ms | 8.59 ms | 229.5 KiB | 9 400 B | 4.45 MB |
| 100 | 60.0 ms | 124 ms | 804.5 KiB | 8 238 B | 51.3 MB |
| 300 | 500 ms | 871 ms | 2 199 KiB | 7 508 B | 416 MB |

Retained heap grows linearly with the pool (per-article cost falls slightly as
fixed overhead amortizes). The allocation *volume* of a build is far larger
than the retained footprint — a build churns ~190 bytes of transient
allocation per indexed article for every byte it keeps.

### Stress cases

| Case | Latency | Allocations | Allocs/op |
| --- | --- | --- | --- |
| Generic headline-only report | 15.3 ms | 644 KB | 820 |
| Repeated team aliases in one article | 70.4 ms | 995 KB | 2 429 |

Repeated aliases cost ~4.6× a headline-only article: the alias repetition
multiplies person/team resolution work inside a single article. This is the
input-amplification shape ticket #35 fuzzes for.

## Platforms not measured

The following were **not** measured, because the hardware was not available
during this ticket. They are recorded as unavailable, not estimated:

| Platform | Status |
| --- | --- |
| `linux/amd64` (native) | **Not measured** — no AMD64 host available |
| Raspberry Pi (ARM64, e.g. Pi 4/5) | **Not measured** — no device available |
| `darwin/amd64` (Intel Mac) | **Not measured** — no device available |
| `linux/arm64` | **Not measured** — no device available |

CI *builds and tests* on `ubuntu-latest` (amd64) and `macos-latest` (arm64)
and cross-compiles for `linux/arm64`, `linux/amd64` and `darwin/{amd64,arm64}`,
but it does not run benchmarks, so no CI-derived performance numbers exist.

To add a platform, run the reproduction command on that host and check the
raw output in as `benchmarks/t34-<goos>-<goarch>.txt`, then add a column here.
Do not extrapolate one platform's numbers onto another: the AMD64/ARM64
comparison this ticket asks for requires a real second host, and inventing a
delta would be worse than reporting the gap.

## Bottleneck analysis

All findings below are measured, with the command that produces them.

### 1. Extraction is ~99% regular-expression work

```sh
go test -run '^$' -bench 'BenchmarkT34Extract/n=10$' -benchtime=15x -cpuprofile /tmp/p.out .
go tool pprof -top /tmp/p.out
```

10.04 s of CPU samples over 15 iterations:

| Function | Flat | Cumulative |
| --- | --- | --- |
| `regexp.(*machine).add` | 54.6% | 58.9% |
| `regexp/syntax.(*Inst).MatchRunePos` | 14.3% | 24.0% |
| `unicode.SimpleFold` | 9.8% | 9.8% |
| `regexp.(*machine).step` | 9.6% | 38.8% |
| `regexp.(*Regexp).MatchString` | — | 24.9% |
| `regexp.(*Regexp).FindAllStringSubmatchIndex` | — | 25.5% |

`regexp.(*machine).match` accounts for 49.9% cumulative. Non-regex runtime
work (`memmove`, `memclrNoHeapPointers`, `scanObject`) is under 2%.

### 2. The rule patterns are huge, and one pass over the rulebook costs ~26 ms

The default configuration compiles to **41 rules / 122 patterns**, backed by
**314 teams** and **857 aliases**. Timing a single `MatchString` of every
pattern against one 112-byte dataset article:

- one full pass over all 122 patterns ≈ **25.9 ms**;
- the most expensive patterns cost **~430 µs each** — `placed_on_practice_squad`,
  `placed_on_pup`, `contract_extension`, `draft_selected`,
  `returned_to_practice_squad`, `released`.

Those patterns all embed the `{{team}}` placeholder, i.e. a single
case-insensitive alternation of all 314 team names, combined with the
`{{person}}` list alternation and `{1,5}` token repetition.

Isolated measurements separate the two contributing effects:

| Experiment | Result |
| --- | --- |
| Simple case-insensitive pattern, no match, 2 520 B text | ~18 ns/byte |
| Same simple pattern, 40 320 B text | cost linear in text length |
| Same text, alternation grown 1 → 800 branches | 69 → 45 µs (pattern size ~irrelevant) |
| Production `{{team}}` mega-pattern, 112 B text | ~3 800 ns/byte |

So the cost is **not** alternation breadth and **not** capture groups (both
verified: a named-capture pattern costs the same as a plain one). It is the
per-search scan of these very large case-insensitive Unicode-class patterns,
which run roughly **200× slower per byte** than a simple pattern, multiplied
by the number of passes extraction makes over the article.

### 3. Extraction cost scales linearly with catalogue size

Measured with the same article at three catalogue sizes:

| Teams in config | ms/article |
| --- | --- |
| 78 | 20.7 |
| 157 | 34.0 |
| 314 | 53.3 |

Slope ≈ **0.14 ms per team**, intercept ≈ 10 ms. The catalogue is embedded and
grows every season, so extraction cost grows with it. This also explains why
the figure in `BASELINE.md` (~2.59 ms/article, recorded at ticket #24) no
longer reproduces: the rule patterns have grown ~23× since, and that document
now carries a correction pointing here.

### 4. `Group` is superlinear and allocation-heavy

`Group` goes 3.77 ms → 102 ms → 799 ms for 10 → 50 → 150 features: roughly
**quadratic** (×5 batch → ×27 time), with allocation volume reaching 672 MB
per call at n=150. `Cluster` is cheaper per call (199 ms at n=150) but also
grows superlinearly. Both are pair-comparison bound: the candidate index and
`Candidates` exist precisely to bound this, and the measurements above show
what bounding buys.

### 5. Repeated aliases amplify within one article

The alias stress case costs 4.6× a headline-only article (70.4 ms vs
15.3 ms) from a ~250-byte input. Repetition, not length, is the driver.

## Resource targets

These are proposed budgets for consumers sizing a worker, derived from the
measurements above — not measured guarantees and not accuracy claims.

| Resource | Measured | Proposed target |
| --- | --- | --- |
| Extraction latency | ~66 ms/article | ≤ 70 ms/article at 314 teams |
| Extraction scaling | +0.14 ms/team | ≤ 0.15 ms per added team |
| Match latency | ~35–40 µs/pair | ≤ 50 µs/pair |
| Candidate index memory | 7.5–9.4 KB/article | ≤ 12 KB per indexed article |
| `Group` allocation | 672 MB at n=150 | bound the pool with `Candidates` before grouping |
| Single-article allocation | 0.6–1.0 MB | ≤ 1.5 MB |

Practical guidance implied by the measurements:

- Batch extraction. It is linear and allocation-stable per article.
- Never hand `Group` an unbounded pool: pass `Candidates`-filtered features or
  shard by competition and publication window. At n=150 a single call
  transiently allocates most of a gigabyte.
- Size candidate-index memory at ~10 KB per indexed article.
- Treat catalogue growth as a latency cost: a new season adds ~0.14 ms per
  team per article.

## Limitations

- The corpus is synthetic and template-generated. Nothing here supports any
  extraction, matching or clustering **accuracy** claim; that is tracked
  separately by the labelled-corpus work (tickets #31–#33) and
  `internal/eval`.
- Only one platform is measured. The AMD64 vs ARM64 comparison requires a
  second physical host and is left open rather than estimated.
- At `-benchtime=3x` the heavy operations run with `b.N=1`, so their figures
  are single-iteration and noisier than the light ones.
- `ns/article` assumes the default catalogue; see the catalogue-scaling table
  for other sizes.