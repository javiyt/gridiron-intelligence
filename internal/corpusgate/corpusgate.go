// Package corpusgate pins the library's evaluation metrics on a committed
// corpus to a reviewed baseline, so a corpus regression fails CI on the
// axis it happened on (ticket #102).
//
// The gate is deliberately strict: the baseline records the confusion counts
// (tp/fp/fn/tn) of every scored axis — overall, by competition and by rule
// family — and ANY change to those counts is a violation, regression or
// improvement alike. A baseline only moves through an explicit `-update` in
// the same pull request that changed the library, so the diff of the baseline
// file is the reviewed record of what the change did to every axis.
//
// Counts, not ratios: precision and recall are derived from the counts and
// are integer-valued on corpora of this size, so comparing counts is exactly
// as informative and stays deterministic across machines — no floating point
// enters the gate at all.
//
// The package is build-time tooling, not library machinery: nothing in the
// runtime core imports it, and it reads the wall clock only to report the
// cost of each split — timing never reaches the gate decision or the
// baseline document.
package corpusgate

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/javiyt/gridiron-intelligence/internal/eval"
)

// Version names the shape of the baseline document. It moves when the axis
// set or the stored fields change, so an old baseline is rejected rather
// than silently compared against a new shape.
const Version = "1"

// Counts is the confusion block of one scored axis. TN is only meaningful
// for the pairwise section (true negatives need a negative gold label); it
// serializes away elsewhere.
type Counts struct {
	TP int `json:"tp"`
	FP int `json:"fp"`
	FN int `json:"fn"`
	TN int `json:"tn,omitempty"`
}

// Baseline is the committed document the gate compares against. The axis
// map is keyed by "<section>.<scope>[.<matching>]", for example
// "extraction.overall.exact", "extraction.by_family.roster_transaction.exact"
// or "cluster.by_league.CFL": the key is what names the family or the
// competition at fault when the gate fails.
type Baseline struct {
	Version   string                       `json:"version"`
	Corpus    string                       `json:"corpus"`
	Taxonomy  string                       `json:"taxonomy_version"`
	ConfigSHA string                       `json:"config_sha256"`
	PerSplit  map[string]map[string]Counts `json:"splits"`
}

// Violation is one axis whose counts moved away from the baseline.
type Violation struct {
	Split string `json:"split"`
	Axis  string `json:"axis"`
	Want  Counts `json:"baseline"`
	Got   Counts `json:"actual"`
}

// String names the split, the section, the family or competition, and both
// count blocks, so a failing CI log points at the axis to triage without
// re-running anything.
func (v Violation) String() string {
	return fmt.Sprintf("split %s: %s changed: baseline tp=%d fp=%d fn=%d%s, actual tp=%d fp=%d fn=%d%s",
		v.Split, v.Axis,
		v.Want.TP, v.Want.FP, v.Want.FN, tnSuffix(v.Want),
		v.Got.TP, v.Got.FP, v.Got.FN, tnSuffix(v.Got))
}

func tnSuffix(c Counts) string {
	if c.TN == 0 {
		return ""
	}
	return fmt.Sprintf(" tn=%d", c.TN)
}

// Violations compares an actual axis set against the baseline and returns
// every axis that moved — never stopping at the first, because a triage needs
// the whole picture in one run. Axes present only on one side (an axis the
// baseline recorded that vanished, or a new one) are violations too.
func Violations(base map[string]Counts, got map[string]Counts) []Violation {
	keys := make([]string, 0, len(base)+len(got))
	seen := map[string]bool{}
	for k := range base {
		keys = append(keys, k)
		seen[k] = true
	}
	for k := range got {
		if !seen[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var out []Violation
	for _, k := range keys {
		w, wok := base[k]
		g, gok := got[k]
		if !wok {
			out = append(out, Violation{Axis: k, Got: g})
			continue
		}
		if !gok {
			out = append(out, Violation{Axis: k, Want: w})
			continue
		}
		if w != g {
			out = append(out, Violation{Axis: k, Want: w, Got: g})
		}
	}
	return out
}

// Snapshot flattens one eval.Report into the axis→counts map the baseline
// stores. Every scored section contributes its overall, by-league and
// by-family axes; the per-action extraction breakdown is deliberately not
// gated (it is triage detail, and gating it would double every rule-family
// axis), but the enumerated errors stay in the human report for triage.
func Snapshot(rep eval.Report) map[string]Counts {
	axes := map[string]map[string]Counts{
		"extraction":  {},
		"pairwise":    {},
		"cluster":     {},
		"diagnostics": {},
		"spans":       {},
	}
	add := func(section, scope string, c eval.Metrics) {
		axes[section][scope] = Counts{TP: c.TP, FP: c.FP, FN: c.FN}
	}
	addPair := func(section, scope string, c eval.PairCounts) {
		axes[section][scope] = Counts{TP: c.TP, FP: c.FP, FN: c.FN, TN: c.TN}
	}

	add("extraction", "overall.exact", rep.Extraction.Overall.Exact)
	add("extraction", "overall.partial", rep.Extraction.Overall.Partial)
	for lg, s := range rep.Extraction.ByLeague {
		add("extraction", "by_league."+lg+".exact", s.Exact)
		add("extraction", "by_league."+lg+".partial", s.Partial)
	}
	for fm, s := range rep.Extraction.ByFamily {
		add("extraction", "by_family."+fm+".exact", s.Exact)
		add("extraction", "by_family."+fm+".partial", s.Partial)
	}

	addPair("pairwise", "overall", rep.Pairwise.Overall.PairCounts)
	for lg, s := range rep.Pairwise.ByLeague {
		addPair("pairwise", "by_league."+lg, s.PairCounts)
	}
	for fm, s := range rep.Pairwise.ByFamily {
		addPair("pairwise", "by_family."+fm, s.PairCounts)
	}

	add("cluster", "overall", rep.Cluster.Overall.Metrics)
	for lg, s := range rep.Cluster.ByLeague {
		add("cluster", "by_league."+lg, s.Metrics)
	}
	for fm, s := range rep.Cluster.ByFamily {
		add("cluster", "by_family."+fm, s.Metrics)
	}

	add("diagnostics", "overall", rep.Diagnostics.Overall)
	for lg, m := range rep.Diagnostics.ByLeague {
		add("diagnostics", "by_league."+lg, m)
	}
	for fm, m := range rep.Diagnostics.ByFamily {
		add("diagnostics", "by_family."+fm, m)
	}

	add("spans", "overall", rep.Spans.Overall)
	for lg, m := range rep.Spans.ByLeague {
		add("spans", "by_league."+lg, m)
	}
	for fm, m := range rep.Spans.ByFamily {
		add("spans", "by_family."+fm, m)
	}

	out := make(map[string]Counts)
	for section, scopes := range axes {
		for scope, c := range scopes {
			out[section+"."+scope] = c
		}
	}
	return out
}

// Build assembles a whole baseline: one snapshot per split, plus the document
// metadata (corpus name, taxonomy version and configuration digest) recorded
// from the reports. The metadata is a diagnostic record, not a gate input —
// the gate compares counts only.
func Build(corpusName string, perSplit map[string]eval.Report) Baseline {
	b := Baseline{
		Version:  Version,
		Corpus:   corpusName,
		PerSplit: map[string]map[string]Counts{},
	}
	for split, rep := range perSplit {
		b.PerSplit[split] = Snapshot(rep)
		if b.Taxonomy == "" {
			b.Taxonomy = rep.Meta.TaxonomyVersion
			b.ConfigSHA = rep.Meta.ConfigSHA256
		}
	}
	return b
}

// Check compares one split's actual axes against the baseline and returns
// every violation it finds. A missing split is a violation shape of its own
// so a renamed or dropped split fails instead of passing vacuously.
func (b Baseline) Check(split string, got map[string]Counts) []Violation {
	base, ok := b.PerSplit[split]
	if !ok {
		return []Violation{{Split: split, Axis: "<split missing from baseline>"}}
	}
	vs := Violations(base, got)
	for i := range vs {
		vs[i].Split = split
	}
	return vs
}

// LoadBaseline reads and validates a committed baseline document. It fails
// closed on a missing file, malformed JSON, an unknown document version, an
// empty corpus name or an empty split set: a baseline that cannot be read is
// a failure, never a pass.
func LoadBaseline(path string) (Baseline, error) {
	raw, err := os.ReadFile(path) // #nosec G304 -- caller-supplied baseline path
	if err != nil {
		return Baseline{}, err
	}
	var b Baseline
	if err := json.Unmarshal(raw, &b); err != nil {
		return Baseline{}, fmt.Errorf("baseline %s: %w", path, err)
	}
	if b.Version != Version {
		return Baseline{}, fmt.Errorf("baseline %s: version %q, this gate reads version %q", path, b.Version, Version)
	}
	if b.Corpus == "" {
		return Baseline{}, fmt.Errorf("baseline %s: no corpus recorded", path)
	}
	if len(b.PerSplit) == 0 {
		return Baseline{}, fmt.Errorf("baseline %s: no splits recorded", path)
	}
	for split, axes := range b.PerSplit {
		if strings.TrimSpace(split) == "" {
			return Baseline{}, fmt.Errorf("baseline %s: empty split name", path)
		}
		if len(axes) == 0 {
			return Baseline{}, fmt.Errorf("baseline %s: split %s records no axes", path, split)
		}
	}
	return b, nil
}

// SaveBaseline writes the document in its canonical byte form: two-space
// indented JSON with sorted keys (Go's map ordering) and a trailing newline,
// so regenerating an unchanged baseline is byte-identical.
func SaveBaseline(path string, b Baseline) error {
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	// 0600: baseline documents are tooling output, not public data; the
	// committed form is what matters (canonical bytes, pinned by test).
	return os.WriteFile(path, data, 0o600)
}
