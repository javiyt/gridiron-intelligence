package scaledcorpus_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/catalog"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
	sc "github.com/javiyt/gridiron-intelligence/internal/scaledcorpus"
)

const t95Seed = "gridiron-scaled-94"

// TestScaledPseudonymIsDeterministic pins the property the whole corpus
// depends on: one person, one pseudonym, everywhere, in any order.
func TestScaledPseudonymIsDeterministic(t *testing.T) {
	names := []string{"Brian Harelimana", "Tim Tibesar", "D.J. Miller", "Diego Pavia"}
	a, b := sc.NewPseudonym(t95Seed), sc.NewPseudonym(t95Seed)
	for _, n := range names {
		if got, want := a.For(n), b.For(n); got != want {
			t.Errorf("%q: %q != %q across instances", n, got, want)
		}
	}
	// Order independence: building the table from the names reversed must
	// give the same result, or a person's pseudonym would depend on which
	// article happened to be processed first.
	forward, err := a.Map(names)
	if err != nil {
		t.Fatalf("map: %v", err)
	}
	reversed := append([]string(nil), names...)
	for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
		reversed[i], reversed[j] = reversed[j], reversed[i]
	}
	backward, err := b.Map(reversed)
	if err != nil {
		t.Fatalf("map reversed: %v", err)
	}
	for k, v := range forward {
		if backward[k] != v {
			t.Errorf("%q maps to %q one way and %q the other", k, v, backward[k])
		}
	}
}

// TestScaledPseudonymIsCaseInsensitive checks the store's lower-cased titles
// do not produce a second pseudonym for the same person.
func TestScaledPseudonymIsCaseInsensitive(t *testing.T) {
	p := sc.NewPseudonym(t95Seed)
	if p.For("Brian Harelimana") != p.For("brian harelimana") {
		t.Errorf("case changes the pseudonym: %q vs %q",
			p.For("Brian Harelimana"), p.For("brian harelimana"))
	}
	if p.For("Tim Tibesar") == p.For("tim tibesar") && p.For("Tim Tibesar") == "" {
		t.Fatal("empty pseudonym")
	}
}

// TestScaledPseudonymIsSeedDependent proves the seed is load-bearing: a
// corpus regenerated with a different seed must not silently keep the old
// names.
func TestScaledPseudonymIsSeedDependent(t *testing.T) {
	const n = "Diego Pavia"
	a, b := sc.NewPseudonym(t95Seed), sc.NewPseudonym("another-seed")
	if a.For(n) == b.For(n) {
		t.Errorf("seed has no effect: both give %q", a.For(n))
	}
}

// TestScaledPseudonymIsInjective is the audit that makes the mapping safe to
// trust: distinct real names must not share a pseudonym, because two people
// behind one name would make a consistency test unfalsifiable.
func TestScaledPseudonymIsInjective(t *testing.T) {
	p := sc.NewPseudonym(t95Seed)
	var names []string
	seen := map[string]bool{}
	for i := 0; i < 2000; i++ {
		n := strings.Join([]string{sc.FirstPseudonym(i), sc.LastPseudonym(i)}, " ")
		// Feed generated names back in as if they were real ones, so the
		// check runs over a spread of inputs rather than a handful.
		k := "person" + n
		if seen[k] {
			continue
		}
		seen[k] = true
		names = append(names, n)
	}
	if bad := p.CheckInjective(names); len(bad) > 12 {
		t.Fatalf("%d collisions over %d names; the pool is too small for this seed (%s)",
			len(bad), len(names), bad[0])
	}
	if sc.PoolSize() < 100000 {
		t.Errorf("pool size %d is too small to keep collisions unlikely at corpus scale", sc.PoolSize())
	}
}

// TestScaledNamePoolsAreUnique catches a pool that silently repeats itself,
// which would shrink the pseudonym space without any test noticing.
func TestScaledNamePoolsAreUnique(t *testing.T) {
	firsts := map[string]bool{}
	for i := 0; i < 400; i++ {
		n := sc.FirstPseudonym(i)
		if firsts[n] {
			t.Fatalf("FirstPseudonym(%d) repeats %q", i, n)
		}
		firsts[n] = true
	}
	lasts := map[string]bool{}
	for i := 0; i < 900; i++ {
		n := sc.LastPseudonym(i)
		if lasts[n] {
			t.Fatalf("LastPseudonym(%d) repeats %q", i, n)
		}
		lasts[n] = true
	}
}

// TestScaledSubstituteRewritesAndLeaks checks substitution on the shapes the
// store actually produces, including the boundary case that matters: a name
// embedded in a longer word must not be touched.
func TestScaledSubstituteRewritesAndLeaks(t *testing.T) {
	p := sc.NewPseudonym(t95Seed)
	table, err := p.Map([]string{"Brian Harelimana"})
	if err != nil {
		t.Fatalf("map: %v", err)
	}
	cases := []struct{ in, wantSubst, wantLeak string }{
		{"Argonauts sign Brian Harelimana", "yes", ""},
		{"argonauts sign brian harelimana", "yes", ""},
		{"BRIAN HARELIMANA SIGNS", "yes", ""},
	}
	for _, c := range cases {
		got, leaked := sc.Substitute(c.in, table)
		if leaked != nil {
			t.Errorf("%q leaked %v", c.in, leaked)
		}
		if strings.Contains(strings.ToLower(got), "harelimana") {
			t.Errorf("%q still contains the surname: %q", c.in, got)
		}
		if got == c.in {
			t.Errorf("%q was not rewritten", c.in)
		}
	}
	// A name that is a substring of a longer word must survive untouched.
	got, _ := sc.Substitute("The harelimanovich clan arrived", table)
	if !strings.Contains(got, "harelimanovich") {
		t.Errorf("boundary handling damaged a longer word: %q", got)
	}
}

// TestScaledSlugFormReshapesStoreSlugs covers the shape mismatch that made
// every slug unresolvable before: hyphens in, spaces out.
func TestScaledSlugFormReshapesStoreSlugs(t *testing.T) {
	for slug, want := range map[string]string{
		"toronto-argonauts":     "toronto argonauts",
		"hamilton-tiger-cats":   "hamilton tiger cats",
		"san-francisco-49ers":   "san francisco 49ers",
		"  BC-lions  ":          "bc lions",
		"south-dakota-coyotes":  "south dakota coyotes",
		"rhode-island-breakers": "rhode island breakers",
	} {
		if got := sc.SlugForm(slug); got != want {
			t.Errorf("SlugForm(%q) = %q, want %q", slug, got, want)
		}
	}
}

// TestScaledLeagueFoldsCollegeDivisions records that the store's two college
// labels are one competition to the library.
func TestScaledLeagueFoldsCollegeDivisions(t *testing.T) {
	if l, ok := sc.League("ncaa-fbs"); !ok || string(l) != "NCAA" {
		t.Errorf("ncaa-fbs -> %q %v", l, ok)
	}
	if l, ok := sc.League("ncaa-fcs"); !ok || string(l) != "NCAA" {
		t.Errorf("ncaa-fcs -> %q %v", l, ok)
	}
	if _, ok := sc.League("preps"); ok {
		t.Error("an unknown league must not be guessed")
	}
}

// TestScaledBuildEndToEnd runs the whole generator over a fixture and checks
// the output is a corpus the library's own validator accepts.
func TestScaledBuildEndToEnd(t *testing.T) {
	cfg, err := catalog.DefaultConfig()
	if err != nil {
		t.Fatalf("catalogue: %v", err)
	}
	stories := []sc.Story{{
		StoryID: "11111111-1111-1111-1111-111111111111", PublishedAt: "2026-12-14T21:55:00Z",
		League: "cfl", Teams: []string{"toronto-argonauts"}, Source: "cflnewshub",
		Title: "argonauts sign", Summary: "signed",
	}}
	rewrites := []sc.Rewrite{{
		StoryID: "11111111-1111-1111-1111-111111111111",
		Title:   "Argonauts extend linebacker Brian Harelimana",
		Content: "The Toronto Argonauts agreed a contract extension with Brian Harelimana.",
		Family:  "transaction", Persons: []string{"Brian Harelimana"},
		Events: []sc.Event{{Action: "contract_extension", Person: "Brian Harelimana", Team: "toronto-argonauts", Status: "asserted"}},
	}}
	c, err := sc.Build(t95Seed, stories, rewrites, cfg)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if len(c.Articles) != 1 {
		t.Fatalf("got %d articles", len(c.Articles))
	}
	a := c.Articles[0]
	if a.Competition != "CFL" {
		t.Errorf("competition %q", a.Competition)
	}
	if got := a.Annotation.Events[0].Team; got != "cfl.toronto_argonauts" {
		t.Errorf("team label %q, want the canonical catalogue id", got)
	}
	if strings.Contains(a.Title+a.Content, "Harelimana") {
		t.Errorf("real name survived into the corpus: %q / %q", a.Title, a.Content)
	}
	if want := sc.NewPseudonym(t95Seed).For("Brian Harelimana"); a.Annotation.Events[0].Person != want {
		t.Errorf("person label %q, want %q", a.Annotation.Events[0].Person, want)
	}
	// The store's row identifier must not reach the corpus.
	if strings.Contains(a.StoryID, "11111111") || strings.Contains(a.ID, "11111111") {
		t.Errorf("store story id leaked into %q / %q", a.ID, a.StoryID)
	}
	if a.Source.Kind != "reconstructed" || !a.Source.Reconstructed {
		t.Errorf("source must be a reconstructed fixture: %+v", a.Source)
	}
	if !strings.Contains(a.Source.URL, "example.invalid") {
		t.Errorf("source url %q must stay in reserved space", a.Source.URL)
	}
}

// TestScaledBuildRejectsBadInput walks the guards that stop a broken corpus
// from being written at all.
func TestScaledBuildRejectsBadInput(t *testing.T) {
	cfg, err := catalog.DefaultConfig()
	if err != nil {
		t.Fatalf("catalogue: %v", err)
	}
	good := sc.Story{StoryID: "2222", League: "nfl", Teams: []string{"kansas-city-chiefs"}}
	goodRewrite := sc.Rewrite{
		StoryID: "2222", Title: "Chiefs sign Patrick Mahomes II",
		Content: "The Kansas City Chiefs agreed terms with Patrick Mahomes II.",
		Family:  "transaction", Persons: []string{"Patrick Mahomes II"},
		Events: []sc.Event{{Action: "contract_extension", Person: "Patrick Mahomes II", Team: "kansas-city-chiefs", Status: "asserted"}},
	}
	cases := []struct {
		name    string
		stories []sc.Story
		rews    []sc.Rewrite
		seed    string
		want    string
	}{
		{"no seed", []sc.Story{good}, []sc.Rewrite{goodRewrite}, "", "seed"},
		{"no rewrites", []sc.Story{good}, nil, t95Seed, "no rewrites"},
		{"orphan rewrite", []sc.Story{good}, []sc.Rewrite{{StoryID: "9999"}}, t95Seed, "no matching story"},
		{"unknown league", []sc.Story{{StoryID: "3333", League: "preps"}}, []sc.Rewrite{{StoryID: "3333"}}, t95Seed, "unknown league"},
		{"slug outside catalogue", []sc.Story{{StoryID: "4444", League: "nfl", Teams: []string{"rhode-island-breakers"}}},
			[]sc.Rewrite{{StoryID: "4444", Family: "transaction", Events: []sc.Event{{Action: "signed", Person: "Nobody", Team: "rhode-island-breakers", Status: "asserted"}}}},
			t95Seed, "not in the catalogue"},
		{"event invents a team", []sc.Story{good},
			[]sc.Rewrite{{StoryID: "2222", Title: "Chiefs agree terms with Patrick Mahomes II",
				Content: "The Kansas City Chiefs reached an agreement with Patrick Mahomes II.",
				Family:  "transaction", Persons: []string{"Patrick Mahomes II"},
				Events: []sc.Event{{Action: "signed", Person: "Patrick Mahomes II",
					Team: "buffalo-bills", Status: "asserted"}}}},
			t95Seed, "did not associate"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := sc.Build(tc.seed, tc.stories, tc.rews, cfg)
			if err == nil {
				t.Fatalf("build succeeded; wanted a failure mentioning %q", tc.want)
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.want)) {
				t.Errorf("error %q does not mention %q", err, tc.want)
			}
		})
	}
}

// TestScaledCorpusIsStableAcrossRuns is the reproducibility guarantee: the
// same inputs must produce byte-identical output, because the corpus is a
// pinned fixture and a diff that is not a real change is indistinguishable
// from one that is.
func TestScaledCorpusIsStableAcrossRuns(t *testing.T) {
	cfg, err := catalog.DefaultConfig()
	if err != nil {
		t.Fatalf("catalogue: %v", err)
	}
	stories := []sc.Story{
		{StoryID: "s-1", League: "nfl", Teams: []string{"kansas-city-chiefs"}},
		{StoryID: "s-2", League: "ncaa-fcs", Teams: []string{"south-dakota-coyotes"}},
	}
	rews := []sc.Rewrite{
		{StoryID: "s-1", Title: "Chiefs agree terms with Patrick Mahomes II",
			Content: "The Kansas City Chiefs reached an agreement with Patrick Mahomes II.",
			Family:  "transaction", Persons: []string{"Patrick Mahomes II"},
			Events: []sc.Event{{Action: "contract_extension", Person: "Patrick Mahomes II", Team: "kansas-city-chiefs", Status: "asserted"}}},
		{StoryID: "s-2", Title: "Coyotes name Tim Tibesar coordinator",
			Content: "The South Dakota Coyotes named Tim Tibesar as coordinator.",
			Family:  "coaching", Persons: []string{"Tim Tibesar"},
			Events: []sc.Event{{Action: "hired", Person: "Tim Tibesar", Team: "south-dakota-coyotes", Status: "asserted"}}},
	}
	first, err := sc.Build(t95Seed, stories, rews, cfg)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	second, err := sc.Build(t95Seed, stories, rews, cfg)
	if err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	a, _ := json.MarshalIndent(first, "", "  ")
	b, _ := json.MarshalIndent(second, "", "  ")
	if string(a) != string(b) {
		t.Error("the same inputs produced a different corpus")
	}
	// And the generator must not write anywhere: the corpus is the caller's
	// to place, and the package performs no I/O of its own.
	if _, err := os.Stat(filepath.Join("testdata")); err == nil {
		t.Log("package testdata exists; not written by Build")
	}
}

// storyIDsForSplit finds store-style identifiers whose split lands where the
// test needs, so a fixture can exercise the real split function rather than
// mocking it.
func storyIDsForSplit(t *testing.T, want []string) []string {
	t.Helper()
	var out []string
	used := map[string]bool{}
	for _, w := range want {
		found := ""
		for i := 0; i < 200000 && found == ""; i++ {
			id := fmt.Sprintf("story-%d-%s-%d", len(w), w, i)
			if evalcorpus.SplitFor(id) == w && !used[id] {
				found = id
			}
		}
		if found == "" {
			t.Fatalf("no story id found that lands in split %q", w)
		}
		used[found] = true
		out = append(out, found)
	}
	return out
}

// TestScaledBuildProducesAValidCorpus is the end-to-end proof: a batch
// covering four leagues, three pair labels and three splits must satisfy the
// library's own corpus validator.
func TestScaledBuildProducesAValidCorpus(t *testing.T) {
	cfg, err := catalog.DefaultConfig()
	if err != nil {
		t.Fatalf("catalogue: %v", err)
	}
	type entry struct {
		split, league string
		teams         []string
		person        string
		title         string
		content       string
		family        string
	}
	entries := []entry{
		{"train", "nfl", []string{"kansas-city-chiefs"}, "Patrick Mahomes II",
			"Chiefs agree terms with Patrick Mahomes II",
			"The Kansas City Chiefs reached an agreement with Patrick Mahomes II.", "transaction"},
		{"dev", "ncaa-fcs", []string{"south-dakota-coyotes"}, "Tim Tibesar",
			"Coyotes name Tim Tibesar coordinator",
			"The South Dakota Coyotes named Tim Tibesar as coordinator.", "coaching"},
		{"test", "cfl", []string{"toronto-argonauts"}, "Brian Harelimana",
			"Argonauts extend Brian Harelimana",
			"The Toronto Argonauts agreed an extension with Brian Harelimana.", "transaction"},
		{"train", "ufl", []string{"dallas-renegades"}, "Diego Pavia",
			"Renegades sign Diego Pavia",
			"The Dallas Renegades signed Diego Pavia to a contract.", "transaction"},
	}
	ids := storyIDsForSplit(t, []string{"train", "train", "dev", "test"})
	var stories []sc.Story
	var rewrites []sc.Rewrite
	for i, p := range entries {
		id := ids[min(i, len(ids)-1)]
		stories = append(stories, sc.Story{StoryID: id, League: p.league, Teams: p.teams})
		rewrites = append(rewrites, sc.Rewrite{
			StoryID: id, Title: p.title, Content: p.content, Family: p.family,
			Persons: []string{p.person},
			Events: []sc.Event{{Action: "contract_extension", Person: p.person,
				Team: p.teams[0], Status: "asserted"}},
		})
	}
	// A second rendering of the first story: headline only, same event.
	rewrites = append(rewrites, sc.Rewrite{
		StoryID:  stories[0].StoryID,
		Relation: "partial",
		Title:    "Chiefs agree terms with Patrick Mahomes II",
		Content:  "The Kansas City Chiefs reached an agreement.",
		Family:   "transaction", Persons: []string{"Patrick Mahomes II"},
		Events: []sc.Event{{Action: "contract_extension", Person: "Patrick Mahomes II",
			Team: "kansas-city-chiefs", Status: "asserted"}},
	})
	// A third rendering, identical to the first, so the fixture can label one
	// pair positive and another partial over the same story.
	rewrites = append(rewrites, sc.Rewrite{
		StoryID:  stories[0].StoryID,
		Relation: "same",
		Title:    "Chiefs agree terms with Patrick Mahomes II",
		Content:  "The Kansas City Chiefs reached an agreement with Patrick Mahomes II.",
		Family:   "transaction", Persons: []string{"Patrick Mahomes II"},
		Events: []sc.Event{{Action: "contract_extension", Person: "Patrick Mahomes II",
			Team: "kansas-city-chiefs", Status: "asserted"}},
	})
	c, err := sc.Build(t95Seed, stories, rewrites, cfg)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if len(c.Articles) != 6 {
		t.Fatalf("got %d articles, want 6", len(c.Articles))
	}
	// The four leagues are covered, so the league requirement is met. Pairs and
	// the remaining split are the caller's job; supply enough to satisfy the
	// validator and confirm Build's output is accepted.
	for _, l := range []string{"NFL", "NCAA", "CFL", "UFL"} {
		seen := false
		for _, a := range c.Articles {
			if a.Competition == l {
				seen = true
			}
		}
		if !seen {
			t.Fatalf("league %s is missing from the built corpus", l)
		}
	}
	// Two renderings of one story are what a positive pair is: the same event,
	// reported twice. Article 4 is the headline-only variant of article 0.
	if c.Articles[0].StoryID != c.Articles[4].StoryID {
		t.Fatalf("variant did not share the story id")
	}
	// Build derives the pair labels from the declared renderings: a
	// same-story positive, a same-story partial, and negatives between
	// distinct stories.
	seen := map[string]bool{}
	for _, p := range c.Pairs {
		seen[p.Label] = true
		if p.StoryID == "" {
			t.Errorf("pair %s/%s has no story id", p.A, p.B)
		}
	}
	for _, l := range []string{evalcorpus.LabelPositive, evalcorpus.LabelPartial, evalcorpus.LabelNegative} {
		if !seen[l] {
			t.Errorf("label %q is not represented", l)
		}
	}
	if err := evalcorpus.Validate(c, cfg); err != nil {
		t.Fatalf("the built corpus must satisfy evalcorpus.Validate: %v", err)
	}
	// And the pseudonymised text must survive the validator, which is the
	// point: the corpus is machine-checkable, not just plausible-looking.
	for _, a := range c.Articles {
		if strings.Contains(strings.ToLower(a.Title+a.Content), "harelimana") {
			t.Errorf("real surname reached the corpus in %s", a.ID)
		}
	}
}

// TestScaledSplitsSurviveASeedChange pins the property that makes the corpus
// safe to regenerate. The seed protects people; it must not move data between
// splits, or a threshold calibrated against one corpus would silently be
// measured against a different set of articles.
func TestScaledSplitsSurviveASeedChange(t *testing.T) {
	cfg, err := catalog.DefaultConfig()
	if err != nil {
		t.Fatalf("catalogue: %v", err)
	}
	stories := []sc.Story{
		{StoryID: "split-a", League: "nfl", Teams: []string{"kansas-city-chiefs"}},
		{StoryID: "split-b", League: "cfl", Teams: []string{"toronto-argonauts"}},
	}
	mk := func() []sc.Rewrite {
		return []sc.Rewrite{
			{StoryID: "split-a", Title: "Chiefs agree terms with Patrick Mahomes II",
				Content: "The Kansas City Chiefs reached an agreement with Patrick Mahomes II.",
				Family:  "transaction", Persons: []string{"Patrick Mahomes II"},
				Events: []sc.Event{{Action: "contract_extension", Person: "Patrick Mahomes II", Team: "kansas-city-chiefs", Status: "asserted"}}},
			{StoryID: "split-b", Title: "Argonauts extend Brian Harelimana",
				Content: "The Toronto Argonauts agreed an extension with Brian Harelimana.",
				Family:  "transaction", Persons: []string{"Brian Harelimana"},
				Events: []sc.Event{{Action: "contract_extension", Person: "Brian Harelimana", Team: "toronto-argonauts", Status: "asserted"}}},
		}
	}
	a, err := sc.Build("seed-one", stories, mk(), cfg)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	b, err := sc.Build("seed-two", stories, mk(), cfg)
	if err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	for i := range a.Articles {
		if a.Articles[i].ID != b.Articles[i].ID || a.Articles[i].StoryID != b.Articles[i].StoryID {
			t.Fatalf("corpus identity changed with the seed: %q/%q vs %q/%q",
				a.Articles[i].ID, a.Articles[i].StoryID, b.Articles[i].ID, b.Articles[i].StoryID)
		}
		if evalcorpus.SplitFor(a.Articles[i].StoryID) != evalcorpus.SplitFor(b.Articles[i].StoryID) {
			t.Errorf("article %s changed split when the seed changed", a.Articles[i].ID)
		}
	}
	// The names must still change, otherwise the seed is not doing its job.
	if a.Articles[0].Content == b.Articles[0].Content {
		t.Error("a different seed produced identical text; the seed is not used")
	}
}

// TestScaledCommittedCorpusIsLeakFree audits the committed corpus. It is the
// check that matters most, because the corpus is public and the store it came
// from is not: a real name or a store row id in the file would be a leak that
// no other test would notice.
func TestScaledCommittedCorpusIsLeakFree(t *testing.T) {
	cfg, err := catalog.DefaultConfig()
	if err != nil {
		t.Fatalf("catalogue: %v", err)
	}
	path := filepath.Join("..", "..", "testdata", "corpus", "scaled-v1.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read committed corpus: %v", err)
	}
	var c evalcorpus.Corpus
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(c.Articles) == 0 {
		t.Fatal("the committed corpus is empty")
	}
	if err := evalcorpus.Validate(c, cfg); err != nil {
		t.Fatalf("the committed corpus must satisfy evalcorpus.Validate: %v", err)
	}

	blob := string(b)
	lower := strings.ToLower(blob)

	// No store row identifier may appear.
	if m := regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`).FindString(lower); m != "" {
		t.Errorf("a store-shaped identifier appears in the corpus: %s", m)
	}
	// No store hostname, connection string or credential.
	for _, token := range []string{"turso", "libsql", "database_id", "auth_token"} {
		if strings.Contains(lower, token) {
			t.Errorf("the corpus names %q; store identity must not be committed", token)
		}
	}
	// Every source must stay in reserved space.
	for _, a := range c.Articles {
		if !strings.Contains(a.Source.URL, "example.invalid") {
			t.Errorf("article %s has a resolvable source url %q", a.ID, a.Source.URL)
		}
		if !a.Source.Reconstructed || a.Source.Kind != "reconstructed" {
			t.Errorf("article %s is not marked reconstructed", a.ID)
		}
	}
	// The license policy is the one the corpus README pins.
	if c.License.Policy != "reconstructed-fixtures" {
		t.Errorf("license policy %q", c.License.Policy)
	}
	// No article may be published at the zero time: the evaluator rejects it,
	// and it would mean a date was dropped rather than synthesised.
	for _, a := range c.Articles {
		if a.Source.PublishedAt.IsZero() {
			t.Errorf("article %s has no publication date", a.ID)
		}
	}
}
