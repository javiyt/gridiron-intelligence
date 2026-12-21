// Command corpusgate is the corpus regression gate (ticket #102): it runs
// the extraction, pairwise matching and story-grouping pipeline over a
// committed evaluation corpus, split by split, and compares the confusion
// counts of every scored axis — overall, by competition and by rule family —
// against a committed baseline. Any axis that moved is reported with its
// split, section and family or competition named in the key, and the command
// exits non-zero.
//
// The command is fully offline: it reads the corpus from disk, never touches
// the network, and CI runs it with GOPROXY=off. The gate decision is a pure
// function of the counts and never reads the clock; the per-split wall-clock
// it prints is a measurement record for the budget documentation, emitted on
// stderr so the machine-readable JSON on stdout stays byte-identical across
// runs and machines.
//
// Usage:
//
//	corpusgate -corpus testdata/corpus/scaled-v1.json \
//	  -baseline testdata/eval/scaled-v1.baseline.json
//	corpusgate -corpus ... -baseline ... -update   # re-record the baseline
//
// Tuning policy: the baseline is re-recorded only in the pull request that
// changed the library, so its diff is the reviewed record of the change.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	gridironintelligence "github.com/javiyt/gridiron-intelligence"
	"github.com/javiyt/gridiron-intelligence/internal/catalog"
	"github.com/javiyt/gridiron-intelligence/internal/corpusgate"
	"github.com/javiyt/gridiron-intelligence/internal/eval"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
	"github.com/javiyt/gridiron-intelligence/internal/pipeline"
)

// DefaultSplits is the gated split set: the pinned train/dev/test splits of
// the corpus (ticket #100). "all" is not gated — it is the sum of the three
// and would double every violation.
var DefaultSplits = []string{evalcorpus.SplitTrain, evalcorpus.SplitDev, evalcorpus.SplitTest}

func main() {
	corpusPath := flag.String("corpus", "", "path to the evaluation corpus JSON (required)")
	baselinePath := flag.String("baseline", "", "path to the committed baseline JSON (required unless -update)")
	update := flag.Bool("update", false, "re-record the baseline instead of checking against it")
	asJSON := flag.Bool("json", false, "emit the machine-readable gate result on stdout")
	splits := flag.String("splits", strings.Join(DefaultSplits, ","), "comma-separated splits to gate")
	flag.Parse()
	cp, bp, up, aj, sp := *corpusPath, *baselinePath, *update, *asJSON, *splits
	check(func() error { return run(cp, bp, up, aj, sp) })
}

// gateResult is the machine-readable outcome: one entry per gated split with
// its violations, plus the per-split wall-clock cost of the run.
type gateResult struct {
	Corpus    string         `json:"corpus"`
	Baseline  string         `json:"baseline"`
	Updated   bool           `json:"updated"`
	Splits    []splitResult  `json:"splits"`
	Violation []violationRow `json:"violations,omitempty"`
}

type splitResult struct {
	Split      string `json:"split"`
	Articles   int    `json:"articles"`
	ElapsedMS  int64  `json:"elapsed_ms"`
	AxisCount  int    `json:"axes"`
	Violations int    `json:"violations"`
}

type violationRow struct {
	Split  string            `json:"split"`
	Axis   string            `json:"axis"`
	Want   corpusgate.Counts `json:"baseline"`
	Got    corpusgate.Counts `json:"actual"`
	String string            `json:"message"`
}

func run(corpusPath, baselinePath string, update, asJSON bool, splitsCSV string) error {
	if corpusPath == "" {
		return fmt.Errorf("-corpus is required")
	}
	if baselinePath == "" {
		return fmt.Errorf("-baseline is required")
	}
	corpus, cfg, err := load(corpusPath)
	if err != nil {
		return err
	}

	var baseline corpusgate.Baseline
	if !update {
		baseline, err = corpusgate.LoadBaseline(baselinePath)
		if err != nil {
			return err
		}
	}

	splits := parseSplits(splitsCSV)
	perSplit := map[string]eval.Report{}
	perSplitAxes := map[string]map[string]corpusgate.Counts{}
	var results []splitResult
	var violations []violationRow

	for _, split := range splits {
		start := time.Now()
		res, err := pipeline.Run(pipeline.Options{Corpus: corpus, Config: cfg, Split: split})
		if err != nil {
			return fmt.Errorf("split %s: %w", split, err)
		}
		elapsed := time.Since(start)
		perSplit[split] = res.Report
		axes := corpusgate.Snapshot(res.Report)
		perSplitAxes[split] = axes

		sr := splitResult{
			Split:     split,
			Articles:  countSplitArticles(corpus, split),
			ElapsedMS: elapsed.Milliseconds(),
			AxisCount: len(axes),
		}
		if !update {
			for _, v := range baseline.Check(split, axes) {
				sr.Violations++
				violations = append(violations, violationRow{
					Split: v.Split, Axis: v.Axis, Want: v.Want, Got: v.Got, String: v.String(),
				})
			}
		}
		results = append(results, sr)
	}

	if update {
		b := corpusgate.Build(filepath.Base(corpusPath), perSplit)
		if err := corpusgate.SaveBaseline(baselinePath, b); err != nil {
			return err
		}
	}

	out := gateResult{
		Corpus:   filepath.Base(corpusPath),
		Baseline: filepath.Base(baselinePath),
		Updated:  update,
		Splits:   results,
	}
	if len(violations) > 0 {
		out.Violation = violations
	}

	if asJSON {
		data, err := json.MarshalIndent(out, "", "  ")
		if err != nil {
			return err
		}
		if _, err := os.Stdout.Write(append(data, '\n')); err != nil {
			return err
		}
	} else {
		printHuman(out)
	}

	if len(violations) > 0 {
		return fmt.Errorf("corpus gate failed: %d axis violation(s) — see the report above", len(violations))
	}
	return nil
}

func printHuman(out gateResult) {
	mode := "check"
	if out.Updated {
		mode = "update (baseline re-recorded)"
	}
	fmt.Printf("Corpus gate (%s)\n  corpus=%s baseline=%s\n", mode, out.Corpus, out.Baseline)
	for _, s := range out.Splits {
		fmt.Printf("  split %-5s articles=%-4d axes=%-3d wall-clock=%s violations=%d\n",
			s.Split, s.Articles, s.AxisCount, time.Duration(s.ElapsedMS)*time.Millisecond, s.Violations)
	}
	for _, v := range out.Violation {
		fmt.Printf("  FAIL %s\n", v.String)
	}
	if out.Updated {
		fmt.Println("  baseline written; review the diff — every axis that moved is a reviewed library change")
	}
}

// countSplitArticles counts the corpus articles whose story lands in the
// given split, for the run record only.
func countSplitArticles(corpus evalcorpus.Corpus, split string) int {
	n := 0
	for _, a := range corpus.Articles {
		if evalcorpus.SplitFor(a.StoryID) == split {
			n++
		}
	}
	return n
}

func parseSplits(csv string) []string {
	var out []string
	for _, s := range strings.Split(csv, ",") {
		s = strings.TrimSpace(s)
		if s != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return DefaultSplits
	}
	return out
}

func load(corpusPath string) (evalcorpus.Corpus, gridironintelligence.Config, error) {
	b, err := os.ReadFile(corpusPath) // #nosec G304 -- CLI flag, operator-supplied corpus path
	if err != nil {
		return evalcorpus.Corpus{}, gridironintelligence.Config{}, err
	}
	var corpus evalcorpus.Corpus
	if err := json.Unmarshal(b, &corpus); err != nil {
		return evalcorpus.Corpus{}, gridironintelligence.Config{}, fmt.Errorf("corpus: %w", err)
	}
	catalogCfg, err := catalog.DefaultConfig()
	if err != nil {
		return evalcorpus.Corpus{}, gridironintelligence.Config{}, err
	}
	if err := evalcorpus.Validate(corpus, catalogCfg); err != nil {
		return evalcorpus.Corpus{}, gridironintelligence.Config{}, err
	}
	return corpus, gridironintelligence.DefaultConfig(), nil
}

func check(fn func() error) {
	if err := fn(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
