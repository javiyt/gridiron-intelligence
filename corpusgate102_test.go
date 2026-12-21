package gridironintelligence

// Ticket #102: the corpus regression gate. These tests pin the committed
// baselines (testdata/corpus/*.baseline.json) to the pipeline's current
// output over every gated split, so a stale baseline fails locally with the
// same message CI prints, and they assert the gate's failure shape: a moved
// count is reported with the family or competition named in the axis key.
//
// The runs are the same pipeline runs the CI corpus job performs, offline
// (no network, no clock in the gate decision), and the counts they compare
// are integers — the gate is deterministic across runs and machines.

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/corpusgate"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
	"github.com/javiyt/gridiron-intelligence/internal/pipeline"
)

// t102CorpusGates are the corpora the CI corpus job gates, with their
// committed baselines. synthetic-v1.json is the #100 scaled corpus with the
// pinned splits #103 tunes and reports on; scaled-v1.json is the 16-article
// reconstructed batch whose misses drive the #103 fixes.
var t102CorpusGates = []struct {
	corpus   string
	baseline string
}{
	{"testdata/corpus/synthetic-v1.json", "testdata/eval/synthetic-v1.baseline.json"},
	{"testdata/corpus/scaled-v1.json", "testdata/eval/scaled-v1.baseline.json"},
}

// TestT102CommittedBaselinesAreCurrent regenerates the gate for every split
// of every gated corpus and fails if any axis moved away from the committed
// baseline. The failure message names the axis — the family or competition
// is in the key — and points at the -update command that re-records it.
func TestT102CommittedBaselinesAreCurrent(t *testing.T) {
	cfg := DefaultConfig()
	for _, g := range t102CorpusGates {
		base, err := corpusgate.LoadBaseline(g.baseline)
		if err != nil {
			t.Errorf("%s: %v", g.baseline, err)
			continue
		}
		corpus := t102LoadCorpus(t, g.corpus)
		for _, split := range []string{evalcorpus.SplitTrain, evalcorpus.SplitDev, evalcorpus.SplitTest} {
			res, err := pipeline.Run(pipeline.Options{Corpus: corpus, Config: cfg, Split: split})
			if err != nil {
				t.Fatalf("%s split %s: %v", g.corpus, split, err)
			}
			for _, v := range base.Check(split, corpusgate.Snapshot(res.Report)) {
				t.Errorf("%s baseline is stale — %s\nregenerate with: go run ./cmd/corpusgate -corpus %s -baseline %s -update",
					g.baseline, v.String(), g.corpus, g.baseline)
			}
		}
	}
}

// t102LoadCorpus reads one gated corpus document from disk.
func t102LoadCorpus(t *testing.T, path string) evalcorpus.Corpus {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	var c evalcorpus.Corpus
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatalf("parsing %s: %v", path, err)
	}
	return c
}

// TestT102GateNamesTheAxisAtFault is the acceptance property of the gate:
// moving one count produces a violation whose message names the split, the
// section and the family or competition at fault — not just a red job.
func TestT102GateNamesTheAxisAtFault(t *testing.T) {
	base, err := corpusgate.LoadBaseline("testdata/eval/scaled-v1.baseline.json")
	if err != nil {
		t.Fatalf("loading baseline: %v", err)
	}
	// A regression of the exact shape the corpus surfaced before #103: the
	// roster_transaction family losing true positives to false positives.
	moved := map[string]corpusgate.Counts{
		"extraction.overall.exact":                      {TP: 0, FP: 9, FN: 14},
		"extraction.by_family.roster_transaction.exact": {TP: 0, FP: 7, FN: 5},
		"extraction.by_league.CFL.exact":                {TP: 1, FP: 4, FN: 7},
	}
	vs := base.Check("train", moved)
	if len(vs) == 0 {
		t.Fatal("moved counts produced no violations")
	}
	joined := ""
	for _, v := range vs {
		joined += v.String() + "\n"
	}
	for _, want := range []string{"split train", "roster_transaction", "CFL"} {
		if !strings.Contains(joined, want) {
			t.Errorf("violation report does not mention %q:\n%s", want, joined)
		}
	}
}
