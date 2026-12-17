package scaledcoverage_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/catalog"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
	"github.com/javiyt/gridiron-intelligence/internal/scaledcoverage"
)

const (
	t96ProfilePath = "../../testdata/corpus/coverage.json"
	t96CorpusPath  = "../../testdata/corpus/scaled-v1.json"
	t96BasePath    = "../../testdata/corpus/corpus.json"
)

func t96Profile(t *testing.T) scaledcoverage.Profile {
	t.Helper()
	p, err := scaledcoverage.Load(t96ProfilePath)
	if err != nil {
		t.Fatalf("load profile: %v", err)
	}
	return p
}

func t96Corpus(t *testing.T, path string) evalcorpus.Corpus {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var c evalcorpus.Corpus
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	return c
}

// TestScaledCoverageProfileIsValid pins the committed profile against the
// rule catalogue. A profile that disagrees with the catalogue is wrong
// whatever any corpus holds.
func TestScaledCoverageProfileIsValid(t *testing.T) {
	cfg, err := catalog.DefaultConfig()
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	if err := t96Profile(t).Validate(cfg); err != nil {
		t.Fatalf("the committed profile must be consistent: %v", err)
	}
}

// TestScaledCoverageAccountsForEveryRule is the acceptance criterion that
// matters most: no rule may be silently unmentioned.
func TestScaledCoverageAccountsForEveryRule(t *testing.T) {
	cfg, err := catalog.DefaultConfig()
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	p := t96Profile(t)
	seen := map[string]int{}
	for _, rt := range p.Rules {
		seen[rt.ID]++
	}
	if len(cfg.Rules) != 41 {
		t.Fatalf("expected 41 catalogue rules, found %d; the profile targets must be revisited", len(cfg.Rules))
	}
	for _, r := range cfg.Rules {
		if seen[r.ID] == 0 {
			t.Errorf("catalogue rule %q is absent from the profile", r.ID)
		}
		if seen[r.ID] > 1 {
			t.Errorf("catalogue rule %q appears %d times", r.ID, seen[r.ID])
		}
	}
	for id := range seen {
		found := false
		for _, r := range cfg.Rules {
			if r.ID == id {
				found = true
			}
		}
		if !found {
			t.Errorf("the profile targets %q, which the catalogue does not have", id)
		}
	}
}

// TestScaledCoverageThinLeaguesCarryAFloor is the criterion that keeps a
// 20-story league out of the denominator. Imitating the store proportionally
// would put a fraction of one UFL article in the whole corpus.
func TestScaledCoverageThinLeaguesCarryAFloor(t *testing.T) {
	p := t96Profile(t)
	floored := 0
	for _, lt := range p.Leagues {
		switch lt.Basis {
		case scaledcoverage.BasisFloor:
			floored++
			if lt.Target < p.LeagueFloor {
				t.Errorf("league %s is floored at %d, below the stated floor of %d", lt.Competition, lt.Target, p.LeagueFloor)
			}
			proportional := float64(p.ArticleTarget) * lt.Share
			if proportional >= float64(lt.Target) {
				t.Errorf("league %s is called a floor but a proportional share (%.2f) would be larger", lt.Competition, proportional)
			}
			if lt.Reason == "" {
				t.Errorf("floored league %s carries no reason", lt.Competition)
			}
		case scaledcoverage.BasisProportional:
			// A league large enough to imitate must not be floored.
		default:
			t.Errorf("league %s has unknown basis %q", lt.Competition, lt.Basis)
		}
	}
	if floored == 0 {
		t.Fatal("no league is floored; a proportional-only profile cannot cover a thin league")
	}
	total := 0
	for _, lt := range p.Leagues {
		total += lt.Target
	}
	if total != p.ArticleTarget {
		t.Errorf("league targets sum to %d but the article target is %d", total, p.ArticleTarget)
	}
}

// TestScaledCoverageCompetitionlessStoriesAreRecorded pins the finding about
// the largest group in the store. They cannot become corpus articles because
// the library requires competition context.
func TestScaledCoverageCompetitionlessStoriesAreRecorded(t *testing.T) {
	p := t96Profile(t)
	found := false
	for _, ex := range p.Excluded {
		if !strings.Contains(strings.ToLower(ex.What), "competition") {
			continue
		}
		found = true
		if ex.Reason == "" {
			t.Error("the competition-less exclusion carries no reason")
		}
		if ex.Stories <= 0 {
			t.Error("the competition-less exclusion records no story count")
		}
		if ex.Stories+p.StoreCompetition != p.StoreStories {
			t.Errorf("competition-less (%d) plus competition-bearing (%d) does not equal the store total (%d)",
				ex.Stories, p.StoreCompetition, p.StoreStories)
		}
	}
	if !found {
		t.Fatal("the profile does not record the competition-less stories as unusable")
	}
	if p.StoreWithPeople != 0 {
		t.Errorf("the store is recorded as holding %d people; it holds none", p.StoreWithPeople)
	}
}

// TestScaledCoverageTeamPairRulesAreTargetedNotMissing records what #97
// changed. The four team_pair rules were blocked on the annotation schema; the
// schema now accepts an opponent, a score, a venue and a date, so they are
// targeted like the rest. The invariant this test protects is the one #96
// established: a rule is either targeted with a reason or blocked with both a
// blocker and a reason -- never silently absent.
func TestScaledCoverageTeamPairRulesAreTargetedNotMissing(t *testing.T) {
	p := t96Profile(t)
	game := 0
	for _, rt := range p.Rules {
		if rt.BlockedBy != "" && rt.Reason == "" {
			t.Errorf("rule %s is blocked on %s but carries no reason", rt.ID, rt.BlockedBy)
		}
		if rt.Status != scaledcoverage.StatusTargeted && rt.Status != scaledcoverage.StatusExcluded {
			t.Errorf("rule %s has status %q", rt.ID, rt.Status)
		}
		if rt.Category != "game" {
			continue
		}
		game++
		if rt.Status != scaledcoverage.StatusTargeted {
			t.Errorf("game rule %s is no longer blocked on the schema change and must be targeted, not excluded", rt.ID)
		}
		if rt.Reason == "" {
			t.Errorf("game rule %s carries no reason", rt.ID)
		}
		if !strings.Contains(rt.Reason, "opponent") {
			t.Errorf("game rule %s does not record why it needs an opponent: %q", rt.ID, rt.Reason)
		}
	}
	if game != 4 {
		t.Errorf("expected the 4 team_pair rules, found %d", game)
	}
	for _, rt := range p.Rules {
		if rt.Status == scaledcoverage.StatusExcluded && rt.Reason == "" {
			t.Errorf("excluded rule %s carries no reason", rt.ID)
		}
	}
}

// TestScaledCoverageMeasureReportsTheGap checks the measuring side against a
// corpus whose shape is known exactly.
func TestScaledCoverageMeasureReportsTheGap(t *testing.T) {
	p := scaledcoverage.Profile{
		Version: scaledcoverage.Version, ArticleTarget: 4, RuleFloor: 2,
		Leagues: []scaledcoverage.LeagueTarget{
			{Competition: "NFL", Stories: 100, Share: 1, Target: 2, Basis: scaledcoverage.BasisProportional, Reason: "x"},
		},
		Families: []scaledcoverage.FamilyTarget{{Family: "transaction", Target: 2, Reason: "x"}},
		Rules: []scaledcoverage.RuleTarget{
			{ID: "signed", Category: "roster_transaction", Status: scaledcoverage.StatusTargeted, Min: 2, Reason: "x"},
			{ID: "waived", Category: "roster_transaction", Status: scaledcoverage.StatusTargeted, Min: 2, Reason: "x", BlockedBy: "#97"},
			{ID: "traded", Category: "trade", Status: scaledcoverage.StatusExcluded, Reason: "no store evidence"},
		},
	}
	c := evalcorpus.Corpus{
		Articles: []evalcorpus.Article{
			t96Article("a1", "NFL", "transaction", "signed"),
			t96Article("a2", "NFL", "transaction", "signed", "waived"),
		},
	}
	rep := p.Measure(c)
	if rep.ArticleActual != 2 || rep.ArticleTarget != 4 {
		t.Errorf("article counts %+v", rep)
	}
	rule := map[string]scaledcoverage.RuleCoverage{}
	for _, rc := range rep.Rules {
		rule[rc.ID] = rc
	}
	if got := rule["signed"]; got.Actual != 2 || got.Shortfall != 0 {
		t.Errorf("signed coverage %+v", got)
	}
	if got := rule["waived"]; got.Shortfall != 1 {
		t.Errorf("waived coverage %+v", got)
	}
	if got := rule["traded"]; got.Status != scaledcoverage.StatusExcluded || got.Shortfall != 0 {
		t.Errorf("an excluded rule must carry no shortfall: %+v", got)
	}
	if len(rep.Unmet) != 0 {
		t.Errorf("a blocked rule must not be reported as unmet: %v", rep.Unmet)
	}
	if len(rep.Blocked) != 1 || rep.Blocked[0] != "waived" {
		t.Errorf("blocked %v", rep.Blocked)
	}
	if len(rep.Unknown) != 0 {
		t.Errorf("unexpected unknown actions %v", rep.Unknown)
	}
}

// TestScaledCoverageMeasureNeverErrors checks that a missing target is a
// finding rather than a failure, including on an empty corpus.
func TestScaledCoverageMeasureNeverErrors(t *testing.T) {
	p := t96Profile(t)
	for name, c := range map[string]evalcorpus.Corpus{
		"empty":  {},
		"base":   t96Corpus(t, t96BasePath),
		"scaled": t96Corpus(t, t96CorpusPath),
	} {
		t.Run(name, func(t *testing.T) {
			rep := p.Measure(c)
			if rep.ArticleActual != len(c.Articles) {
				t.Errorf("article count %d, want %d", rep.ArticleActual, len(c.Articles))
			}
			if rep.Shortfall() <= 0 {
				t.Errorf("%s already meets every target; the profile needs revisiting", name)
			}
		})
	}
}

// TestScaledCoverageValidateRejectsInconsistency proves the guards bite in
// both directions: each mutation below must be caught.
func TestScaledCoverageValidateRejectsInconsistency(t *testing.T) {
	cfg, err := catalog.DefaultConfig()
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	base := t96Profile(t)

	cases := []struct {
		name   string
		mutate func(*scaledcoverage.Profile)
		want   string
	}{
		{"drop a rule", func(p *scaledcoverage.Profile) { p.Rules = p.Rules[1:] }, "absent from the profile"},
		{"invent a rule", func(p *scaledcoverage.Profile) {
			p.Rules = append(p.Rules, scaledcoverage.RuleTarget{ID: "no_such_rule", Category: "trade", Status: scaledcoverage.StatusExcluded, Reason: "x"})
		}, "which the catalogue does not have"},
		{"exclude without a reason", func(p *scaledcoverage.Profile) {
			p.Rules[0].Status = scaledcoverage.StatusExcluded
			p.Rules[0].Reason = ""
		}, "carries no reason"},
		{"floor below the league floor", func(p *scaledcoverage.Profile) {
			for i := range p.Leagues {
				if p.Leagues[i].Basis == scaledcoverage.BasisFloor {
					p.Leagues[i].Target = 1
				}
			}
		}, "below the floor of"},
		{"forget the competition-less finding", func(p *scaledcoverage.Profile) {
			kept := p.Excluded[:0]
			for _, ex := range p.Excluded {
				if !strings.Contains(ex.What, "competition") {
					kept = append(kept, ex)
				}
			}
			p.Excluded = kept
		}, "does not record the competition-less stories"},
		{"target an unknown family", func(p *scaledcoverage.Profile) {
			p.Families[0].Family = "not_a_family"
		}, "not a rule catalogue category"},
		{"league targets stop summing", func(p *scaledcoverage.Profile) { p.Leagues[0].Target += 5 }, "sum to"},
		{"shares stop summing to one", func(p *scaledcoverage.Profile) { p.Leagues[0].Share += 0.2 }, "sum to"},
		{"wrong version", func(p *scaledcoverage.Profile) { p.Version = "0" }, "profile version"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := t96Profile(t)
			tc.mutate(&p)
			err := p.Validate(cfg)
			if err == nil {
				t.Fatalf("mutation %q was accepted", tc.name)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("mutation %q produced %q, want it to mention %q", tc.name, err, tc.want)
			}
		})
	}
	if err := base.Validate(cfg); err != nil {
		t.Fatalf("the unmutated profile must be valid: %v", err)
	}
}

func t96Article(id, comp, family string, actions ...string) evalcorpus.Article {
	a := evalcorpus.Article{
		ID:          id,
		Competition: comp,
		Annotation:  evalcorpus.Annotation{Family: family},
	}
	for _, act := range actions {
		a.Annotation.Events = append(a.Annotation.Events, evalcorpus.Event{
			Action: act, Person: "Some Person", Team: "some.team", Status: "asserted",
		})
	}
	return a
}
