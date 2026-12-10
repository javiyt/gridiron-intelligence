// Package calibrate tunes matching configuration against measured
// evaluation errors (ticket #33, ARCHITECTURE.md B10).
//
// Calibration is a pure, offline sweep: for each configuration point the
// caller supplies, the sweep re-runs pairwise matching and story grouping
// over the corpus articles whose features it is given (extraction is
// configuration-independent for the swept knobs, so features are computed
// once and reused), scores the result with eval.Evaluate, and applies a
// conservative selection policy.
//
// Policy ("avoid incorrect automatic story merges first"):
//
//  1. A configuration point is REJECTED if it produces any false
//     automatic merge: a pairwise false positive (non-same-story pair
//     decided duplicate/same_story) or a cluster false merge.
//  2. Among accepted points the winner maximizes cluster F1, then
//     pairwise F1, then the deviation from the base configuration
//     (smallest first). Ties resolve by the point's position in the
//     caller's grid — deterministic for a fixed grid.
//
// The sweep never invents rules: it only selects among explicitly
// enumerated configuration points, and the caller freezes the winner
// before evaluating held-out data. No network, no persistence, no clock.
package calibrate

import (
	"sort"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/engine"
	"github.com/javiyt/gridiron-intelligence/internal/eval"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
)

// DefaultGrid is the explicit, enumerated calibration grid the CLI sweeps:
// five text thresholds around the documented default (0.45) crossed with
// three windows around the default (48h). Points equal to the base values
// are included so the default configuration always competes.
func DefaultGrid() []Point {
	return []Point{
		{"default", 0, 0},
		{"text-0.35", 0.35, 0},
		{"text-0.40", 0.40, 0},
		{"text-0.50", 0.50, 0},
		{"text-0.55", 0.55, 0},
		{"window-24h", 0, 24},
		{"window-72h", 0, 72},
	}
}

// Point is one configuration candidate in the sweep grid.
type Point struct {
	Label         string  `json:"label"`
	TextThreshold float64 `json:"text_threshold"`
	WindowHours   int     `json:"window_hours"`
}

// ConfigPoint reports how a configuration point scored and whether the
// conservative policy accepted it.
type ConfigPoint struct {
	Point    `json:"point"`
	Accepted bool        `json:"accepted"`
	Rejects  []string    `json:"rejects,omitempty"`
	Report   eval.Report `json:"report"`
}

// SweepReport is the deterministic output of a calibration sweep.
type SweepReport struct {
	Base       string         `json:"base"`
	Split      string         `json:"split"`
	TaxVersion string         `json:"taxonomy_version"`
	Points     []ConfigPoint  `json:"points"`
	Accepted   []string       `json:"accepted_labels"`
	Winner     string         `json:"winner"`
	WinnerCfg  *domain.Config `json:"winner_config,omitempty"`
}

// Sweep evaluates every grid point on the given split with the base
// configuration's extracted features and returns the deterministic
// selection. The features must have been produced with the base
// configuration (the swept knobs — text threshold and window — do not
// affect extraction).
func Sweep(base domain.Config, corpus evalcorpus.Corpus, feats map[string]domain.Features, points []Point, split, taxVersion string) (SweepReport, error) {
	rep := SweepReport{Base: "default", Split: split, TaxVersion: taxVersion, Points: []ConfigPoint{}}
	best := -1
	bestKey := cmpKey{}
	for i, p := range points {
		cfg := base
		if p.TextThreshold > 0 {
			cfg.TextThreshold = p.TextThreshold
		}
		if p.WindowHours > 0 {
			cfg.WindowHours = p.WindowHours
		}
		cp := ConfigPoint{Point: p}
		report, err := run(cfg, corpus, feats, split, taxVersion)
		if err != nil {
			return rep, err
		}
		cp.Report = report
		if report.Pairwise.Overall.FP > 0 {
			cp.Rejects = append(cp.Rejects, "pairwise false merge")
		}
		if len(report.Cluster.Overall.FalseMerges) > 0 {
			cp.Rejects = append(cp.Rejects, "cluster false merge")
		}
		cp.Accepted = len(cp.Rejects) == 0
		if cp.Accepted {
			key := cmpKey{
				clusterF1: report.Cluster.Overall.F1,
				pairF1:    report.Pairwise.Overall.F1,
				dev:       deviation(base, p),
				order:     i,
			}
			if best < 0 || better(key, bestKey) {
				best = i
				bestKey = key
			}
		}
		if cp.Accepted {
			rep.Accepted = append(rep.Accepted, p.Label)
		}
		rep.Points = append(rep.Points, cp)
	}
	if best >= 0 {
		rep.Winner = points[best].Label
		cfg := base
		if points[best].TextThreshold > 0 {
			cfg.TextThreshold = points[best].TextThreshold
		}
		if points[best].WindowHours > 0 {
			cfg.WindowHours = points[best].WindowHours
		}
		rep.WinnerCfg = &cfg
	}
	return rep, nil
}

type cmpKey struct {
	clusterF1 *float64
	pairF1    *float64
	dev       float64
	order     int
}

// better reports whether a wins over b: higher cluster F1 (undefined F1
// sorts last), then higher pairwise F1, then smaller deviation, then grid
// order.
func better(a, b cmpKey) bool {
	af, bf := f1(a.clusterF1), f1(b.clusterF1)
	if af != bf {
		return af > bf
	}
	ap, bp := f1(a.pairF1), f1(b.pairF1)
	if ap != bp {
		return ap > bp
	}
	if a.dev != b.dev {
		return a.dev < b.dev
	}
	return a.order < b.order
}

func f1(p *float64) float64 {
	if p == nil {
		return -1
	}
	return *p
}

func deviation(base domain.Config, p Point) float64 {
	d := 0.0
	if p.TextThreshold > 0 {
		d += abs(p.TextThreshold - base.TextThreshold)
	}
	if p.WindowHours > 0 {
		d += abs(float64(p.WindowHours-base.WindowHours)) / 1000
	}
	return d
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

// run executes the pipeline stages that depend on the swept knobs over the
// given features and scores them with eval.Evaluate.
func run(cfg domain.Config, corpus evalcorpus.Corpus, feats map[string]domain.Features, split, taxVersion string) (eval.Report, error) {
	in := eval.Input{
		Corpus:     corpus,
		Config:     cfg,
		Extracted:  map[string][]domain.Event{},
		Decisions:  map[string]domain.Decision{},
		Clusters:   map[string]string{},
		Split:      split,
		TaxVersion: taxVersion,
	}
	for id, f := range feats {
		in.Extracted[id] = f.Events
	}
	e, err := engine.New(cfg)
	if err != nil {
		return eval.Report{}, err
	}
	for _, p := range corpus.Pairs {
		m := e.Match(feats[p.A], feats[p.B])
		in.Decisions[eval.PairKey(p.A, p.B)] = m.Decision
	}
	ids := make([]string, 0, len(feats))
	for id := range feats {
		ids = append(ids, id)
	}
	// Deterministic feature order for grouping.
	sort.Strings(ids)
	fs := make([]domain.Features, 0, len(ids))
	for _, id := range ids {
		fs = append(fs, feats[id])
	}
	g := e.Group(fs)
	for _, c := range g.Clusters {
		for _, mem := range c.Members {
			in.Clusters[mem.ArticleID] = c.ID
		}
	}
	return eval.Evaluate(in), nil
}
