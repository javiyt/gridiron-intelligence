package gridironintelligence

import (
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"testing"
)

func readJSONFile(t *testing.T, path string, v any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

func readBatch(t *testing.T) []Article {
	t.Helper()
	var a []Article
	readJSONFile(t, "testdata/batch.json", &a)
	return a
}

func extractBatch(t *testing.T, e *Engine, articles []Article) []Features {
	t.Helper()
	out := make([]Features, len(articles))
	for i, a := range articles {
		out[i] = extract(t, e, a)
	}
	return out
}

func clusterIDs(c [][]Features) [][]string {
	out := make([][]string, len(c))
	for i, cl := range c {
		ids := make([]string, len(cl))
		for j, f := range cl {
			ids[j] = f.Article.ID
		}
		sort.Strings(ids)
		out[i] = ids
	}
	return out
}

func diffJSON(t *testing.T, got, want any) string {
	t.Helper()
	gj, _ := json.MarshalIndent(got, "", "  ")
	wj, _ := json.MarshalIndent(want, "", "  ")
	return string(gj) + "\nwant:\n" + string(wj)
}

// TestGoldenDolphinsMatch pins the reconstructed Dolphins IR fixture to the
// committed golden match output: same_story, two matching event pairs,
// overlap and jaccard of 1. See testdata/PROVENANCE.md.
func TestGoldenDolphinsMatch(t *testing.T) {
	e := newEngine(t)
	var arts []Article
	readJSONFile(t, "testdata/dolphins-ir.json", &arts)
	m := e.Match(extract(t, e, arts[0]), extract(t, e, arts[1]))
	var golden Match
	readJSONFile(t, "testdata/dolphins-ir-result.json", &golden)
	if !reflect.DeepEqual(m, golden) {
		t.Fatalf("match differs from golden:\ngot:\n%s", diffJSON(t, m, golden))
	}
}

// TestGoldenBatchExtract pins the full extraction output for the multi-article
// batch fixture, including the partial-overlap and separate-story cases.
func TestGoldenBatchExtract(t *testing.T) {
	e := newEngine(t)
	got := extractBatch(t, e, readBatch(t))
	var golden []Features
	readJSONFile(t, "testdata/golden/batch-extract.json", &golden)
	if !reflect.DeepEqual(got, golden) {
		t.Fatalf("extract differs from golden:\ngot:\n%s", diffJSON(t, got, golden))
	}
}

// TestGoldenBatchCluster pins the clustering output: the IR pair forms one
// cluster; the partial-overlap, cross-competition and undated-game articles
// each stay separate (complete-link clustering never merges related articles).
func TestGoldenBatchCluster(t *testing.T) {
	e := newEngine(t)
	got := clusterIDs(e.Cluster(extractBatch(t, e, readBatch(t))))
	var golden [][]string
	readJSONFile(t, "testdata/golden/batch-cluster.json", &golden)
	if !reflect.DeepEqual(got, golden) {
		t.Fatalf("cluster differs from golden:\ngot:\n%s", diffJSON(t, got, golden))
	}
}

// TestGoldenBatchMatchRelated pins the matching output for the partial-overlap
// pair (batch articles a and e): related, shared IR event, no story merge.
func TestGoldenBatchMatchRelated(t *testing.T) {
	e := newEngine(t)
	fs := extractBatch(t, e, readBatch(t))
	m := e.Match(fs[0], fs[4])
	if m.Decision != Related {
		t.Fatalf("expected related, got %+v", m)
	}
	var golden Match
	readJSONFile(t, "testdata/golden/batch-match-related.json", &golden)
	if !reflect.DeepEqual(m, golden) {
		t.Fatalf("match differs from golden:\ngot:\n%s", diffJSON(t, m, golden))
	}
}

// TestGoldenStability verifies deterministic output: repeated runs give
// identical results, and reordered batch inputs do not change clustering or
// match decisions.
func TestGoldenStability(t *testing.T) {
	e := newEngine(t)
	articles := readBatch(t)

	// Repeated runs on the same input.
	first := extractBatch(t, e, articles)
	for i := range first {
		if again := extract(t, e, articles[i]); !reflect.DeepEqual(first[i], again) {
			t.Fatalf("extract not stable for %s:\ngot:\n%s", articles[i].ID, diffJSON(t, first[i], again))
		}
	}
	x, y := first[0], first[1]
	if m1, m2 := e.Match(x, y), e.Match(x, y); !reflect.DeepEqual(m1, m2) {
		t.Fatalf("match not stable:\ngot:\n%s", diffJSON(t, m1, m2))
	}
	base := clusterIDs(e.Cluster(first))
	if again := clusterIDs(e.Cluster(extractBatch(t, e, articles))); !reflect.DeepEqual(base, again) {
		t.Fatalf("cluster not stable:\ngot:\n%s", diffJSON(t, base, again))
	}

	// Reordered batch inputs.
	reversed := append([]Article(nil), articles...)
	for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
		reversed[i], reversed[j] = reversed[j], reversed[i]
	}
	for _, order := range [][]Article{articles, reversed, {articles[2], articles[4], articles[0], articles[3], articles[1]}} {
		fs := extractBatch(t, e, order)
		if got := clusterIDs(e.Cluster(fs)); !reflect.DeepEqual(base, got) {
			t.Fatalf("cluster changed with input order %v:\ngot:\n%s", order, diffJSON(t, base, got))
		}
		byID := map[string]Features{}
		for _, f := range fs {
			byID[f.Article.ID] = f
		}
		if m := e.Match(byID["a"], byID["e"]); m.Decision != Related {
			t.Fatalf("decision changed with input order: %+v", m)
		}
	}
}

func extractMust(e *Engine, a Article) Features {
	f, err := e.Extract(a)
	if err != nil {
		panic(err)
	}
	return f
}

func BenchmarkMatch(b *testing.B) {
	e, err := New(DefaultConfig())
	if err != nil {
		b.Fatal(err)
	}
	a := extractMust(e, article("a", NFL, "Dolphins place two players on IR", "The Miami Dolphins placed wide receiver Malik Washington and safety Ronnie Harrison Jr. on injured reserve."))
	ba := extractMust(e, article("b", NFL, "Dolphins make roster moves", "The Miami Dolphins placed safety Ronnie Harrison Jr. and wide receiver Malik Washington on injured reserve."))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = e.Match(a, ba)
	}
}

func BenchmarkCluster(b *testing.B) {
	e, err := New(DefaultConfig())
	if err != nil {
		b.Fatal(err)
	}
	var pool []Features
	for i := 0; i < 8; i++ {
		pool = append(pool, extractMust(e, article("a", NFL, "Dolphins place two players on IR", "The Miami Dolphins placed wide receiver Malik Washington and safety Ronnie Harrison Jr. on injured reserve.")))
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = e.Cluster(pool)
	}
}
