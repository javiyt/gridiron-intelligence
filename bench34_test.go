package gridironintelligence

// Ticket #34: benchmark harness for extraction, pair matching, candidate
// retrieval and story clustering on fixed datasets and fixed versions.
//
// The datasets are synthetic and generated deterministically from fixed
// text patterns and fixed seeds (no clock, no network, no runtime
// randomness), so identical code + configuration always benchmark the
// identical workload. Stress cases required by the ticket: generic
// headline-only reports and repeated team aliases inside one article.
//
// Reproduce, and see BENCH.md for hardware, toolchain versions, recorded
// results, resource targets and the bottleneck analysis:
//
//	go test -run '^$' -bench 'BenchmarkT34' -benchmem -timeout 30m .
//
// Extraction dominates the cost of every other measurement (one article is
// ~60 ms on the reference machine, see BENCH.md), so dataset scales are
// environment-tunable. The defaults keep a full harness run in the low
// minutes; raise them for the "large" configuration documented in BENCH.md:
//
//	T34_SMALL=10 T34_MEDIUM=50 T34_LARGE=150 \
//	T34_POOL_SMALL=25 T34_POOL_MEDIUM=100 T34_POOL_LARGE=300 \
//	go test -run '^$' -bench BenchmarkT34 -benchmem -benchtime=1x .

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"sync"
	"testing"
	"time"
)

// t34People is the fixed, synthetic person pool: discovered names only,
// never a catalogue (mandatory requirement: no person/coach catalogue).
var t34People = []string{
	"John Smith", "Mark Davis", "Robert Jones", "Aaron Mitchell", "Brandon Cole",
	"Curtis Webb", "Derek Hall", "Eric Foster", "Frank Miller", "George Adams",
	"Henry Baker", "Isaiah Thomas", "Justin Clark", "Kevin Wright", "Larry King",
	"Malcolm Turner", "Nathan Price", "Omar Bennett", "Peter Grant", "Quinn Riley",
	"Terrence Mason", "Victor Ortega", "Walter Hayes", "Xavier Young",
}

// t34Teams pairs a catalogue team with the mention aliases exercised by the
// stress datasets (article-with-nickname, bare nickname, full name).
var t34Teams = []struct{ mention, alias, short string }{
	{"Miami Dolphins", "the Dolphins", "Dolphins"},
	{"Detroit Lions", "the Lions", "Lions"},
	{"BC Lions", "the Lions", "Lions"},
	{"Washington Commanders", "the Commanders", "Commanders"},
	{"Michigan Wolverines", "Michigan", "the Wolverines"},
	{"Ohio State Buckeyes", "Ohio State", "the Buckeyes"},
	{"Oregon Ducks", "Oregon", "the Ducks"},
}

var t34Start = time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)

// t34Int reads a fixed scale from the environment, falling back to def.
// Invalid or non-positive values fall back to def so a typo can never
// silently produce an empty or degenerate workload.
func t34Int(name string, def int) int {
	if v := os.Getenv(name); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return def
}

// Fixed batch sizes (ticket examples: small, medium and large batches).
var (
	t34Small  = t34Int("T34_SMALL", 10)
	t34Medium = t34Int("T34_MEDIUM", 50)
	t34Large  = t34Int("T34_LARGE", 150)
)

// Candidate-pool sizes for the retrieval scaling measurement.
var (
	t34PoolSmall  = t34Int("T34_POOL_SMALL", 25)
	t34PoolMedium = t34Int("T34_POOL_MEDIUM", 100)
	t34PoolLarge  = t34Int("T34_POOL_LARGE", 300)
)

// t34Dataset builds n deterministic articles cycling through templates,
// teams, people and mention aliases.
func t34Dataset(n int) []Article {
	if n <= 0 {
		panic("t34Dataset: n must be positive")
	}
	arts := make([]Article, 0, n)
	for i := 0; i < n; i++ {
		team := t34Teams[i%len(t34Teams)]
		person := t34People[i%len(t34People)]
		comp := Competition(NFL)
		if i%len(t34Teams) >= 4 {
			comp = NCAA
		}
		alias := team.mention
		switch i % 3 {
		case 1:
			alias = team.alias
		case 2:
			alias = team.short
		}
		var title, content string
		switch i % 4 {
		case 0:
			title = fmt.Sprintf("%s sign %s", team.short, person)
			content = fmt.Sprintf("%s signed %s to a one-year deal. The team announced the agreement.", alias, person)
		case 1:
			title = fmt.Sprintf("%s place %s on injured reserve", team.short, person)
			content = fmt.Sprintf("%s announced that %s was placed on injured reserve. The designation was reported by the club.", alias, person)
		case 2:
			title = fmt.Sprintf("%s hire coach %s", team.short, person)
			content = fmt.Sprintf("%s announced the hire of head coach %s. The Athletic department confirmed the appointment.", alias, person)
		case 3:
			// Stress case: generic headline-only report with repeated team
			// aliases in the body.
			title = fmt.Sprintf("%s sign receiver %s", team.short, person)
			content = fmt.Sprintf("%s signed %s. %s confirmed the signing. %s did not comment.", team.mention, person, team.short, team.alias)
		}
		arts = append(arts, Article{
			ID:          fmt.Sprintf("t34-%05d", i),
			Competition: comp,
			URL:         fmt.Sprintf("https://example.invalid/t34/%05d", i),
			Title:       title,
			Content:     content,
			PublishedAt: t34Start.Add(time.Duration(i) * time.Hour),
		})
	}
	return arts
}

// t34Bytes is the fixed input size of a dataset, used for throughput
// reporting (bytes processed per second).
func t34Bytes(arts []Article) int {
	n := 0
	for _, a := range arts {
		n += len(a.Title) + len(a.Content)
	}
	return n
}

// Extracted features are expensive to produce and completely determined by
// the fixed dataset plus the immutable default configuration, so they are
// built once per scale and reused. This keeps the measured region free of
// dataset construction, which would otherwise dominate every benchmark.
var (
	t34FeatOnce   sync.Map // int -> []Features
	t34EngineOnce *Engine
	t34EngineErr  error
	t34EngineMu   sync.Once
)

func t34Engine() *Engine {
	t34EngineMu.Do(func() {
		t34EngineOnce, t34EngineErr = New(DefaultConfig())
	})
	if t34EngineErr != nil {
		panic(t34EngineErr)
	}
	return t34EngineOnce
}

// t34Features returns the cached features for a fixed dataset of n articles.
func t34Features(tb testing.TB, n int) []Features {
	tb.Helper()
	if v, ok := t34FeatOnce.Load(n); ok {
		return v.([]Features)
	}
	e := t34Engine()
	arts := t34Dataset(n)
	fs := make([]Features, 0, len(arts))
	for _, a := range arts {
		f, err := e.Extract(a)
		if err != nil {
			tb.Fatalf("dataset %d: %v", n, err)
		}
		fs = append(fs, f)
	}
	actual, _ := t34FeatOnce.LoadOrStore(n, fs)
	return actual.([]Features)
}

// t34JSON is the canonical serialization used to compare results across
// runs (the same byte-stability property the golden tests assert).
func t34JSON(tb testing.TB, v any) string {
	tb.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		tb.Fatalf("marshal: %v", err)
	}
	return string(b)
}

func t34Extract(tb testing.TB, a Article) Features {
	tb.Helper()
	f, err := t34Engine().Extract(a)
	if err != nil {
		tb.Fatalf("extract %q: %v", a.ID, err)
	}
	return f
}

// t34TopK mirrors retrieval.DefaultTopK, which the facade does not re-export.
const t34TopK = 10

// t34Scales is the ordered set of batch sizes used by the size-scaling
// benchmarks.
func t34Scales() []int { return []int{t34Small, t34Medium, t34Large} }

// t34Pools is the ordered set of candidate-pool sizes.
func t34Pools() []int { return []int{t34PoolSmall, t34PoolMedium, t34PoolLarge} }

// ---------------------------------------------------------------------------
// Regression tests: fixed expected outputs, deterministic, no network.
// ---------------------------------------------------------------------------

// The fixed dataset must be reproducible: identical inputs, identical
// values, across runs (no clock, no map iteration, no randomness).
func TestT34DatasetDeterministic(t *testing.T) {
	a, b := t34Dataset(70), t34Dataset(70)
	if len(a) != len(b) {
		t.Fatalf("length %d != %d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("article %d differs: %+v != %+v", i, a[i], b[i])
		}
	}
	if a[0].ID != "t34-00000" {
		t.Fatalf("unexpected first id %q", a[0].ID)
	}
	// Fixed input size for the default first 70 articles; guards against
	// accidental template drift changing the workload between runs.
	if got := t34Bytes(a); got != 9553 {
		t.Errorf("fixed dataset size drifted: %d bytes, want 9553", got)
	}
}

// Extraction of the fixed dataset is stable and produces the documented
// event shape: every article yields exactly one event, and the same article
// always yields byte-identical features.
func TestT34ExtractionStable(t *testing.T) {
	arts := t34Dataset(14)
	first := t34Extract(t, arts[0])
	again := t34Extract(t, arts[0])
	if fa, fb := t34JSON(t, first), t34JSON(t, again); fa != fb {
		t.Fatalf("extraction not deterministic:\n%s\n%s", fa, fb)
	}
	events := 0
	for _, a := range arts {
		f := t34Extract(t, a)
		if len(f.Events) != 1 {
			t.Errorf("%q: %d events, want 1", a.ID, len(f.Events))
		}
		events += len(f.Events)
	}
	if events != len(arts) {
		t.Errorf("total events %d, want %d", events, len(arts))
	}
}

// Cluster/Group output is stable across repeated runs and independent of
// input order (deterministic results for fixed inputs and configuration).
func TestT34GroupingStable(t *testing.T) {
	e := t34Engine()
	fs := t34Features(t, t34Small)
	g1 := e.Group(fs)
	g2 := e.Group(fs)
	if t34JSON(t, g1) != t34JSON(t, g2) {
		t.Fatal("Group output differs between identical runs")
	}
	// Reordered input must produce the same clusters (order-insensitive).
	rev := make([]Features, 0, len(fs))
	for i := len(fs) - 1; i >= 0; i-- {
		rev = append(rev, fs[i])
	}
	g3 := e.Group(rev)
	if len(g1.Clusters) != len(g3.Clusters) {
		t.Fatalf("cluster count %d != %d for reordered input", len(g1.Clusters), len(g3.Clusters))
	}
	for i := range g1.Clusters {
		if len(g1.Clusters[i].Members) != len(g3.Clusters[i].Members) {
			t.Errorf("cluster %d size %d != %d", i, len(g1.Clusters[i].Members), len(g3.Clusters[i].Members))
		}
	}
}

// The bounded candidate index honours its declared limits: Capacity bounds
// the retained entries and the per-call limit bounds the result size. This
// is the regression guard behind the candidate-pool scaling numbers.
func TestT34CandidateIndexHonoursLimits(t *testing.T) {
	fs := t34Features(t, t34Small)
	const capacity = 4
	ix := NewBoundedCandidateIndex(CandidateIndexConfig{Capacity: capacity, TopK: t34TopK, WindowHours: 48})
	for _, f := range fs {
		ix.Add(f)
	}
	if ix.Len() > capacity {
		t.Errorf("index retained %d entries, want <= capacity %d", ix.Len(), capacity)
	}
	got := ix.Retrieve(fs[0], 1000)
	if len(got) > t34TopK {
		t.Errorf("retrieved %d candidates, want <= TopK %d", len(got), t34TopK)
	}
	// A disabled index (Capacity <= 0) stores and returns nothing, and
	// extraction is unaffected by which index a consumer uses.
	off := NewBoundedCandidateIndex(CandidateIndexConfig{Capacity: 0, TopK: t34TopK})
	off.Add(fs[0])
	if off.Len() != 0 {
		t.Errorf("disabled index retained %d entries, want 0", off.Len())
	}
	if got := off.Retrieve(fs[0], t34TopK); len(got) != 0 {
		t.Errorf("disabled index returned %d candidates, want 0", len(got))
	}
}

// Public candidate retrieval stays bounded and deterministic for a fixed
// pool, which is what the scaling benchmarks measure.
func TestT34CandidatesBounded(t *testing.T) {
	e := t34Engine()
	fs := t34Features(t, t34Medium)
	pool := fs
	a := e.Candidates(fs[0], pool)
	b := e.Candidates(fs[0], pool)
	if len(a) != len(b) {
		t.Fatalf("candidate count %d != %d across identical runs", len(a), len(b))
	}
	if len(a) > len(pool) {
		t.Errorf("returned %d candidates from a pool of %d", len(a), len(pool))
	}
	if t34JSON(t, a) != t34JSON(t, b) {
		t.Fatal("candidate set differs across identical runs")
	}
}

// ---------------------------------------------------------------------------
// Benchmarks: throughput, latency, allocations and memory.
// ---------------------------------------------------------------------------

// Extraction throughput, latency and allocations across fixed batch sizes.
func BenchmarkT34Extract(b *testing.B) {
	for _, n := range t34Scales() {
		arts := t34Dataset(n)
		bytes := int64(t34Bytes(arts))
		b.Run(fmt.Sprintf("n=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(bytes)
			// Warm-up outside the measured region: the first extraction pays
			// one-time lazy costs (regexp machine pools, catalogue indexes)
			// that are process start-up, not per-article cost.
			t34Features(b, n)
			b.ResetTimer()
			events := 0
			for i := 0; i < b.N; i++ {
				for _, a := range arts {
					f, err := t34Engine().Extract(a)
					if err != nil {
						b.Fatal(err)
					}
					events += len(f.Events)
				}
			}
			if events == 0 {
				b.Fatal("no events extracted; dataset broken")
			}
			b.ReportMetric(float64(events)/float64(b.N), "events/op")
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(n), "ns/article")
		})
	}
}

// Pair matching latency for the same-story and distinct pairs.
func BenchmarkT34MatchPair(b *testing.B) {
	fs := t34Features(b, t34Medium)
	e := t34Engine()
	// Adjacent-cycle articles share template/team patterns (same story);
	// offset articles are distinct.
	same := [2]Features{fs[0], fs[7]}
	distinct := [2]Features{fs[0], fs[1]}
	for _, tc := range []struct {
		name string
		pair [2]Features
	}{
		{"same-story", same},
		{"distinct", distinct},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			d := Decision("")
			for i := 0; i < b.N; i++ {
				d = e.Match(tc.pair[0], tc.pair[1]).Decision
			}
			_ = d
		})
	}
}

// Story clustering (conservative Group and the legacy Cluster partition).
func BenchmarkT34Group(b *testing.B) {
	e := t34Engine()
	for _, n := range t34Scales() {
		fs := t34Features(b, n)
		b.Run(fmt.Sprintf("n=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(t34Bytes(t34Dataset(n))))
			clusters := 0
			for i := 0; i < b.N; i++ {
				clusters = len(e.Group(fs).Clusters)
			}
			if clusters == 0 {
				b.Fatal("no clusters; dataset broken")
			}
		})
	}
}

func BenchmarkT34Cluster(b *testing.B) {
	e := t34Engine()
	for _, n := range t34Scales() {
		fs := t34Features(b, n)
		b.Run(fmt.Sprintf("n=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			groups := 0
			for i := 0; i < b.N; i++ {
				groups = len(e.Cluster(fs))
			}
			if groups == 0 {
				b.Fatal("no groups; dataset broken")
			}
		})
	}
}

// Public candidate retrieval across increasing pools.
func BenchmarkT34Candidates(b *testing.B) {
	e := t34Engine()
	for _, n := range t34Pools() {
		fs := t34Features(b, n)
		pool := fs
		b.Run(fmt.Sprintf("pool=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			got := 0
			for i := 0; i < b.N; i++ {
				for _, q := range fs {
					got += len(e.Candidates(q, pool))
				}
			}
			if got == 0 {
				b.Fatal("no candidates retrieved")
			}
			b.ReportMetric(float64(got)/float64(b.N), "cand/op")
		})
	}
}

// Bounded candidate index: build cost across increasing pools.
func BenchmarkT34CandidateIndexBuild(b *testing.B) {
	for _, n := range t34Pools() {
		fs := t34Features(b, n)
		b.Run(fmt.Sprintf("pool=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(t34Bytes(t34Dataset(n))))
			for i := 0; i < b.N; i++ {
				ix := NewBoundedCandidateIndex(CandidateIndexConfig{Capacity: 2 * n, TopK: t34TopK, WindowHours: 48})
				for _, f := range fs {
					ix.Add(f)
				}
				if ix.Len() == 0 {
					b.Fatal("empty index")
				}
			}
		})
	}
}

// Bounded candidate index: top-k retrieval across increasing pools.
func BenchmarkT34CandidateIndexRetrieve(b *testing.B) {
	for _, n := range t34Pools() {
		fs := t34Features(b, n)
		ix := NewBoundedCandidateIndex(CandidateIndexConfig{Capacity: 2 * n, TopK: t34TopK, WindowHours: 48})
		for _, f := range fs {
			ix.Add(f)
		}
		b.Run(fmt.Sprintf("pool=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			got := 0
			for i := 0; i < b.N; i++ {
				for _, q := range fs {
					got += len(ix.Retrieve(q, t34TopK))
				}
			}
			if got == 0 {
				b.Fatal("no candidates retrieved")
			}
			b.ReportMetric(float64(got)/float64(b.N), "cand/op")
		})
	}
}

// Retained memory of the candidate index across increasing pools: the
// peak-memory measurement behind the resource targets in BENCH.md. Memory
// is a property of the resident index rather than of a timing loop, so the
// retained heap is measured once (baseline taken while only the cached
// dataset is live, then again with the index resident) and the allocation
// volume of the same build is reported by the timed loop below it.
func BenchmarkT34IndexMemory(b *testing.B) {
	for _, n := range t34Pools() {
		fs := t34Features(b, n)
		build := func() CandidateIndex {
			ix := NewBoundedCandidateIndex(CandidateIndexConfig{Capacity: 2 * n, TopK: t34TopK, WindowHours: 48})
			for _, f := range fs {
				ix.Add(f)
			}
			return ix
		}
		b.Run(fmt.Sprintf("pool=%d", n), func(b *testing.B) {
			runtime.GC()
			var before runtime.MemStats
			runtime.ReadMemStats(&before)

			ix := build()
			runtime.GC()
			var after runtime.MemStats
			runtime.ReadMemStats(&after)

			retained := int64(after.HeapAlloc) - int64(before.HeapAlloc)
			if retained < 0 {
				retained = 0
			}
			if ix.Len() == 0 {
				b.Fatal("empty index; memory measurement invalid")
			}

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if built := build(); built.Len() == 0 {
					b.Fatal("empty index")
				}
			}
			// Reported after the timing loop: ResetTimer clears metrics
			// reported before it.
			b.ReportMetric(float64(retained)/float64(n), "B/article")
			b.ReportMetric(float64(retained)/1024, "KiB/total")
		})
	}
}

// Stress case 1: generic headline-only report (no body detail).
func BenchmarkT34StressGenericHeadline(b *testing.B) {
	art := Article{
		ID: "t34-stress", Competition: NFL, URL: "https://example.invalid/stress",
		Title:       "Dolphins sign receiver John Smith",
		PublishedAt: t34Start,
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := t34Engine().Extract(art); err != nil {
			b.Fatal(err)
		}
	}
}

// Stress case 2: repeated team aliases inside a single article.
func BenchmarkT34StressRepeatedAliases(b *testing.B) {
	art := Article{
		ID: "t34-alias", Competition: NFL, URL: "https://example.invalid/alias",
		Title: "Dolphins sign John Smith",
		Content: "The Dolphins signed John Smith. The Dolphins confirmed the deal. " +
			"Dolphins general manager discussed the Dolphins plan. Miami added Dolphins depth.",
		PublishedAt: t34Start,
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := t34Engine().Extract(art); err != nil {
			b.Fatal(err)
		}
	}
}
