package pipeline_test

// Direct tests for the shared offline adapter (ticket #38). The CLI-level
// behaviour is covered by cli38_test.go in the root package; these tests cover
// the adapter itself, because both commands depend on it and a silent change
// here would move both commands' numbers at once.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/catalog"
	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/eval"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
	"github.com/javiyt/gridiron-intelligence/internal/pipeline"
	"github.com/javiyt/gridiron-intelligence/internal/taxonomy"
	"github.com/javiyt/gridiron-intelligence/internal/validation"
)

// t38Corpus loads and validates the shipped evaluation corpus.
func t38Corpus(t *testing.T) evalcorpus.Corpus {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "corpus", "corpus.json"))
	if err != nil {
		t.Fatalf("reading corpus: %v", err)
	}
	var c evalcorpus.Corpus
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatalf("decoding corpus: %v", err)
	}
	if err := evalcorpus.Validate(c, t38Config(t)); err != nil {
		t.Fatalf("validating corpus: %v", err)
	}
	return c
}

func t38Config(t *testing.T) domain.Config {
	t.Helper()
	cfg, err := catalog.DefaultConfig()
	if err != nil {
		t.Fatalf("default config: %v", err)
	}
	return cfg
}

func TestT38RunProducesEveryOutputTheMetricLayerConsumes(t *testing.T) {
	corpus := t38Corpus(t)
	res, err := pipeline.Run(pipeline.Options{Corpus: corpus, Config: t38Config(t)})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(res.Features) != len(corpus.Articles) {
		t.Errorf("features = %d, want one per article (%d)", len(res.Features), len(corpus.Articles))
	}
	if len(res.Decisions) != len(corpus.Pairs) {
		t.Errorf("decisions = %d, want one per labeled pair (%d)", len(res.Decisions), len(corpus.Pairs))
	}
	if len(res.Clusters) != len(corpus.Articles) {
		t.Errorf("cluster assignments = %d, want one per article (%d)", len(res.Clusters), len(corpus.Articles))
	}
	for id, c := range res.Clusters {
		if c == "" {
			t.Errorf("article %s has no cluster id", id)
		}
	}
	for key, d := range res.Decisions {
		if d == "" {
			t.Errorf("pair %s has no decision", key)
		}
	}
	if res.Engine == nil {
		t.Fatal("the result carries no engine, so its limits and provenance are unreadable")
	}
	// The engine reports the limits it actually resolved, not the raw ones the
	// caller may have left partially unset.
	if res.Engine.Limits() != t38Config(t).Limits.Resolve() {
		t.Errorf("engine limits = %+v, want the resolved %+v", res.Engine.Limits(), t38Config(t).Limits.Resolve())
	}
	if res.Engine.ConfigVersion() != domain.SupportedConfigVersion {
		t.Errorf("config version = %q, want %q", res.Engine.ConfigVersion(), domain.SupportedConfigVersion)
	}
}

func TestT38ReportCarriesTheRunVersions(t *testing.T) {
	res, err := pipeline.Run(pipeline.Options{Corpus: t38Corpus(t), Config: t38Config(t), Split: "all"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Report.Meta.TaxonomyVersion != taxonomy.Version {
		t.Errorf("taxonomy version = %q, want %q", res.Report.Meta.TaxonomyVersion, taxonomy.Version)
	}
	if res.Report.Meta.ConfigSHA256 == "" {
		t.Error("the report records no configuration digest")
	}
	if res.Report.Meta.CorpusVersion == "" {
		t.Error("the report records no corpus version")
	}
	if res.Report.Meta.Split != "all" {
		t.Errorf("split = %q, want all", res.Report.Meta.Split)
	}
}

func TestT38RunIsDeterministic(t *testing.T) {
	corpus := t38Corpus(t)
	first, err := pipeline.Run(pipeline.Options{Corpus: corpus, Config: t38Config(t), Split: "all"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	second, err := pipeline.Run(pipeline.Options{Corpus: corpus, Config: t38Config(t), Split: "all"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	a, err := json.Marshal(first.Report)
	if err != nil {
		t.Fatalf("marshalling first report: %v", err)
	}
	b, err := json.Marshal(second.Report)
	if err != nil {
		t.Fatalf("marshalling second report: %v", err)
	}
	if string(a) != string(b) {
		t.Error("two runs over the same corpus produced different reports")
	}
	if first.Engine.Provenance().ConfigSHA256 != second.Engine.Provenance().ConfigSHA256 {
		t.Error("two runs recorded different configuration digests")
	}
}

func TestT38EmptySplitMeansAll(t *testing.T) {
	corpus := t38Corpus(t)
	empty, err := pipeline.Run(pipeline.Options{Corpus: corpus, Config: t38Config(t)})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	all, err := pipeline.Run(pipeline.Options{Corpus: corpus, Config: t38Config(t), Split: "all"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	a, _ := json.Marshal(empty.Report)
	b, _ := json.Marshal(all.Report)
	if string(a) != string(b) {
		t.Error(`an empty split does not behave as "all"`)
	}
}

func TestT38UnknownSplitIsRefused(t *testing.T) {
	_, err := pipeline.Run(pipeline.Options{Corpus: t38Corpus(t), Config: t38Config(t), Split: "holdout"})
	if err == nil {
		t.Fatal("an unknown split was accepted")
	}
	if !strings.Contains(err.Error(), "holdout") {
		t.Errorf("error = %q, want it to name the split", err)
	}
}

func TestT38SplitRestrictsTheEvaluatedStories(t *testing.T) {
	corpus := t38Corpus(t)
	inTrain := map[string]bool{}
	inTest := map[string]bool{}
	for _, a := range corpus.Articles {
		switch evalcorpus.SplitFor(a.StoryID) {
		case "train":
			inTrain[a.StoryID] = true
		case "test":
			inTest[a.StoryID] = true
		}
	}
	if len(inTrain) == 0 || len(inTest) == 0 {
		t.Skipf("corpus has no train (%d) or test (%d) stories", len(inTrain), len(inTest))
	}
	res, err := pipeline.Run(pipeline.Options{Corpus: corpus, Config: t38Config(t), Split: "train"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// A tuning split must never contain held-out stories: the adapter honours
	// the split the caller asked for.
	if got := res.Report.Meta.Split; got != "train" {
		t.Errorf("report split = %q, want train", got)
	}
	for _, p := range corpus.Pairs {
		if inTest[p.A] || inTest[p.B] {
			continue
		}
		if _, ok := res.Decisions[eval.PairKey(p.A, p.B)]; !ok {
			t.Errorf("train split is missing the non-held-out pair %s/%s", p.A, p.B)
		}
	}
	// Every corpus article is still extracted: the features are the raw output
	// the calibration sweep needs, and the sweep must see the whole corpus.
	if len(res.Features) != len(corpus.Articles) {
		t.Errorf("features = %d, want the whole corpus (%d)", len(res.Features), len(corpus.Articles))
	}
}

func TestT38CancellationStopsTheRun(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := pipeline.Run(pipeline.Options{Corpus: t38Corpus(t), Config: t38Config(t), Ctx: ctx})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
}

func TestT38LimitsAreRejectionsNotTruncations(t *testing.T) {
	cfg := t38Config(t)
	cfg.Limits.MaxBatchArticles = 1
	_, err := pipeline.Run(pipeline.Options{Corpus: t38Corpus(t), Config: cfg})
	if err == nil {
		t.Fatal("a batch over the configured bound was accepted")
	}
	if !errors.Is(err, validation.ErrLimitExceeded) {
		t.Errorf("error = %v, want it to satisfy errors.Is(ErrLimitExceeded)", err)
	}
}

func TestT38InvalidConfigIsRefused(t *testing.T) {
	cfg := t38Config(t)
	cfg.WindowHours = 0
	if _, err := pipeline.Run(pipeline.Options{Corpus: t38Corpus(t), Config: cfg}); err == nil {
		t.Fatal("an invalid configuration was accepted")
	}
}

func TestT38SweepSeesTheWholeCorpusAndOnlyTheGivenSplit(t *testing.T) {
	corpus := t38Corpus(t)
	res, err := pipeline.Run(pipeline.Options{Corpus: corpus, Config: t38Config(t)})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	report, err := res.Sweep(t38Config(t), corpus, "dev")
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if len(report.Points) == 0 {
		t.Fatal("the sweep evaluated no configuration points")
	}
	if report.Split != "dev" {
		t.Errorf("sweep split = %q, want dev", report.Split)
	}
	if report.TaxVersion != taxonomy.Version {
		t.Errorf("sweep taxonomy version = %q, want %q", report.TaxVersion, taxonomy.Version)
	}
	if report.Winner == "" {
		t.Error("the sweep froze no winner")
	}
	if report.WinnerCfg == nil {
		t.Error("the sweep froze a winner label but no configuration")
	}
	// The sweep is a pure function of the features it is given, so running it
	// twice over the same inputs must agree.
	again, err := res.Sweep(t38Config(t), corpus, "dev")
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if report.Winner != again.Winner {
		t.Errorf("two sweeps froze different configurations: %q vs %q", report.Winner, again.Winner)
	}
}

func TestT38ArticleConversion(t *testing.T) {
	corpus := t38Corpus(t)
	got := pipeline.Article(corpus.Articles[0])
	want := corpus.Articles[0]
	if got.ID != want.ID {
		t.Errorf("id = %q, want %q", got.ID, want.ID)
	}
	if string(got.Competition) != string(want.Competition) {
		t.Errorf("competition = %q, want %q", got.Competition, want.Competition)
	}
	if got.Title != want.Title || got.Content != want.Content {
		t.Error("title or content was not carried across")
	}
	if !got.PublishedAt.Equal(want.Source.PublishedAt) {
		t.Errorf("published_at = %v, want %v", got.PublishedAt, want.Source.PublishedAt)
	}
	if got.URL != want.Source.URL {
		t.Errorf("url = %q, want %q", got.URL, want.Source.URL)
	}
}
