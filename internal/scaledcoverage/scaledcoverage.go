// Package scaledcoverage states the shape a scaled regression corpus must
// have, and measures any corpus against it.
//
// A corpus that over-represents one league or one report shape tunes the
// library toward that shape and then reports a number that describes the
// corpus rather than the library. The store supplies a real distribution to
// aim at, but only for the parts of the shape it actually records: teams and
// competitions. It records no people and no report shapes, so the rule and
// family targets here are coverage requirements, not proportions, and the
// profile says which is which.
//
// Nothing in this package reads the store. The profile is a committed
// document, so coverage can be checked offline and a reviewer can see the
// reasoning behind every number.
package scaledcoverage

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
)

// Version is the profile document schema version.
const Version = "1"

// Basis says why a league target is the number it is.
const (
	// BasisProportional tracks the league's share of competition-bearing
	// stories in the store.
	BasisProportional = "proportional"
	// BasisFloor is a stated minimum for a league too thin to imitate.
	// Following a 20-story league proportionally would put a fraction of one
	// article in the whole corpus.
	BasisFloor = "floor"
)

// Status says where a rule stands in the profile.
const (
	// StatusTargeted means the corpus must carry at least Min labelled
	// examples of the rule.
	StatusTargeted = "targeted"
	// StatusExcluded means the rule will never be covered, and Reason says
	// why. An exclusion is a decision, not an omission.
	StatusExcluded = "excluded"
)

// LeagueTarget is one competition's share of the corpus.
type LeagueTarget struct {
	Competition string `json:"competition"`
	// Stories is the league's story count in the store at MeasuredAt.
	Stories int `json:"stories"`
	// Share is Stories over the competition-bearing total.
	Share float64 `json:"share"`
	// Target is the number of corpus articles the league must supply.
	Target int `json:"target"`
	// Basis is BasisProportional or BasisFloor.
	Basis string `json:"basis"`
	// Reason states why the target is what it is.
	Reason string `json:"reason"`
}

// Exclusion records something deliberately left out of the corpus, and why.
type Exclusion struct {
	// What names the excluded thing: a competition, a field, a rule set.
	What string `json:"what"`
	// Stories is how many store stories the exclusion accounts for, where
	// that number exists.
	Stories int    `json:"stories,omitempty"`
	Reason  string `json:"reason"`
}

// FamilyTarget is one annotation family's share of the corpus.
type FamilyTarget struct {
	Family string `json:"family"`
	Target int    `json:"target"`
	Reason string `json:"reason"`
}

// RuleTarget is one extraction rule's minimum.
type RuleTarget struct {
	ID       string `json:"id"`
	Category string `json:"category"`
	Status   string `json:"status"`
	// Min is the number of labelled examples required. Zero when excluded.
	Min int `json:"min,omitempty"`
	// BlockedBy names the ticket that must land first, when the rule cannot
	// be covered yet. It is not an exclusion.
	BlockedBy string `json:"blocked_by,omitempty"`
	// Reason states why the rule is excluded, or why its minimum is what it
	// is when that is not simply the profile floor.
	Reason string `json:"reason,omitempty"`
}

// Profile is the committed coverage document (testdata/corpus/coverage.json).
type Profile struct {
	Version    string `json:"version"`
	MeasuredAt string `json:"measured_at"`

	// Store counts at MeasuredAt. They are recorded so the targets below can
	// be checked against the measurement they came from.
	StoreStories     int `json:"store_stories"`
	StoreWithTeams   int `json:"store_with_teams"`
	StoreWithPeople  int `json:"store_with_people"`
	StoreCompetition int `json:"store_with_competition"`

	// LeagueFloor is the minimum for a league treated as a floor rather than
	// a proportion.
	LeagueFloor int `json:"league_floor"`
	// RuleFloor is the minimum for any targeted rule.
	RuleFloor int `json:"rule_floor"`
	// ArticleTarget is the total number of articles the corpus should hold.
	ArticleTarget int `json:"article_target"`

	Leagues  []LeagueTarget `json:"leagues"`
	Excluded []Exclusion    `json:"excluded"`
	Families []FamilyTarget `json:"families"`
	Rules    []RuleTarget   `json:"rules"`
}

// Load reads and decodes a profile document.
func Load(path string) (Profile, error) {
	b, err := os.ReadFile(path) // #nosec G304 -- caller-supplied profile path
	if err != nil {
		return Profile{}, fmt.Errorf("scaledcoverage: read %s: %w", path, err)
	}
	var p Profile
	if err := json.Unmarshal(b, &p); err != nil {
		return Profile{}, fmt.Errorf("scaledcoverage: decode %s: %w", path, err)
	}
	return p, nil
}

// Validate checks the profile against the rule catalogue. It does not look at
// any corpus: a profile that does not agree with the catalogue is wrong
// whatever the corpus holds.
func (p Profile) Validate(cfg domain.Config) error {
	var problems []string
	add := func(f string, a ...any) { problems = append(problems, fmt.Sprintf(f, a...)) }

	if p.Version != Version {
		add("profile version %q, want %q", p.Version, Version)
	}
	if p.LeagueFloor <= 0 {
		add("league floor must be positive, got %d", p.LeagueFloor)
	}
	if p.RuleFloor <= 0 {
		add("rule floor must be positive, got %d", p.RuleFloor)
	}
	if p.ArticleTarget <= 0 {
		add("article target must be positive, got %d", p.ArticleTarget)
	}

	// Every rule in the catalogue must appear exactly once.
	seenRule := map[string]int{}
	categories := map[string]bool{}
	for _, r := range cfg.Rules {
		categories[r.Category] = true
	}
	for _, rt := range p.Rules {
		seenRule[rt.ID]++
		if seenRule[rt.ID] > 1 {
			add("rule %q is targeted twice", rt.ID)
		}
		if !categories[rt.Category] {
			add("rule %q claims category %q, which the catalogue does not have", rt.ID, rt.Category)
		}
		switch rt.Status {
		case StatusTargeted:
			if rt.Min < p.RuleFloor {
				add("rule %q is targeted at %d, below the floor of %d", rt.ID, rt.Min, p.RuleFloor)
			}
			if rt.BlockedBy == "" && rt.Reason == "" {
				add("rule %q is targeted with no reason", rt.ID)
			}
		case StatusExcluded:
			if rt.Reason == "" {
				add("excluded rule %q carries no reason", rt.ID)
			}
			if rt.Min != 0 {
				add("excluded rule %q still carries a minimum of %d", rt.ID, rt.Min)
			}
		default:
			add("rule %q has unknown status %q", rt.ID, rt.Status)
		}
	}
	byID := map[string]domain.Rule{}
	for _, r := range cfg.Rules {
		byID[r.ID] = r
	}
	for id := range byID {
		if seenRule[id] == 0 {
			add("catalogue rule %q is absent from the profile", id)
		}
	}
	for id := range seenRule {
		if _, ok := byID[id]; !ok {
			add("profile targets rule %q, which the catalogue does not have", id)
		}
	}

	// Every targeted rule must belong to a family the profile targets, so no
	// rule can be minimum-bearing inside an untargeted family.
	familySeen := map[string]bool{}
	for _, ft := range p.Families {
		if familySeen[ft.Family] {
			add("family %q is targeted twice", ft.Family)
		}
		familySeen[ft.Family] = true
		if !evalcorpus.IsFamily(ft.Family) {
			add("family %q is not an annotation family the schema accepts", ft.Family)
		}
		if ft.Target <= 0 {
			add("family %q has a non-positive target", ft.Family)
		}
		if ft.Reason == "" {
			add("family %q carries no reason", ft.Family)
		}
	}

	// League arithmetic.
	total := 0
	shareSum := 0.0
	floored := 0
	for _, lt := range p.Leagues {
		if lt.Stories < 0 {
			add("league %q has a negative story count", lt.Competition)
		}
		total += lt.Target
		shareSum += lt.Share
		switch lt.Basis {
		case BasisProportional:
			if lt.Reason == "" {
				add("league %q is proportional with no reason", lt.Competition)
			}
		case BasisFloor:
			floored++
			if lt.Target < p.LeagueFloor {
				add("floored league %q targets %d, below the floor of %d", lt.Competition, lt.Target, p.LeagueFloor)
			}
			if lt.Reason == "" {
				add("floored league %q carries no reason", lt.Competition)
			}
		default:
			add("league %q has unknown basis %q", lt.Competition, lt.Basis)
		}
	}
	if total != p.ArticleTarget {
		add("league targets sum to %d but the article target is %d", total, p.ArticleTarget)
	}
	if len(p.Leagues) > 0 && (shareSum < 0.99 || shareSum > 1.01) {
		add("league shares sum to %.4f, want 1", shareSum)
	}
	// A floored league must be one the store is actually thin on; flooring a
	// league with thousands of stories would be hiding a choice.
	for _, lt := range p.Leagues {
		if lt.Basis == BasisFloor && lt.Stories > p.StoreCompetition/20 {
			add("league %q is floored but holds %d of %d stories", lt.Competition, lt.Stories, p.StoreCompetition)
		}
	}
	// A rule in a family the profile does not target cannot be met.
	targetedFamilies := map[string]bool{}
	for _, ft := range p.Families {
		targetedFamilies[ft.Family] = true
	}
	for _, rt := range p.Rules {
		if rt.Status != StatusTargeted || rt.BlockedBy != "" {
			continue
		}
		if fam := familyOf(rt.Category, targetedFamilies); fam == "" {
			add("rule %q in category %q is targeted but no family it could live in is targeted", rt.ID, rt.Category)
		}
	}

	if floored == 0 {
		add("no league is floored; a proportional-only profile cannot cover a 20-story league")
	}

	// Store counts must be internally consistent.
	if p.StoreCompetition > p.StoreStories {
		add("competition-bearing stories (%d) exceed all stories (%d)", p.StoreCompetition, p.StoreStories)
	}
	known := 0
	for _, lt := range p.Leagues {
		known += lt.Stories
	}
	if known != p.StoreCompetition {
		add("league story counts sum to %d but %d stories carry a competition", known, p.StoreCompetition)
	}

	// The competition-less stories must be recorded as unusable, with a
	// reason. They are the largest single group in the store and the library
	// requires competition context, so leaving them unmentioned would let a
	// reader assume they were simply missed.
	found := false
	for _, ex := range p.Excluded {
		if strings.Contains(strings.ToLower(ex.What), "competition") {
			found = true
			if ex.Reason == "" {
				add("exclusion %q carries no reason", ex.What)
			}
			if ex.Stories <= 0 {
				add("exclusion %q records no story count", ex.What)
			}
		}
		if ex.Reason == "" {
			add("exclusion %q carries no reason", ex.What)
		}
	}
	if !found {
		add("the profile does not record the competition-less stories as unusable")
	}

	if len(problems) > 0 {
		sort.Strings(problems)
		return fmt.Errorf("scaledcoverage: profile is inconsistent:\n  - %s", strings.Join(problems, "\n  - "))
	}
	return nil
}

// LeagueCoverage is one league's target against what a corpus holds.
type LeagueCoverage struct {
	Competition string `json:"competition"`
	Target      int    `json:"target"`
	Actual      int    `json:"actual"`
	Shortfall   int    `json:"shortfall"`
}

// FamilyCoverage is one family's target against what a corpus holds.
type FamilyCoverage struct {
	Family    string `json:"family"`
	Target    int    `json:"target"`
	Actual    int    `json:"actual"`
	Shortfall int    `json:"shortfall"`
}

// RuleCoverage is one rule's minimum against what a corpus holds.
type RuleCoverage struct {
	ID        string `json:"id"`
	Category  string `json:"category"`
	Status    string `json:"status"`
	Min       int    `json:"min"`
	Actual    int    `json:"actual"`
	Shortfall int    `json:"shortfall"`
	// BlockedBy is carried through so a reader can tell a rule that cannot
	// be covered yet from one that was quietly missed.
	BlockedBy string `json:"blocked_by,omitempty"`
}

// Report is the measured gap between a corpus and the profile.
type Report struct {
	ArticleTarget int              `json:"article_target"`
	ArticleActual int              `json:"article_actual"`
	Leagues       []LeagueCoverage `json:"leagues"`
	Families      []FamilyCoverage `json:"families"`
	Rules         []RuleCoverage   `json:"rules"`
	// Unmet lists targeted rules below their minimum, excluding those blocked
	// on another ticket.
	Unmet []string `json:"unmet"`
	// Blocked lists targeted rules that cannot be covered yet.
	Blocked []string `json:"blocked"`
	// Unknown lists events whose action is not a catalogue rule.
	Unknown []string `json:"unknown"`
}

// Shortfall reports the total number of articles and rule examples still
// missing. It is zero when the corpus meets every target.
func (r Report) Shortfall() int {
	n := 0
	if r.ArticleTarget > r.ArticleActual {
		n += r.ArticleTarget - r.ArticleActual
	}
	for _, lc := range r.Leagues {
		n += lc.Shortfall
	}
	for _, fc := range r.Families {
		n += fc.Shortfall
	}
	for _, rc := range r.Rules {
		n += rc.Shortfall
	}
	return n
}

// Measure compares a corpus against the profile. It never fails: a corpus
// that misses a target is a finding, not an error.
func (p Profile) Measure(c evalcorpus.Corpus) Report {
	rep := Report{ArticleTarget: p.ArticleTarget, ArticleActual: len(c.Articles)}

	leagueTarget := map[string]int{}
	leagueActual := map[string]int{}
	for _, lt := range p.Leagues {
		leagueTarget[lt.Competition] = lt.Target
	}
	familyTarget := map[string]int{}
	familyActual := map[string]int{}
	for _, ft := range p.Families {
		familyTarget[ft.Family] = ft.Target
	}
	ruleMin := map[string]int{}
	actions := map[string]int{}

	for _, a := range c.Articles {
		leagueActual[a.Competition]++
		familyActual[a.Annotation.Family]++
		for _, e := range a.Annotation.Events {
			actions[e.Action]++
		}
	}
	for _, rt := range p.Rules {
		if rt.Status == StatusTargeted {
			ruleMin[rt.ID] = rt.Min
		}
	}

	for _, lt := range p.Leagues {
		got := leagueActual[lt.Competition]
		rep.Leagues = append(rep.Leagues, LeagueCoverage{
			Competition: lt.Competition, Target: lt.Target, Actual: got,
			Shortfall: max(0, lt.Target-got),
		})
	}
	for _, ft := range p.Families {
		got := familyActual[ft.Family]
		rep.Families = append(rep.Families, FamilyCoverage{
			Family: ft.Family, Target: ft.Target, Actual: got,
			Shortfall: max(0, ft.Target-got),
		})
	}
	for _, rt := range p.Rules {
		got := actions[rt.ID]
		rc := RuleCoverage{
			ID: rt.ID, Category: rt.Category, Status: rt.Status,
			Min: rt.Min, Actual: got, BlockedBy: rt.BlockedBy,
		}
		if rt.Status == StatusTargeted {
			rc.Shortfall = max(0, rt.Min-got)
			switch {
			case rc.Shortfall > 0 && rt.BlockedBy != "":
				rep.Blocked = append(rep.Blocked, rt.ID)
			case rc.Shortfall > 0:
				rep.Unmet = append(rep.Unmet, rt.ID)
			}
		}
		rep.Rules = append(rep.Rules, rc)
	}
	sort.Slice(rep.Rules, func(i, j int) bool { return rep.Rules[i].ID < rep.Rules[j].ID })
	sort.Strings(rep.Unmet)
	sort.Strings(rep.Blocked)

	for action := range actions {
		if _, ok := ruleMin[action]; !ok {
			if !isCatalogueAction(action, p) {
				rep.Unknown = append(rep.Unknown, action)
			}
		}
	}
	sort.Strings(rep.Unknown)
	return rep
}

// familyOf maps a rule category onto the profile family that would carry it.
// The mapping is a property of the annotation schema, not of the store: a
// roster transaction is a transaction article.
var categoryFamily = map[string]string{
	"roster_transaction": "transaction", "contract": "transaction",
	"trade": "transaction", "draft": "transaction", "tryout": "transaction",
	"league_transaction": "transaction",
	"injury":             "injury", "injury_transaction": "injury",
	"practice": "injury", "discipline": "injury",
	"transfer_portal": "portal", "recruiting": "portal",
	"coaching": "coaching", "retirement": "coaching",
}

func familyOf(category string, targeted map[string]bool) string {
	if fam, ok := categoryFamily[category]; ok && targeted[fam] {
		return fam
	}
	return ""
}

// isCatalogueAction reports whether an action names a real catalogue rule
// that the profile simply did not target.
func isCatalogueAction(action string, p Profile) bool {
	for _, rt := range p.Rules {
		if rt.ID == action {
			return true
		}
	}
	return false
}

// Families lists the families a profile targets, sorted.
func (p Profile) Families2() []string {
	out := make([]string, 0, len(p.Families))
	for _, ft := range p.Families {
		out = append(out, ft.Family)
	}
	sort.Strings(out)
	return out
}
