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
	"github.com/javiyt/gridiron-intelligence/internal/eval"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
	"github.com/javiyt/gridiron-intelligence/internal/taxonomy"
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
	e, err := gridironintelligence.New(cfg)
	if err != nil {
		return calibrate.SweepReport{}, err
	}
	feats := map[string]gridironintelligence.Features{}
	for _, a := range corpus.Articles {
		f, err := e.Extract(toArticle(a))
		if err != nil {
			return calibrate.SweepReport{}, fmt.Errorf("article %s: %w", a.ID, err)
		}
		feats[a.ID] = f
	}
	return calibrate.Sweep(cfg, corpus, feats, calibrate.DefaultGrid(), "dev", taxonomy.Version)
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
	if err := evalcorpus.Validate(corpus); err != nil {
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
	switch split {
	case "all", "train", "dev", "test":
	default:
		return eval.Report{}, fmt.Errorf("unknown split %q", split)
	}
	e, err := gridironintelligence.New(cfg)
	if err != nil {
		return eval.Report{}, err
	}
	in := eval.Input{
		Corpus:     corpus,
		Config:     cfg,
		Extracted:  map[string][]gridironintelligence.Event{},
		Decisions:  map[string]gridironintelligence.Decision{},
		Clusters:   map[string]string{},
		Split:      split,
		TaxVersion: taxonomy.Version,
	}
	for _, a := range corpus.Articles {
		f, err := e.Extract(toArticle(a))
		if err != nil {
			return eval.Report{}, fmt.Errorf("article %s: %w", a.ID, err)
		}
		in.Extracted[a.ID] = f.Events
	}
	for _, p := range corpus.Pairs {
		m := e.Match(inFeat(in, p.A), inFeat(in, p.B))
		in.Decisions[eval.PairKey(p.A, p.B)] = m.Decision
	}
	feats := make([]gridironintelligence.Features, 0, len(corpus.Articles))
	for _, a := range corpus.Articles {
		feats = append(feats, inFeat(in, a.ID))
	}
	g := e.Group(feats)
	for _, c := range g.Clusters {
		for _, m := range c.Members {
			in.Clusters[m.ArticleID] = c.ID
		}
	}
	return eval.Evaluate(in), nil
}

func toArticle(a evalcorpus.Article) gridironintelligence.Article {
	return gridironintelligence.Article{
		ID:          a.ID,
		Competition: gridironintelligence.Competition(a.Competition),
		URL:         a.Source.URL,
		Title:       a.Title,
		Content:     a.Content,
		PublishedAt: a.Source.PublishedAt,
	}
}

func inFeat(in eval.Input, id string) gridironintelligence.Features {
	return gridironintelligence.Features{
		Article: toArticle(findArticle(in.Corpus, id)),
		Events:  in.Extracted[id],
	}
}

func findArticle(c evalcorpus.Corpus, id string) evalcorpus.Article {
	for _, a := range c.Articles {
		if a.ID == id {
			return a
		}
	}
	return evalcorpus.Article{ID: id}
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
