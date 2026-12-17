// Command gireval is the offline evaluation CLI (ticket #32): it runs the
// extraction, pairwise matching and story-grouping pipeline over the
// labeled evaluation corpus and reports precision/recall/F1, confusion
// counts, false merges and missed matches by league and family, plus
// aggregate metrics — as machine-readable JSON (-json) or a human summary.
//
// The CLI is fully offline: it reads the corpus from disk, never touches
// the network, and produces byte-identical reports for identical inputs.
// It records the corpus, fingerprint, taxonomy and configuration versions
// in every report and applies no release thresholds: thresholds are only
// set once a baseline exists (see testdata/eval/baseline.json).
//
// Usage:
//
//	gireval -corpus testdata/corpus/corpus.json [-split all|train|dev|test] [-json] [-out report.json]
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	gridironintelligence "github.com/javiyt/gridiron-intelligence"
	"github.com/javiyt/gridiron-intelligence/internal/calibrate"
	"github.com/javiyt/gridiron-intelligence/internal/catalog"
	"github.com/javiyt/gridiron-intelligence/internal/eval"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
	"github.com/javiyt/gridiron-intelligence/internal/pipeline"
)

func main() {
	corpusPath := flag.String("corpus", "", "path to the evaluation corpus JSON (required)")
	split := flag.String("split", "all", "evaluation split: all, train, dev or test")
	asJSON := flag.Bool("json", false, "emit the machine-readable JSON report")
	out := flag.String("out", "", "optional file to write the report to (stdout by default)")
	configPath := flag.String("config", "", "optional full JSON configuration")
	sweep := flag.Bool("calibrate", false, "run the conservative calibration sweep over the dev split instead of evaluating")
	flag.Parse()
	check(func() error {
		if *sweep {
			rep, err := sweepDev(*corpusPath, *configPath)
			if err != nil {
				return err
			}
			b, err := json.MarshalIndent(rep, "", "  ")
			if err != nil {
				return err
			}
			_, err = os.Stdout.Write(append(b, '\n'))
			return err
		}
		rep, err := evaluate(*corpusPath, *split, *configPath)
		if err != nil {
			return err
		}
		return write(*out, *asJSON, rep)
	})
}

// sweepDev runs the conservative calibration sweep on the dev split:
// matching configuration is tuned only on development data; the winner is
// frozen before any held-out evaluation.
func sweepDev(corpusPath, configPath string) (calibrate.SweepReport, error) {
	corpus, cfg, err := load(corpusPath, configPath)
	if err != nil {
		return calibrate.SweepReport{}, err
	}
	// Tuning only ever sees the development split; the winner is frozen before
	// any held-out evaluation.
	res, err := pipeline.Run(pipeline.Options{Corpus: corpus, Config: cfg, Split: "dev"})
	if err != nil {
		return calibrate.SweepReport{}, err
	}
	return res.Sweep(cfg, corpus, "dev")
}

func load(corpusPath, configPath string) (evalcorpus.Corpus, gridironintelligence.Config, error) {
	if corpusPath == "" {
		return evalcorpus.Corpus{}, gridironintelligence.Config{}, fmt.Errorf("-corpus is required")
	}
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
	cfg := gridironintelligence.DefaultConfig()
	if configPath != "" {
		cb, err := os.ReadFile(configPath) // #nosec G304 -- CLI flag, operator-supplied config path
		if err != nil {
			return evalcorpus.Corpus{}, gridironintelligence.Config{}, err
		}
		if err := json.Unmarshal(cb, &cfg); err != nil {
			return evalcorpus.Corpus{}, gridironintelligence.Config{}, fmt.Errorf("config: %w", err)
		}
	}
	return corpus, cfg, nil
}

func evaluate(corpusPath, split, configPath string) (eval.Report, error) {
	corpus, cfg, err := load(corpusPath, configPath)
	if err != nil {
		return eval.Report{}, err
	}
	// The wiring that turns a corpus into pipeline outputs lives in
	// internal/pipeline, so this command and cmd/gridiron-intelligence cannot
	// drift apart (ticket #38).
	res, err := pipeline.Run(pipeline.Options{Corpus: corpus, Config: cfg, Split: split})
	if err != nil {
		return eval.Report{}, err
	}
	return res.Report, nil
}

func write(out string, asJSON bool, rep eval.Report) error {
	var data []byte
	if asJSON {
		b, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			return err
		}
		data = append(b, '\n')
	} else {
		data = []byte(rep.Summary())
	}
	if out != "" {
		return os.WriteFile(out, data, 0o600)
	}
	_, err := os.Stdout.Write(data)
	return err
}

func check(fn func() error) {
	if err := fn(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
