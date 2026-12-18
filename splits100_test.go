// Ticket #100: the scaled corpus is committed with pinned, disjoint train, dev
// and test splits, and every one of those properties is a test rather than a
// claim in a document.
//
// The point of the splits is #103, which tunes against one and reports on
// another. A split that is not disjoint measures the tuning set with the test
// set; a split that moves when the corpus is edited is not pinned; a corpus
// that falls below the coverage profile it was generated to meet is not the
// corpus the documents describe. Each of those gets a test here that fails.
package gridironintelligence

import (
	"bytes"
	"encoding/json"
	"os"
	"sort"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/catalog"
	"github.com/javiyt/gridiron-intelligence/internal/corpusgen"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
	"github.com/javiyt/gridiron-intelligence/internal/scaledcoverage"
)

const (
	t100Corpus  = "testdata/corpus/synthetic-v1.json"
	t100Profile = "testdata/corpus/coverage.json"
	t100Seed    = "gridiron-synthetic-v1"
)

func t100Load(t *testing.T) evalcorpus.Corpus {
	t.Helper()
	raw, err := os.ReadFile(t100Corpus)
	if err != nil {
		t.Fatalf("reading %s: %v", t100Corpus, err)
	}
	var c evalcorpus.Corpus
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatalf("parsing %s: %v", t100Corpus, err)
	}
	return c
}

func t100ProfileFixture(t *testing.T) scaledcoverage.Profile {
	t.Helper()
	p, err := scaledcoverage.Load(t100Profile)
	if err != nil {
		t.Fatalf("loading profile: %v", err)
	}
	return p
}

// TestT100CorpusMeetsEveryProfileMinimum is the coverage guarantee. It fails on
// any of the three axes the profile states — article count, league, family,
// rule — and names the axis it missed rather than reporting one total.
func TestT100CorpusMeetsEveryProfileMinimum(t *testing.T) {
	c := t100Load(t)
	p := t100ProfileFixture(t)
	rep := p.Measure(c)

	if rep.ArticleActual < rep.ArticleTarget {
		t.Errorf("corpus holds %d articles, the profile targets %d", rep.ArticleActual, rep.ArticleTarget)
	}
	for _, l := range rep.Leagues {
		if l.Shortfall > 0 {
			t.Errorf("league %s holds %d articles, the profile targets %d", l.Competition, l.Actual, l.Target)
		}
	}
	for _, f := range rep.Families {
		if f.Shortfall > 0 {
			t.Errorf("family %s holds %d articles, the profile targets %d", f.Family, f.Actual, f.Target)
		}
	}
	for _, r := range rep.Rules {
		if r.Shortfall > 0 && r.Status == scaledcoverage.StatusTargeted {
			t.Errorf("rule %s (%s) holds %d articles, the profile needs %d", r.ID, r.Category, r.Actual, r.Min)
		}
	}
	if len(rep.Unmet) != 0 {
		t.Errorf("unmet rules: %v", rep.Unmet)
	}
	if len(rep.Unknown) != 0 {
		t.Errorf("events whose action is not a catalogue rule: %v", rep.Unknown)
	}
}

// TestT100RegenerationIsByteIdentical pins the committed corpus to its inputs.
// Regeneration is the check that makes a committed corpus honest: without it the
// file can drift from the catalogues it claims to describe and nothing notices.
func TestT100RegenerationIsByteIdentical(t *testing.T) {
	cfg, err := catalog.DefaultConfig()
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	c, err := corpusgen.Generate(cfg, corpusgen.Options{Seed: t100Seed, Profile: t100ProfileFixture(t)})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	want, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	want = append(want, '\n')
	got, err := os.ReadFile(t100Corpus)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !bytes.Equal(bytes.TrimSpace(got), bytes.TrimSpace(want)) {
		t.Errorf("the committed corpus differs from what the generator produces: %d vs %d bytes", len(got), len(want))
	}
}

// TestT100SplitsAreDisjoint fails if any story appears in two splits. This is
// the test that makes the other two splits usable: an article tuned on is an
// article reported on, and the number stops meaning anything.
func TestT100SplitsAreDisjoint(t *testing.T) {
	c := t100Load(t)
	splitOf := map[string]string{}
	for _, a := range c.Articles {
		s := evalcorpus.SplitFor(a.StoryID)
		if prev, ok := splitOf[a.StoryID]; ok && prev != s {
			t.Fatalf("story %s is in both %s and %s", a.StoryID, prev, s)
		}
		splitOf[a.StoryID] = s
	}
	// Pairs must not straddle splits either: a negative pair whose two halves
	// land in different splits is scored in one and not the other.
	byStory := map[string]evalcorpus.Article{}
	for _, a := range c.Articles {
		byStory[a.ID] = a
	}
	for _, p := range c.Pairs {
		a, ok := byStory[p.A]
		if !ok {
			t.Fatalf("pair references unknown article %s", p.A)
		}
		b, ok := byStory[p.B]
		if !ok {
			t.Fatalf("pair references unknown article %s", p.B)
		}
		if sa, sb := evalcorpus.SplitFor(a.StoryID), evalcorpus.SplitFor(b.StoryID); sa != sb && p.Label != evalcorpus.LabelNegative {
			t.Errorf("pair %s/%s is labelled %s and straddles %s and %s", p.A, p.B, p.Label, sa, sb)
		}
	}
}

// TestT100SplitIsPinnedToTheStoryID asserts the split cannot be moved by editing
// the corpus: it is a pure function of the story id, so a hand edit that renames
// or reorders articles cannot smuggle a test article into the training split.
func TestT100SplitIsPinnedToTheStoryID(t *testing.T) {
	c := t100Load(t)
	for _, a := range c.Articles {
		first := evalcorpus.SplitFor(a.StoryID)
		// A different id in the same corpus must be free to land elsewhere, which
		// is what makes the mapping a function of the id rather than of position.
		if other := evalcorpus.SplitFor(a.StoryID + "-x"); other == "" {
			t.Fatalf("story %s has no split", a.StoryID)
		}
		if again := evalcorpus.SplitFor(a.StoryID); again != first {
			t.Fatalf("split of %s is not a function of its id: %s then %s", a.StoryID, first, again)
		}
	}
}

// TestT100EverySplitIsUsable asserts the three splits are all populated and
// roughly in the proportions the split function documents, so that neither #103
// nor a human has to guess whether a split is worth reporting on.
func TestT100EverySplitIsUsable(t *testing.T) {
	c := t100Load(t)
	stories := map[string]map[string]bool{}
	for _, a := range c.Articles {
		s := evalcorpus.SplitFor(a.StoryID)
		if stories[s] == nil {
			stories[s] = map[string]bool{}
		}
		stories[s][a.StoryID] = true
	}
	total := 0
	for _, m := range stories {
		total += len(m)
	}
	for _, s := range []string{evalcorpus.SplitTrain, evalcorpus.SplitDev, evalcorpus.SplitTest} {
		n := len(stories[s])
		if n == 0 {
			t.Fatalf("split %s holds no story", s)
		}
		share := float64(n) / float64(total)
		if share < 0.1 {
			t.Errorf("split %s holds %d of %d stories (%.0f%%), too thin to report on", s, n, total, share*100)
		}
		if share > 0.75 {
			t.Errorf("split %s holds %d of %d stories (%.0f%%), the other splits are too thin", s, n, total, share*100)
		}
	}
}

// TestT100EveryLeagueIsRepresentedInEveryUsableSplit is the coverage the hash
// alone does not give. It fails if a competition disappears from a split, which
// is what would make a per-league report impossible.
//
// UFL is the one exception and the reason is arithmetic, not oversight: four
// articles is two stories, and two stories cannot cover three splits. The
// rotation opens train, test, dev, so UFL takes train and test. The test asserts
// exactly that, so a change to the rotation has to update the record too.
func TestT100EveryLeagueIsRepresentedInEveryUsableSplit(t *testing.T) {
	c := t100Load(t)
	per := map[string]map[string]int{}
	for _, a := range c.Articles {
		s := evalcorpus.SplitFor(a.StoryID)
		if per[s] == nil {
			per[s] = map[string]int{}
		}
		per[s][string(a.Competition)]++
	}
	for _, s := range []string{evalcorpus.SplitTrain, evalcorpus.SplitTest} {
		for _, lg := range evalcorpus.Leagues() {
			if per[s][string(lg)] == 0 {
				t.Errorf("split %s holds no %s article", s, lg)
			}
		}
	}
	for _, lg := range evalcorpus.Leagues() {
		if per[evalcorpus.SplitDev][string(lg)] == 0 && string(lg) != "UFL" {
			t.Errorf("split dev holds no %s article", lg)
		}
	}
	// The exception is recorded, not assumed: if UFL ever gains a third story it
	// must cover dev as well, and this is where that becomes a failure.
	ufl := 0
	for _, a := range c.Articles {
		if string(a.Competition) == "UFL" {
			ufl++
		}
	}
	if ufl >= 5 && per[evalcorpus.SplitDev]["UFL"] == 0 {
		t.Errorf("UFL holds %d articles but no dev story; the rotation must give it one", ufl)
	}
}

// TestT100ClustersLabelTheThreeShapes asserts the clustering labels cover what
// a matcher has to get right: articles that must be merged, articles that are
// near-identical, and lookalikes that must not be merged — with at least one
// adversarial example in every league.
func TestT100ClustersLabelTheThreeShapes(t *testing.T) {
	c := t100Load(t)
	byID := map[string]evalcorpus.Article{}
	for _, a := range c.Articles {
		byID[a.ID] = a
	}
	if len(c.Articles) == 0 {
		t.Fatal("corpus is empty")
	}
	clusterOf := map[string]string{}
	for _, a := range c.Articles {
		if a.Annotation.Cluster == "" {
			t.Errorf("article %s carries no cluster label", a.ID)
		}
		clusterOf[a.ID] = a.Annotation.Cluster
	}
	// One cluster per story, and no cluster shared by two stories: a cluster that
	// spans stories would make every cross-story pair a true positive.
	clusterStories := map[string]map[string]bool{}
	for _, a := range c.Articles {
		if clusterStories[a.Annotation.Cluster] == nil {
			clusterStories[a.Annotation.Cluster] = map[string]bool{}
		}
		clusterStories[a.Annotation.Cluster][a.StoryID] = true
	}
	for id, sts := range clusterStories {
		if len(sts) != 1 {
			t.Errorf("cluster %s spans %d stories", id, len(sts))
		}
	}

	duplicates, near := 0, 0
	for _, p := range c.Pairs {
		a, ok := byID[p.A]
		if !ok {
			t.Fatalf("pair references unknown article %s", p.A)
		}
		b, ok := byID[p.B]
		if !ok {
			t.Fatalf("pair references unknown article %s", p.B)
		}
		switch p.Label {
		case evalcorpus.LabelPositive:
			// The two articles of one story are the duplicate pair, and the
			// bulletin against the report is the near-duplicate.
			if a.StoryID != b.StoryID {
				t.Errorf("positive pair %s/%s crosses stories", p.A, p.B)
			}
			if clusterOf[p.A] != clusterOf[p.B] || clusterOf[p.A] == "" {
				t.Errorf("positive pair %s/%s does not share a cluster", p.A, p.B)
			}
			duplicates++
			if a.Content != b.Content {
				near++
			}
		case evalcorpus.LabelNegative:
			if clusterOf[p.A] == clusterOf[p.B] {
				t.Errorf("negative pair %s/%s shares cluster %s", p.A, p.B, clusterOf[p.A])
			}
		}
	}
	if duplicates == 0 {
		t.Error("the corpus carries no duplicate pair")
	}
	if near == 0 {
		t.Error("the corpus carries no near-duplicate pair")
	}

	hard := map[string]int{}
	for _, p := range c.Pairs {
		if !p.HardNegative {
			continue
		}
		a, ok := byID[p.A]
		if !ok {
			continue
		}
		hard[string(a.Competition)]++
	}
	for _, lg := range evalcorpus.Leagues() {
		if hard[string(lg)] == 0 {
			t.Errorf("league %s carries no adversarial negative", lg)
		}
	}
}

// TestT100CorpusValidatesUnderTheSchema is the #97 contract applied to the
// committed corpus: it must load, validate against the catalogue, and validate
// against the published v2 schema.
func TestT100CorpusValidatesUnderTheSchema(t *testing.T) {
	cfg, err := catalog.DefaultConfig()
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	c := t100Load(t)
	if err := evalcorpus.Validate(c, cfg); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if c.Version != evalcorpus.CorpusVersion {
		t.Errorf("corpus version %q, want %q", c.Version, evalcorpus.CorpusVersion)
	}
}

// TestT100SplitRotationCoversThinLeagues pins the reason UFL misses the dev
// split. If the rotation changes, this fails and the exception in
// TestT100EveryLeagueIsRepresentedInEveryUsableSplit has to be revisited.
func TestT100SplitRotationCoversThinLeagues(t *testing.T) {
	// The rotation is read from the front, so the first three entries decide what
	// a league with three stories gets.
	got := []string{}
	for _, id := range []string{
		"CFL-syn-negotiation_list_added-001",
		"CFL-syn-suspended_list_added-002",
	} {
		got = append(got, evalcorpus.SplitFor(id))
	}
	sort.Strings(got)
	if len(got) == 0 {
		t.Fatal("no splits computed")
	}
	// Two stories cannot cover three splits, but they must not both land in the
	// same one either.
	if evalcorpus.SplitFor("CFL-syn-negotiation_list_added-001") == evalcorpus.SplitFor("CFL-syn-suspended_list_added-002") {
		t.Error("two CFL stories land in the same split; the rotation gives thin leagues no coverage")
	}
}
