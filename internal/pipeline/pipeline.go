// Package pipeline is the offline adapter that runs the engine over a labeled
// evaluation corpus and assembles the outputs the metric layer consumes
// (ticket #38).
//
// Both CLIs in this repository (cmd/gireval and cmd/gridiron-intelligence)
// need the same wiring: read a corpus, extract every article, decide every
// labeled pair, group every article and hand the results to eval.Evaluate.
// Keeping that wiring here — rather than copied into each command — is what
// lets the two commands report the same numbers for the same corpus, and it
// keeps the commands themselves thin adapters.
//
// The package is an adapter, not part of the runtime core: it imports the
// engine and the metric layer directly, performs no network access, reads no
// wall clock and holds no state between runs. Extraction, matching and
// grouping remain the engine's deterministic, rule-based work.
package pipeline

import (
	"context"
	"fmt"

	"github.com/javiyt/gridiron-intelligence/internal/calibrate"
	"github.com/javiyt/gridiron-intelligence/internal/diagnostics"
	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/engine"
	"github.com/javiyt/gridiron-intelligence/internal/eval"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
	"github.com/javiyt/gridiron-intelligence/internal/taxonomy"
)

// Options configures one run.
type Options struct {
	// Corpus is the labeled evaluation corpus to run over.
	Corpus evalcorpus.Corpus
	// Config is the configuration the engine is built from.
	Config domain.Config
	// Split restricts the evaluation to one story-level split: all, train,
	// dev or test. An empty split is "all".
	Split string
	// Ctx cancels the run cooperatively. A nil context behaves as
	// context.Background() and yields byte-identical results.
	Ctx context.Context
}

// Result holds the pipeline outputs for one corpus run, alongside the report
// the metric layer produced from them. Callers that need the raw features (the
// calibration sweep does) read Features; callers that need metrics read Report.
type Result struct {
	// Features holds the extracted feature set of every corpus article, keyed
	// by article id.
	Features map[string]domain.Features
	// Decisions holds the pairwise decision of every labeled pair, keyed by
	// eval.PairKey.
	Decisions map[string]domain.Decision
	// Clusters holds the cluster id of every clustered article, keyed by
	// article id.
	Clusters map[string]string
	// Report is the metric report for the requested split.
	Report eval.Report
	// Engine is the engine the run used, so callers can read its limits,
	// configuration version and provenance record.
	Engine *engine.Engine
}

// Run extracts, matches and groups every article of the corpus and evaluates
// the result. It is fully offline and deterministic: the same corpus,
// configuration and split always produce the same Run.
func Run(opts Options) (Result, error) {
	ctx := opts.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	split := opts.Split
	if split == "" {
		split = "all"
	}
	switch split {
	case "all", "train", "dev", "test":
	default:
		return Result{}, fmt.Errorf("unknown split %q", split)
	}
	e, err := engine.New(opts.Config)
	if err != nil {
		return Result{}, err
	}
	feats := make(map[string]domain.Features, len(opts.Corpus.Articles))
	ordered := make([]domain.Features, 0, len(opts.Corpus.Articles))
	for _, a := range opts.Corpus.Articles {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		f, err := e.ExtractContext(ctx, Article(a))
		if err != nil {
			return Result{}, fmt.Errorf("article %s: %w", a.ID, err)
		}
		feats[a.ID] = f
		ordered = append(ordered, f)
	}
	in := eval.Input{
		Corpus:      opts.Corpus,
		Config:      opts.Config,
		Extracted:   map[string][]domain.Event{},
		Decisions:   map[string]domain.Decision{},
		Clusters:    map[string]string{},
		Diagnostics: map[string][]diagnostics.Diagnostic{},
		Split:       split,
		TaxVersion:  taxonomy.Version,
	}
	for _, a := range opts.Corpus.Articles {
		in.Extracted[a.ID] = feats[a.ID].Events
		in.Diagnostics[a.ID] = feats[a.ID].Diagnostics
	}
	for _, p := range opts.Corpus.Pairs {
		m := e.Match(feats[p.A], feats[p.B])
		in.Decisions[eval.PairKey(p.A, p.B)] = m.Decision
	}
	g, err := e.GroupContext(ctx, ordered)
	if err != nil {
		return Result{}, err
	}
	for _, c := range g.Clusters {
		for _, mem := range c.Members {
			in.Clusters[mem.ArticleID] = c.ID
		}
	}
	return Result{
		Features:  feats,
		Decisions: in.Decisions,
		Clusters:  in.Clusters,
		Report:    eval.Evaluate(in),
		Engine:    e,
	}, nil
}

// Sweep runs the conservative calibration sweep over the features this run
// extracted, under the repository's frozen grid and tuning policy. Tuning only
// ever sees the split it is given ("dev" by convention), never held-out data.
func (r Result) Sweep(cfg domain.Config, corpus evalcorpus.Corpus, split string) (calibrate.SweepReport, error) {
	return calibrate.Sweep(cfg, corpus, r.Features, calibrate.DefaultGrid(), split, taxonomy.Version)
}

// Article converts a corpus article into the article shape the engine takes.
// The corpus source carries the publication time; the engine reads it as the
// article's publication context.
func Article(a evalcorpus.Article) domain.Article {
	return domain.Article{
		ID:          a.ID,
		Competition: domain.Competition(a.Competition),
		URL:         a.Source.URL,
		Title:       a.Title,
		Content:     a.Content,
		PublishedAt: a.Source.PublishedAt,
	}
}
