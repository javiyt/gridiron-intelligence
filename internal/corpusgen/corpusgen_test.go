package corpusgen

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/catalog"
	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
	"github.com/javiyt/gridiron-intelligence/internal/scaledcorpus"
	"github.com/javiyt/gridiron-intelligence/internal/scaledcoverage"
)

// These tests build the corpus the way cmd/gencorpus does, so a change in the
// generator shows up as a change in a test rather than as a silent change in a
// committed file nobody re-reads.

const testSeed = "gridiron-synthetic-v1"

func testConfig(t *testing.T) domain.Config {
	t.Helper()
	cfg, err := catalog.DefaultConfig()
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	return cfg
}

// testProfile mirrors testdata/corpus/coverage.json. It is spelled out here
// rather than read so that the generator tests do no I/O; the CLI test in the
// root package loads the committed file and asserts the two agree.
func testProfile() scaledcoverage.Profile {
	return scaledcoverage.Profile{
		Version:       scaledcoverage.Version,
		LeagueFloor:   4,
		RuleFloor:     2,
		ArticleTarget: 96,
		Leagues: []scaledcoverage.LeagueTarget{
			{Competition: string(domain.NFL), Target: 61},
			{Competition: string(domain.NCAA), Target: 27},
			{Competition: string(domain.CFL), Target: 4, Basis: scaledcoverage.BasisFloor},
			{Competition: string(domain.UFL), Target: 4, Basis: scaledcoverage.BasisFloor},
		},
	}
}

func generate(t *testing.T, seed string) evalcorpus.Corpus {
	t.Helper()
	c, err := Generate(testConfig(t), Options{Seed: seed, Profile: testProfile()})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	return c
}

func encode(t *testing.T, c evalcorpus.Corpus) []byte {
	t.Helper()
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(c); err != nil {
		t.Fatalf("encode: %v", err)
	}
	return buf.Bytes()
}

// TestT98SameSeedIsByteIdentical is the ticket's first acceptance criterion. A
// corpus whose text drifts between runs makes every metric computed from it
// unverifiable, so the guarantee has to be a test and not a claim.
func TestT98SameSeedIsByteIdentical(t *testing.T) {
	first := encode(t, generate(t, testSeed))
	second := encode(t, generate(t, testSeed))
	if !bytes.Equal(first, second) {
		t.Fatalf("the same seed produced two corpora: %d vs %d bytes", len(first), len(second))
	}
	// A third build guards against hidden iteration order leaking into the
	// output between runs.
	third := encode(t, generate(t, testSeed))
	if !bytes.Equal(first, third) {
		t.Fatal("a third build differs: the generator carries state between runs")
	}
}

// TestT98DifferentSeedChangesTextNotIdentity pins what the seed is for. It
// varies the wording, never the shape: an article id names the slot the article
// fills, so a re-seeded corpus stays comparable to the one it replaces.
func TestT98DifferentSeedChangesTextNotIdentity(t *testing.T) {
	a := generate(t, testSeed)
	b := generate(t, "another-seed")

	idsA, idsB := articleIDs(a), articleIDs(b)
	if len(idsA) != len(idsB) {
		t.Fatalf("the seed changed the article count: %d vs %d", len(idsA), len(idsB))
	}
	for i := range idsA {
		if idsA[i] != idsB[i] {
			t.Fatalf("article %d changed identity: %q vs %q", i, idsA[i], idsB[i])
		}
	}

	same := 0
	for i := range a.Articles {
		if a.Articles[i].Content == b.Articles[i].Content {
			same++
		}
	}
	if same == len(a.Articles) {
		t.Fatal("a different seed produced identical text: the seed is not wired up")
	}

	teamsA, teamsB := labelledTeams(a), labelledTeams(b)
	if len(teamsA) == 0 {
		t.Fatal("the corpus labels no club at all")
	}
	sameTeams := true
	for team, n := range teamsA {
		if teamsB[team] != n {
			sameTeams = false
			break
		}
	}
	if sameTeams {
		t.Fatal("a different seed dealt the same clubs: the slot draws ignore the seed")
	}
}

// TestT98DrawsAreSeeded guards the hash directly. The corpus-level seed test
// alone would pass without it: the pseudonym table is seeded separately, so
// person names alone change between seeds even when every slot draw is fixed.
func TestT98DrawsAreSeeded(t *testing.T) {
	const id, slot = "nfl-syn-waived-001", "team"
	if draw("seed-a", id, slot) == draw("seed-b", id, slot) {
		t.Fatal("two seeds drew the same value: the seed does not reach the draws")
	}
	// The same inputs must give the same value, and a different slot or id must
	// not collide with it: a counter-based draw would shift every later article
	// when the catalogue grows a rule.
	first, again := draw("seed-a", id, slot), draw("seed-a", id, slot)
	if first != again {
		t.Fatal("the same inputs drew different values")
	}
	if draw("seed-a", id, slot) == draw("seed-a", id, "opponent") {
		t.Fatal("two slots drew the same value")
	}
	if draw("seed-a", id, slot) == draw("seed-a", id+"-x", slot) {
		t.Fatal("two ids drew the same value")
	}
}

// labelledTeams is the multiset of clubs a corpus labels, which is what the slot
// draws decide rather than the name vocabulary.
func labelledTeams(c evalcorpus.Corpus) map[string]int {
	out := map[string]int{}
	for _, a := range c.Articles {
		for _, ev := range a.Annotation.Events {
			if ev.Team != "" {
				out[ev.Team]++
			}
		}
	}
	return out
}

func articleIDs(c evalcorpus.Corpus) []string {
	out := make([]string, 0, len(c.Articles))
	for _, a := range c.Articles {
		out = append(out, a.ID)
	}
	return out
}

// TestT98EveryArticleIsReconstructedAndSynthetic is the ticket's provenance
// criterion. A generated corpus carrying a real URL invites a reader to treat it
// as a record of something that happened.
func TestT98EveryArticleIsReconstructedAndSynthetic(t *testing.T) {
	c := generate(t, testSeed)
	for _, a := range c.Articles {
		if a.Source.Kind != "reconstructed" {
			t.Errorf("%s: source kind %q, want reconstructed", a.ID, a.Source.Kind)
		}
		if !a.Source.Reconstructed {
			t.Errorf("%s: source is not marked reconstructed", a.ID)
		}
		if !strings.Contains(a.Source.URL, "example.invalid") {
			t.Errorf("%s: URL %q is not on a reserved domain", a.ID, a.Source.URL)
		}
		if a.Source.PublishedAt.IsZero() {
			t.Errorf("%s: no publication date", a.ID)
		}
	}
}

// nameShapedRe matches two consecutive capitalised words, the shape of a person
// name in prose. A template literal holding one has hard-coded somebody.
var nameShapedRe = regexp.MustCompile(`\b[A-Z][a-z]+ [A-Z][a-z]+\b`)

// slotRe matches a template placeholder.
var slotRe = regexp.MustCompile(`\{([a-z]+)\}`)

// knownSlots is the slot vocabulary the resolver fills.
var knownSlots = map[string]bool{
	"team": true, "opponent": true, "origin": true, "person": true,
	"role": true, "score": true, "venue": true, "date": true,
	"datelong": true, "award": true, "season": true, "round": true,
}

// TestT98TemplatesCannotEmitRealNames is the ticket's last acceptance
// criterion, read over the template set rather than over one corpus: a template
// that hard-codes a person or a venue would leak on every seed, not just this
// one. Only slots may stand where a name or a place belongs, and the literal
// text around them must not read as a name or name a real club.
func TestT98TemplatesCannotEmitRealNames(t *testing.T) {
	cfg := testConfig(t)
	ts, err := LoadTemplates(cfg)
	if err != nil {
		t.Fatalf("LoadTemplates: %v", err)
	}
	clubNames := map[string]bool{}
	for _, team := range cfg.Teams {
		clubNames[strings.ToLower(team.Name)] = true
	}

	for _, tpl := range ts.Templates {
		for _, text := range []string{tpl.Title, tpl.Content} {
			for _, m := range slotRe.FindAllStringSubmatch(text, -1) {
				if !knownSlots[m[1]] {
					t.Errorf("%s: template uses unknown slot {%s}", tpl.Action, m[1])
				}
			}
			literal := slotRe.ReplaceAllString(text, " ")
			if m := nameShapedRe.FindString(literal); m != "" {
				t.Errorf("%s: template literal %q contains %q, which reads as a person name", tpl.Action, literal, m)
			}
			for _, w := range strings.Fields(strings.ToLower(literal)) {
				if clubNames[w] {
					t.Errorf("%s: template literal %q names the real club %q", tpl.Action, literal, w)
				}
			}
		}
	}

	// The pools stand in for real things, so they have to say they are synthetic.
	for _, v := range ts.Venues {
		if !strings.HasPrefix(v, "Synthetic Venue ") {
			t.Errorf("venue %q does not read as synthetic", v)
		}
	}
}

// TestT98GeneratedNamesAreFromTheSyntheticPool closes the loop the template
// test opens: the people in the corpus come from the pseudonym vocabulary, so
// none of them is a real player.
func TestT98GeneratedNamesAreFromTheSyntheticPool(t *testing.T) {
	c := generate(t, testSeed)
	names := scaledcorpus.NewPseudonym(testSeed)
	pool := map[string]bool{}
	for i := 0; i < 100000; i++ {
		pool[names.SyntheticName(i)] = true
	}
	checked := 0
	for _, a := range c.Articles {
		for _, ev := range a.Annotation.Events {
			if ev.Person == "" {
				continue
			}
			checked++
			if !pool[ev.Person] {
				t.Fatalf("%s: person %q is not in the synthetic pool", a.ID, ev.Person)
			}
		}
	}
	if checked == 0 {
		t.Fatal("the corpus labels no person at all")
	}
}

// TestT98ParseTemplatesRejectsBadSets covers the checks LoadTemplates runs. The
// embedded set is correct, so loading it proves nothing; the failures have to be
// built here.
func TestT98ParseTemplatesRejectsBadSets(t *testing.T) {
	cfg := testConfig(t)
	one := Template{Action: "waived", Title: "{team} waive {person}", Content: "{team} waived {person}."}

	// Every rule of the catalogue needs a template, so each case below starts
	// from a complete set and perturbs it.
	full := templateSet{
		Version: "1",
		Venues:  []string{"Synthetic Venue 01"},
		Scores:  []string{"21-14"},
		Fillers: []string{"A club statement confirmed the announcement."},
	}
	for _, r := range cfg.Rules {
		tpl := one
		tpl.Action = r.ID
		full.Templates = append(full.Templates, tpl)
	}

	ok, err := parseTemplates(mustJSON(t, full), cfg)
	if err != nil {
		t.Fatalf("the complete set was rejected: %v", err)
	}
	if len(ok.Templates) != len(cfg.Rules) {
		t.Fatalf("decoded %d templates, want %d", len(ok.Templates), len(cfg.Rules))
	}

	cases := []struct {
		name string
		mut  func(*templateSet)
	}{
		{"duplicate template", func(s *templateSet) {
			s.Templates = append(append([]Template(nil), s.Templates...), one)
		}},
		{"rule without a template", func(s *templateSet) {
			s.Templates = s.Templates[1:]
		}},
		{"template for an unknown rule", func(s *templateSet) {
			s.Templates = append(append([]Template(nil), s.Templates...),
				Template{Action: "no_such_rule", Title: "x {team}", Content: "y {team}"})
		}},
		{"empty content", func(s *templateSet) {
			s.Templates[0].Content = "   "
		}},
		{"empty title", func(s *templateSet) {
			s.Templates[0].Title = ""
		}},
		{"no version", func(s *templateSet) { s.Version = "" }},
		{"no venue pool", func(s *templateSet) { s.Venues = nil }},
		{"no score pool", func(s *templateSet) { s.Scores = nil }},
		{"no filler", func(s *templateSet) { s.Fillers = nil }},
	}
	for _, tc := range cases {
		mutated := full
		mutated.Templates = append([]Template(nil), full.Templates...)
		tc.mut(&mutated)
		if _, err := parseTemplates(mustJSON(t, mutated), cfg); err == nil {
			t.Errorf("%s: accepted", tc.name)
		}
	}

	if _, err := parseTemplates([]byte("{"), cfg); err == nil {
		t.Error("malformed JSON was accepted")
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

// TestT98GeneratedCorpusPassesValidation is the contract with #97: whatever the
// generator writes has to be a corpus the validator accepts, or metrics computed
// from it mean nothing.
func TestT98GeneratedCorpusPassesValidation(t *testing.T) {
	c := generate(t, testSeed)
	if err := evalcorpus.Validate(c, testConfig(t)); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

// TestT98RestrictedRulesLandInTheirOwnLeague guards the deal in allocate. The
// catalogue limits ten rules to one competition and the extractor skips a rule
// whose competitions do not include the article's, so a rule dealt to the wrong
// league leaves the corpus quietly missing it.
func TestT98RestrictedRulesLandInTheirOwnLeague(t *testing.T) {
	cfg := testConfig(t)
	c := generate(t, testSeed)
	restricted := 0
	for _, a := range c.Articles {
		for _, r := range cfg.Rules {
			if len(r.Competitions) == 0 || !strings.Contains(a.ID, "-syn-"+r.ID+"-") {
				continue
			}
			restricted++
			allowed := false
			for _, l := range r.Competitions {
				if string(l) == a.Competition {
					allowed = true
				}
			}
			if !allowed {
				t.Errorf("%s: rule %q is restricted to %v, generated for %s", a.ID, r.ID, r.Competitions, a.Competition)
			}
		}
	}
	if restricted == 0 {
		t.Fatal("no restricted rule reached the corpus")
	}
}

// TestT98EveryRuleIsRepresented states the coverage the profile asks for: a rule
// with no labelled event is a hole the metrics would read as a library miss.
func TestT98EveryRuleIsRepresented(t *testing.T) {
	c := generate(t, testSeed)
	seen := map[string]int{}
	for _, a := range c.Articles {
		for _, ev := range a.Annotation.Events {
			seen[ev.Action]++
		}
	}
	for _, r := range testConfig(t).Rules {
		if seen[r.ID] == 0 {
			t.Errorf("rule %q produced no labelled event", r.ID)
		}
	}
}

func TestT98LeagueCountsMatchTheProfile(t *testing.T) {
	counts := map[string]int{}
	for _, a := range generate(t, testSeed).Articles {
		counts[a.Competition]++
	}
	want := map[string]int{
		string(domain.NFL): 61, string(domain.NCAA): 27,
		string(domain.CFL): 4, string(domain.UFL): 4,
	}
	if len(counts) != len(want) {
		t.Fatalf("generated %d leagues, want %d: %v", len(counts), len(want), counts)
	}
	for league, n := range want {
		if counts[league] != n {
			t.Errorf("%s: %d articles, want %d", league, counts[league], n)
		}
	}
}

func TestT98GenerateNeedsASeed(t *testing.T) {
	_, err := Generate(testConfig(t), Options{Profile: testProfile()})
	if err == nil {
		t.Fatal("an unseeded build was accepted")
	}
	if !strings.Contains(err.Error(), "seed") {
		t.Errorf("error %q does not mention the seed", err)
	}
}

func TestT98VersionAndPolicy(t *testing.T) {
	if Version != "1" {
		t.Errorf("generator version %q, want 1", Version)
	}
	c := generate(t, testSeed)
	if c.Version != evalcorpus.CorpusVersion {
		t.Errorf("corpus version %q, want %q", c.Version, evalcorpus.CorpusVersion)
	}
	if c.License.Policy != "synthetic" {
		t.Errorf("policy %q, want synthetic", c.License.Policy)
	}
}
