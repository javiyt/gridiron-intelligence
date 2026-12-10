// Package eval computes extraction and matching quality metrics against a
// labeled evaluation corpus (ticket #32, ARCHITECTURE.md B10).
//
// Everything here is a pure function of the corpus, the configuration and
// the pipeline outputs the caller supplies (extracted events, pairwise
// decisions, cluster assignments): the package performs no I/O, spawns no
// goroutines, reads no clock and never fabricates release thresholds.
// Machine-readable output is the same struct rendered as JSON; the human
// summary is derived from it. Determinism: identical inputs always produce
// byte-identical reports.
//
// Metric definitions (documented, hand-checkable):
//
//   - Extraction exact match: an action + person + team triple. Partial
//     match: action + person (team may differ). Matching is one-to-one per
//     article (greedy, deterministic order): every matched predicted event
//     is a TP, every unmatched gold event an FN, every unmatched predicted
//     event an FP. Precision = TP/(TP+FP), Recall = TP/(TP+FN), F1 is their
//     harmonic mean; any zero denominator yields a null (undefined) metric
//     rather than a fabricated 0 or 1.
//   - Pairwise: gold same-story means the pair label is "positive";
//     "partial" pairs are NOT same-story by definition (a partial
//     relationship must never be decided same_story to score), and
//     predicted same-story means the decision is duplicate or same_story.
//     Per pair: TP = gold same and predicted same; FP = predicted same and
//     not gold same; FN = gold same and not predicted same; TN otherwise.
//     An all-negative set therefore has undefined recall and F1 (no gold
//     positives) but a defined precision.
//   - Cluster: co-membership over article pairs. TP = same gold story and
//     same predicted cluster; FP (false merge) = different gold stories in
//     one cluster; FN (missed match) = one gold story split across
//     clusters. Precision/recall/F1 follow the same zero-denominator rule.
//   - Aggregates: micro pools TP/FP/FN across groups; macro averages the
//     per-group F1 over groups with a defined F1. Breakdowns are by league
//     and by annotation family.
package eval

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
	"github.com/javiyt/gridiron-intelligence/internal/matching"
)

// Meta records the versions the report was produced from: corpus schema
// version, fingerprint scheme version, taxonomy version and a SHA-256 of
// the configuration that produced the predictions. There is no timestamp:
// identical inputs must produce identical reports.
type Meta struct {
	CorpusVersion      string `json:"corpus_version"`
	FingerprintVersion string `json:"fingerprint_version"`
	TaxonomyVersion    string `json:"taxonomy_version"`
	ConfigSHA256       string `json:"config_sha256"`
	Split              string `json:"split"`
}

// ConfigSHA256 returns the digest of the configuration's canonical JSON.
func ConfigSHA256(c domain.Config) string {
	b, err := json.Marshal(c)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Metrics is one confusion-count block with derived ratios. A nil ratio
// means undefined (zero denominator) — never a fabricated value.
type Metrics struct {
	TP        int      `json:"tp"`
	FP        int      `json:"fp"`
	FN        int      `json:"fn"`
	Precision *float64 `json:"precision"`
	Recall    *float64 `json:"recall"`
	F1        *float64 `json:"f1"`
}

func newMetrics(tp, fp, fn int) Metrics {
	m := Metrics{TP: tp, FP: fp, FN: fn}
	if tp+fp > 0 {
		p := float64(tp) / float64(tp+fp)
		m.Precision = &p
	}
	if tp+fn > 0 {
		r := float64(tp) / float64(tp+fn)
		m.Recall = &r
	}
	if m.Precision != nil && m.Recall != nil && *m.Precision+*m.Recall > 0 {
		f := 2 * *m.Precision * *m.Recall / (*m.Precision + *m.Recall)
		m.F1 = &f
	}
	return m
}

// PairCounts extends the confusion block with true negatives (pairwise).
type PairCounts struct {
	Metrics
	TN int `json:"tn"`
}

func newPairCounts(tp, fp, fn, tn int) PairCounts {
	return PairCounts{Metrics: newMetrics(tp, fp, fn), TN: tn}
}

// EventRef is one annotated or extracted event used for matching.
type EventRef struct {
	Action string
	Person string
	Team   string
}

func exact(a, b EventRef) bool {
	return a.Action == b.Action && a.Person == b.Person && a.Team == b.Team
}

func partial(a, b EventRef) bool {
	return a.Action == b.Action && a.Person == b.Person
}

// matchEvents pairs gold and predicted events one-to-one under the given
// predicate (greedy in input order — deterministic). It returns the number
// of matched pairs, leaving the unmatched gold and predicted counts to the
// caller.
func matchEvents(gold, pred []EventRef, matches func(a, b EventRef) bool) int {
	used := make([]bool, len(pred))
	tp := 0
	for _, g := range gold {
		for j, p := range pred {
			if !used[j] && matches(g, p) {
				used[j] = true
				tp++
				break
			}
		}
	}
	return tp
}

func section(goldArticles, predArticles []articleEvents) SectionMetrics {
	var exTP, exFP, exFN int
	var paTP, paFP, paFN int
	for i := range goldArticles {
		gold, pred := goldArticles[i].Events, predArticles[i].Events
		tp := matchEvents(gold, pred, exact)
		exTP += tp
		exFP += len(pred) - tp
		exFN += len(gold) - tp
		tp = matchEvents(gold, pred, partial)
		paTP += tp
		paFP += len(pred) - tp
		paFN += len(gold) - tp
	}
	return SectionMetrics{
		Exact:   newMetrics(exTP, exFP, exFN),
		Partial: newMetrics(paTP, paFP, paFN),
	}
}

// enumerateErrors lists every extraction false positive and false negative
// under exact matching, with its analysis context (ticket #33: systematic
// errors analyzed by league, event type and source format). Gold events
// are paired one-to-one with predicted events in deterministic order;
// unmatched gold events are false negatives and unmatched predicted events
// are false positives.
func enumerateErrors(in Input, arts []evalcorpus.Article) ([]ErrorRef, map[string]ActionMetrics) {
	var errs []ErrorRef
	byAction := map[string]ActionMetrics{}
	for _, a := range arts {
		gold, pred := goldEvents(a), predEvents(in, a.ID)
		ctx := func(category string, e EventRef) ErrorRef {
			return ErrorRef{Article: a.ID, League: a.Competition, Family: a.Annotation.Family, SourceKind: a.Source.Kind, Action: e.Action, Person: e.Person, Team: e.Team, Category: category}
		}
		used := make([]bool, len(pred))
		matchedGold := make([]bool, len(gold))
		for gi, g := range gold {
			for j, p := range pred {
				if !used[j] && exact(g, p) {
					used[j] = true
					matchedGold[gi] = true
					am := byAction[g.Action]
					am.TP++
					byAction[g.Action] = am
					break
				}
			}
		}
		for gi, g := range gold {
			if !matchedGold[gi] {
				errs = append(errs, ctx("false_negative", g))
				am := byAction[g.Action]
				am.FN++
				byAction[g.Action] = am
			}
		}
		for j, p := range pred {
			if !used[j] {
				errs = append(errs, ctx("false_positive", p))
				am := byAction[p.Action]
				am.FP++
				byAction[p.Action] = am
			}
		}
	}
	return errs, byAction
}

type articleEvents struct {
	ID     string
	Events []EventRef
}

// SectionMetrics reports exact and partial annotation matching.
type SectionMetrics struct {
	Exact   Metrics `json:"exact"`
	Partial Metrics `json:"partial"`
}

// ErrorRef is one enumerated pipeline error with its analysis context
// (ticket #33): article, league, annotation family, source format (the
// corpus Source.Kind), event action and the error category.
type ErrorRef struct {
	Article    string `json:"article"`
	League     string `json:"league"`
	Family     string `json:"family"`
	SourceKind string `json:"source_kind"`
	Action     string `json:"action,omitempty"`
	Person     string `json:"person,omitempty"`
	Team       string `json:"team,omitempty"`
	Category   string `json:"category"` // "false_positive" or "false_negative"
}

// ActionMetrics is the exact-match confusion block of one event type.
type ActionMetrics struct {
	TP int `json:"tp"`
	FP int `json:"fp"`
	FN int `json:"fn"`
}

// ExtractionReport is the extraction quality section: overall plus
// per-league and per-family breakdowns, the per-event-type (action)
// breakdown and the enumerated extraction errors (ticket #33).
type ExtractionReport struct {
	Overall  SectionMetrics            `json:"overall"`
	ByLeague map[string]SectionMetrics `json:"by_league"`
	ByFamily map[string]SectionMetrics `json:"by_family"`
	ByAction map[string]ActionMetrics  `json:"by_action,omitempty"`
	Errors   []ErrorRef                `json:"errors,omitempty"`
}

// PairSection is the pairwise quality of one scope (overall or a group).
type PairSection struct {
	PairCounts
}

// PairwiseReport is the pairwise matching quality section.
type PairwiseReport struct {
	Overall  PairSection            `json:"overall"`
	ByLeague map[string]PairSection `json:"by_league"`
	ByFamily map[string]PairSection `json:"by_family"`
}

// PairRef names one article pair with its gold stories, used for the
// false-merge and missed-match listings.
type PairRef struct {
	A      string `json:"a"`
	B      string `json:"b"`
	StoryA string `json:"story_a"`
	StoryB string `json:"story_b"`
}

// ClusterSection is the cluster quality of one scope.
type ClusterSection struct {
	Metrics
	FalseMerges []PairRef `json:"false_merges,omitempty"`
	Missed      []PairRef `json:"missed,omitempty"`
}

// ClusterReport is the story-clustering quality section: co-membership
// precision/recall/F1 with the false-merge and missed-match listings.
type ClusterReport struct {
	Overall  ClusterSection            `json:"overall"`
	ByLeague map[string]ClusterSection `json:"by_league"`
	ByFamily map[string]ClusterSection `json:"by_family"`
}

// Report is the full machine-readable evaluation report.
type Report struct {
	Meta       Meta             `json:"meta"`
	Extraction ExtractionReport `json:"extraction"`
	Pairwise   PairwiseReport   `json:"pairwise"`
	Cluster    ClusterReport    `json:"cluster"`
}

// Input carries the pipeline outputs the caller measured. Extracted maps
// article id to extracted events; Decisions maps a normalized pair key
// (sorted article ids joined with "\x00") to the Match decision; Clusters
// maps article id to its cluster id ("" or absent means unclustered).
type Input struct {
	Corpus     evalcorpus.Corpus
	Config     domain.Config
	Extracted  map[string][]domain.Event
	Decisions  map[string]domain.Decision
	Clusters   map[string]string
	Split      string
	TaxVersion string
}

// PairKey returns the normalized decision-map key of an article pair.
func PairKey(a, b string) string {
	if a > b {
		a, b = b, a
	}
	return a + "\x00" + b
}

func (in Input) article(id string) (evalcorpus.Article, bool) {
	for _, a := range in.Corpus.Articles {
		if a.ID == id {
			return a, true
		}
	}
	return evalcorpus.Article{}, false
}

// selected returns the corpus articles and pairs of the requested split
// ("all" selects everything; "train"/"dev"/"test" select by the story-level
// split so held-out data never mixes with tuning data).
func (in Input) selected() ([]evalcorpus.Article, []evalcorpus.Pair) {
	var arts []evalcorpus.Article
	inSplit := func(storyID string) bool {
		return in.Split == "all" || evalcorpus.SplitFor(storyID) == in.Split
	}
	for _, a := range in.Corpus.Articles {
		if inSplit(a.StoryID) {
			arts = append(arts, a)
		}
	}
	sort.Slice(arts, func(i, j int) bool { return arts[i].ID < arts[j].ID })
	var pairs []evalcorpus.Pair
	for _, p := range in.Corpus.Pairs {
		a, okA := in.article(p.A)
		b, okB := in.article(p.B)
		if !okA || !okB {
			continue
		}
		// A pair is evaluated when at least one of its stories falls in
		// the split; both endpoints' features exist regardless.
		if inSplit(a.StoryID) || inSplit(b.StoryID) {
			pairs = append(pairs, p)
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].A != pairs[j].A {
			return pairs[i].A < pairs[j].A
		}
		return pairs[i].B < pairs[j].B
	})
	return arts, pairs
}

func goldEvents(a evalcorpus.Article) []EventRef {
	out := make([]EventRef, 0, len(a.Annotation.Events))
	for _, ev := range a.Annotation.Events {
		out = append(out, EventRef{Action: ev.Action, Person: ev.Person, Team: ev.Team})
	}
	return out
}

func predEvents(in Input, id string) []EventRef {
	out := make([]EventRef, 0, len(in.Extracted[id]))
	for _, ev := range in.Extracted[id] {
		p := ""
		if ev.Person != nil {
			p = ev.Person.Name
		}
		out = append(out, EventRef{Action: string(ev.Action), Person: p, Team: ev.Team})
	}
	return out
}

// Evaluate computes the full report. It is a pure function: the same
// corpus, configuration, split and pipeline outputs always produce the
// same byte-identical report.
func Evaluate(in Input) Report {
	arts, pairs := in.selected()
	rep := Report{
		Meta: Meta{
			CorpusVersion:      in.Corpus.Version,
			FingerprintVersion: matching.FingerprintVersion,
			TaxonomyVersion:    in.TaxVersion,
			ConfigSHA256:       ConfigSHA256(in.Config),
			Split:              in.Split,
		},
	}

	// Extraction: overall plus per-league and per-family breakdowns.
	goldAll := make([]articleEvents, 0, len(arts))
	predAll := make([]articleEvents, 0, len(arts))
	byLeague := map[string][2][]articleEvents{}
	byFamily := map[string][2][]articleEvents{}
	leagueArts := map[string][]evalcorpus.Article{}
	familyArts := map[string][]evalcorpus.Article{}
	for _, a := range arts {
		g := articleEvents{ID: a.ID, Events: goldEvents(a)}
		p := articleEvents{ID: a.ID, Events: predEvents(in, a.ID)}
		goldAll = append(goldAll, g)
		predAll = append(predAll, p)
		lg := byLeague[a.Competition]
		lg[0] = append(lg[0], g)
		lg[1] = append(lg[1], p)
		byLeague[a.Competition] = lg
		leagueArts[a.Competition] = append(leagueArts[a.Competition], a)
		fm := byFamily[a.Annotation.Family]
		fm[0] = append(fm[0], g)
		fm[1] = append(fm[1], p)
		byFamily[a.Annotation.Family] = fm
		familyArts[a.Annotation.Family] = append(familyArts[a.Annotation.Family], a)
	}
	rep.Extraction.Overall = section(goldAll, predAll)
	rep.Extraction.ByLeague = map[string]SectionMetrics{}
	for _, k := range sortedKeys2(byLeague) {
		rep.Extraction.ByLeague[k] = section(byLeague[k][0], byLeague[k][1])
	}
	rep.Extraction.ByFamily = map[string]SectionMetrics{}
	for _, k := range sortedKeys2(byFamily) {
		rep.Extraction.ByFamily[k] = section(byFamily[k][0], byFamily[k][1])
	}
	rep.Extraction.Errors, rep.Extraction.ByAction = enumerateErrors(in, arts)

	// Pairwise: gold same-story = positive label only; predicted same =
	// duplicate/same_story. Partial pairs are never same-story.
	scopes := map[string]*scope{"overall": {}}
	leagueOf := map[string]*scope{}
	familyOf := map[string]*scope{}
	for _, p := range pairs {
		a, _ := in.article(p.A)
		goldSame := p.Label == evalcorpus.LabelPositive
		dec := in.Decisions[PairKey(p.A, p.B)]
		predSame := dec == domain.Duplicate || dec == domain.SameStory
		s := scopes["overall"]
		tally(s, goldSame, predSame)
		ls, ok := leagueOf[a.Competition]
		if !ok {
			ls = &scope{}
			leagueOf[a.Competition] = ls
		}
		tally(ls, goldSame, predSame)
		fs, ok := familyOf[a.Annotation.Family]
		if !ok {
			fs = &scope{}
			familyOf[a.Annotation.Family] = fs
		}
		tally(fs, goldSame, predSame)
	}
	rep.Pairwise.Overall = PairSection{newPairCounts(scopes["overall"].tp, scopes["overall"].fp, scopes["overall"].fn, scopes["overall"].tn)}
	rep.Pairwise.ByLeague = map[string]PairSection{}
	for _, k := range sortedKeys(leagueOf) {
		s := leagueOf[k]
		rep.Pairwise.ByLeague[k] = PairSection{newPairCounts(s.tp, s.fp, s.fn, s.tn)}
	}
	rep.Pairwise.ByFamily = map[string]PairSection{}
	for _, k := range sortedKeys(familyOf) {
		s := familyOf[k]
		rep.Pairwise.ByFamily[k] = PairSection{newPairCounts(s.tp, s.fp, s.fn, s.tn)}
	}

	// Cluster: co-membership over evaluated article pairs.
	rep.Cluster.Overall = clusterSection(in, arts)
	rep.Cluster.ByLeague = map[string]ClusterSection{}
	rep.Cluster.ByFamily = map[string]ClusterSection{}
	for _, k := range sortedKeys2(byLeague) {
		rep.Cluster.ByLeague[k] = clusterSection(in, leagueArts[k])
	}
	for _, k := range sortedKeys2(byFamily) {
		rep.Cluster.ByFamily[k] = clusterSection(in, familyArts[k])
	}
	return rep
}

// scope accumulates one pairwise confusion block.
type scope struct{ tp, fp, fn, tn int }

func tally(s *scope, goldSame, predSame bool) {
	switch {
	case goldSame && predSame:
		s.tp++
	case !goldSame && predSame:
		s.fp++
	case goldSame && !predSame:
		s.fn++
	default:
		s.tn++
	}
}

// clusterSection computes co-membership metrics over all pairs of the
// given article subset.
func clusterSection(in Input, arts []evalcorpus.Article) ClusterSection {
	cluster := func(id string) string { return in.Clusters[id] }
	var tp, fp, fn, tn int
	var merges, missed []PairRef
	for i := 0; i < len(arts); i++ {
		for j := i + 1; j < len(arts); j++ {
			a, b := arts[i], arts[j]
			sameGold := a.StoryID == b.StoryID && a.StoryID != ""
			ca, cb := cluster(a.ID), cluster(b.ID)
			sameCluster := ca != "" && ca == cb
			ref := PairRef{A: a.ID, B: b.ID, StoryA: a.StoryID, StoryB: b.StoryID}
			switch {
			case sameGold && sameCluster:
				tp++
			case !sameGold && sameCluster:
				fp++
				merges = append(merges, ref)
			case sameGold && !sameCluster:
				fn++
				missed = append(missed, ref)
			default:
				tn++
			}
		}
	}
	return ClusterSection{Metrics: newMetrics(tp, fp, fn), FalseMerges: merges, Missed: missed}
}

func sortedKeys(m map[string]*scope) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedKeys2(m map[string][2][]articleEvents) []string { return mapKeys(m) }

// Summary renders the human-readable report. It is derived from the same
// numbers as the JSON, so the two views can never diverge.
func (r Report) Summary() string {
	f := func(p *float64) string {
		if p == nil {
			return "n/a"
		}
		return fmt.Sprintf("%.3f", *p)
	}
	line := func(name string, m Metrics) string {
		return fmt.Sprintf("  %-28s tp=%-3d fp=%-3d fn=%-3d P=%-6s R=%-6s F1=%s\n", name, m.TP, m.FP, m.FN, f(m.Precision), f(m.Recall), f(m.F1))
	}
	out := "Evaluation report\n"
	out += fmt.Sprintf("  corpus=%s fingerprint=%s taxonomy=%s split=%s config=%s\n", r.Meta.CorpusVersion, r.Meta.FingerprintVersion, r.Meta.TaxonomyVersion, r.Meta.Split, short(r.Meta.ConfigSHA256))
	out += "Extraction (exact | partial annotation matching)\n"
	out += line("overall exact", r.Extraction.Overall.Exact)
	out += line("overall partial", r.Extraction.Overall.Partial)
	actions := mapKeys(r.Extraction.ByAction)
	if len(actions) > 0 {
		sort.Strings(actions)
		out += "  by event type (exact):\n"
		for _, act := range actions {
			am := r.Extraction.ByAction[act]
			out += fmt.Sprintf("    %-24s tp=%-3d fp=%-3d fn=%-3d\n", act, am.TP, am.FP, am.FN)
		}
	}
	if len(r.Extraction.Errors) > 0 {
		out += fmt.Sprintf("  enumerated extraction errors: %d\n", len(r.Extraction.Errors))
		for _, e := range r.Extraction.Errors {
			out += fmt.Sprintf("    %s article=%s league=%s family=%s source=%s action=%s person=%q team=%q\n", e.Category, e.Article, e.League, e.Family, e.SourceKind, e.Action, e.Person, e.Team)
		}
	}
	for _, k := range sortedSectionKeys(r.Extraction.ByLeague) {
		out += line("league "+k+" exact", r.Extraction.ByLeague[k].Exact)
	}
	for _, k := range sortedMapKeys(r.Extraction.ByFamily) {
		out += line("family "+k+" exact", r.Extraction.ByFamily[k].Exact)
	}
	out += "Pairwise same-story (partial is never same-story)\n"
	out += line("overall", r.Pairwise.Overall.Metrics)
	for _, k := range sortedPairKeys(r.Pairwise.ByLeague) {
		out += line("league "+k, r.Pairwise.ByLeague[k].Metrics)
	}
	out += "Cluster co-membership\n"
	out += line("overall", r.Cluster.Overall.Metrics)
	out += fmt.Sprintf("  false merges: %d, missed matches: %d\n", len(r.Cluster.Overall.FalseMerges), len(r.Cluster.Overall.Missed))
	for _, m := range r.Cluster.Overall.FalseMerges {
		out += fmt.Sprintf("    false merge: %s (%s) + %s (%s)\n", m.A, m.StoryA, m.B, m.StoryB)
	}
	for _, m := range r.Cluster.Overall.Missed {
		out += fmt.Sprintf("    missed:      %s (%s) + %s (%s)\n", m.A, m.StoryA, m.B, m.StoryB)
	}
	return out
}

func short(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func sortedSectionKeys(m map[string]SectionMetrics) []string { return mapKeys(m) }
func sortedMapKeys(m map[string]SectionMetrics) []string     { return mapKeys(m) }
func sortedPairKeys(m map[string]PairSection) []string       { return mapKeys(m) }

func mapKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
