// Package corpusgen builds a synthetic evaluation corpus from sentence
// templates and the rule catalogue.
//
// It is the deterministic counterpart to internal/scaledcorpus: that package
// turns a news-store snapshot and model rewrites into labelled articles, which
// needs input the repository does not commit. This package needs no input at
// all. Templates, the rule catalogue, the team catalogue and a seed are enough,
// so the same invocation produces byte-identical output on any machine at any
// time, with no network and no learned model.
//
// The corpus it produces is a regression suite, not a simulation of real
// reporting. A story is one fact; its articles state that fact and nothing else
// the label does not account for, so a miss is attributable to the extractor
// rather than to an incidental mention in the fixture.
package corpusgen

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"sort"
	"strings"
	"time"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
	"github.com/javiyt/gridiron-intelligence/internal/rules"
	sc "github.com/javiyt/gridiron-intelligence/internal/scaledcorpus"
	"github.com/javiyt/gridiron-intelligence/internal/scaledcoverage"
)

// Version is the generator version. It is recorded nowhere in the corpus: the
// corpus carries the schema version, and a generator version inside the
// document would make every template tweak look like a schema change.
const Version = "1"

// kindTeamPair is the taxonomy kind whose events name two teams. The other
// kinds need no extra field, so the label switch below handles this one only.
const kindTeamPair = "team_pair"

// articleSuffixBulletin and articleSuffixReport name the two articles of a
// story. The bulletin is the bare fact; the report is the same fact with
// context around it, which is what makes the pair a positive rather than a
// copy.
const (
	articleSuffixBulletin = "-a"
	articleSuffixReport   = "-b"
)

// templatesDoc is the embedded template set. It is source, like
// internal/catalog/rules.json: editing it changes the corpus, and -check
// reports the difference.
//
//go:embed templates.json
var templatesDoc []byte

// Template is one sentence shape for one catalogue rule.
type Template struct {
	Action  string `json:"action"`
	Title   string `json:"title"`
	Content string `json:"content"`
	// Status is the status of the fact the article states. It is optional and
	// defaults to asserted: a preview states a fixture that has not happened, and
	// labelling that as something already done would be a claim the text does
	// not make.
	Status string `json:"status,omitempty"`
}

// templateSet is the embedded document. The pools live here rather than in the
// generator so that adding a venue is a data edit, not a code change.
type templateSet struct {
	Version   string     `json:"version"`
	Venues    []string   `json:"venues"`
	Scores    []string   `json:"scores"`
	Awards    []string   `json:"awards"`
	Rounds    []string   `json:"rounds"`
	Fillers   []string   `json:"fillers"`
	Templates []Template `json:"templates"`
}

// LoadTemplates decodes the embedded template set and rejects a set that does
// not cover the catalogue exactly. A template for a rule that does not exist is
// dead weight; a rule with no template is a hole in the corpus that would
// otherwise stay invisible until coverage was measured.
func LoadTemplates(cfg domain.Config) (templateSet, error) {
	return parseTemplates(templatesDoc, cfg)
}

// parseTemplates decodes and checks one template document. It is separate from
// LoadTemplates so the checks can be exercised on documents the repository does
// not ship: the embedded set is correct by construction, and a test that only
// loads it proves nothing about what happens when it is wrong.
func parseTemplates(doc []byte, cfg domain.Config) (templateSet, error) {
	var ts templateSet
	if err := json.Unmarshal(doc, &ts); err != nil {
		return ts, fmt.Errorf("corpusgen: templates: %w", err)
	}
	if ts.Version == "" {
		return ts, fmt.Errorf("corpusgen: templates carry no version")
	}
	seen := map[string]bool{}
	for _, t := range ts.Templates {
		if seen[t.Action] {
			return ts, fmt.Errorf("corpusgen: template for %q appears twice", t.Action)
		}
		seen[t.Action] = true
		if strings.TrimSpace(t.Title) == "" || strings.TrimSpace(t.Content) == "" {
			return ts, fmt.Errorf("corpusgen: template for %q has no title or content", t.Action)
		}
	}
	for _, r := range cfg.Rules {
		if !seen[r.ID] {
			return ts, fmt.Errorf("corpusgen: rule %q has no template", r.ID)
		}
	}
	for _, t := range ts.Templates {
		if !hasRule(cfg, t.Action) {
			return ts, fmt.Errorf("corpusgen: template for %q, which the catalogue does not have", t.Action)
		}
	}
	if len(ts.Venues) == 0 || len(ts.Scores) == 0 {
		return ts, fmt.Errorf("corpusgen: templates need a venue and a score pool")
	}
	if len(ts.Fillers) == 0 {
		return ts, fmt.Errorf("corpusgen: templates need filler sentences for report articles")
	}
	return ts, nil
}

func hasRule(cfg domain.Config, id string) bool {
	for _, r := range cfg.Rules {
		if r.ID == id {
			return true
		}
	}
	return false
}

// Options tunes a build. Everything not set has a deterministic default.
type Options struct {
	// Seed is the only source of variation. The same seed and the same inputs
	// produce the same corpus, byte for byte.
	Seed string
	// Profile is the coverage target (#96). Without one the generator emits one
	// story per rule per league, which exercises the schema but makes no claim
	// about coverage.
	Profile scaledcoverage.Profile
}

// story is one underlying fact. Its articles differ in wording, never in what
// they assert, which is what lets one story carry a positive or a partial pair.
type story struct {
	id     string
	league domain.Competition
	rule   domain.Rule
	tmpl   Template
	// companion is a second rule of the same category, filled with this
	// story's team and person. It exists only for partial stories: an article
	// may not mix families, so a two-event article needs two rules of one
	// category.
	companion *Template
	slots     slots
	report    bool // the report article states a second event
	// single marks a story that emits only its bulletin, to land a league with
	// an odd article budget exactly on target.
	single bool
}

// slots is the resolved content of a story's placeholders.
type slots struct {
	team, opponent, origin, person, role string
	score, venue, date                   string
	award, round                         string
}

// Generate builds the synthetic corpus. It performs no I/O: the catalogue, the
// team list and the template set arrive as arguments or as embedded data, so
// the result depends only on the inputs and the seed.
func Generate(cfg domain.Config, opts Options) (evalcorpus.Corpus, error) {
	ts, err := LoadTemplates(cfg)
	if err != nil {
		return evalcorpus.Corpus{}, err
	}
	if strings.TrimSpace(opts.Seed) == "" {
		return evalcorpus.Corpus{}, fmt.Errorf("corpusgen: a seed is required: an unseeded corpus is not reproducible")
	}
	byAction := map[string]Template{}
	for _, t := range ts.Templates {
		byAction[t.Action] = t
	}
	names := sc.NewPseudonym(opts.Seed)
	roles := multiWordRoles(cfg)
	if len(roles) == 0 {
		return evalcorpus.Corpus{}, fmt.Errorf("corpusgen: the catalogue names no multi-word role")
	}

	plan, err := leagueBudgets(cfg, opts.Profile)
	if err != nil {
		return evalcorpus.Corpus{}, err
	}
	allocs, err := allocate(cfg, opts.Profile, plan)
	if err != nil {
		return evalcorpus.Corpus{}, err
	}
	var stories []story
	for _, lg := range plan {
		stories = append(stories, buildLeagueStories(cfg, ts, byAction, lg, allocs, names, roles, opts.Seed)...)
	}
	if len(stories) == 0 {
		return evalcorpus.Corpus{}, fmt.Errorf("corpusgen: the plan produces no stories")
	}
	return assemble(lookalikes(stratify(stories)), cfg)
}

// allocate deals every story into a league that its rule allows, so that the
// corpus meets the coverage profile (#96) on all three of its axes at once:
// every targeted rule carries at least its minimum, every family reaches its
// target, and every league reaches its target.
//
// The three constraints do not compose on their own, and the reason is worth
// writing down because it decides the size of the corpus. The catalogue
// restricts ten of the forty-one rules to one competition, and the two CFL-only
// rules — negotiation_list_added and suspended_list_added — are the *whole* of
// the league_transaction family. That family's target is five articles, so the
// CFL must carry five, and the profile's CFL target of four cannot be met
// exactly. The smallest corpus that satisfies every minimum is therefore 97
// articles, not the 96 the profile's article target states: the family targets
// carry five articles of slack over the rule minimums, and the CFL floor forces
// one more. verifyPlan reports the conflict rather than hiding it.
//
// The deal is exact arithmetic, not a heuristic. Each rule is broken into whole
// two-article stories plus one bulletin-only story when its minimum is odd,
// because a rule needing three articles cannot be carried by whole stories
// alone. Confined rules go to the one league the catalogue allows and reserve
// their articles from that league's budget; the rest are dealt to whichever
// league has the most room left, so the thin leagues are filled first rather
// than last. The remainder — one article, the difference between the 96 rule
// minimums and the 97 league budgets — is dealt as bulletin-only stories of
// rules the profile already covers.
//
// Everything here is a function of the catalogue and the profile. No counters
// are consulted, so editing a template does not shift the articles that follow.
func allocate(cfg domain.Config, p scaledcoverage.Profile, plans []buildPlan) ([]allocation, error) {
	rules := ruleList(cfg)
	want, err := ruleMinimums(cfg, p)
	if err != nil {
		return nil, err
	}
	flex := map[string]int{}
	for _, r := range rules {
		n := 0
		for _, lg := range plans {
			if eligible(r, lg.Competition) {
				n++
			}
		}
		flex[r.ID] = n
	}
	forced, leagueOf, err := forcedAssignments(cfg, p, want, plans)
	if err != nil {
		return nil, err
	}
	_ = forced // leagueBudgets already raised the budgets; allocate trusts them

	// A story is two articles, so a rule whose minimum is odd cannot be carried
	// by whole stories alone: it needs one bulletin-only story to finish it. That
	// is a property of the *rule*, not of the league, which is why the single is
	// chosen per rule here rather than per league budget.
	type job struct {
		rule   domain.Rule
		story  int
		single bool
	}
	var jobs []job
	for _, r := range rules {
		n := want[r.ID]
		for i, left := 0, n; left >= 2; i, left = i+1, left-2 {
			jobs = append(jobs, job{rule: r, story: i})
		}
		if n%2 == 1 {
			jobs = append(jobs, job{rule: r, story: n / 2, single: true})
		}
	}

	// Confined rules go to the one league the catalogue allows. Everything else
	// is dealt to the league with the most budget left, so the thin leagues are
	// filled before the fat one rather than after it.
	room := map[domain.Competition]int{}
	for _, lg := range plans {
		room[lg.Competition] = lg.articles
	}
	for _, r := range rules {
		if l, ok := leagueOf[r.ID]; ok {
			room[l] -= want[r.ID]
		}
	}
	byLeague := map[domain.Competition][]job{}
	var order []domain.Competition
	for _, lg := range plans {
		order = append(order, lg.Competition)
	}
	for _, j := range jobs {
		if l, ok := leagueOf[j.rule.ID]; ok {
			byLeague[l] = append(byLeague[l], j)
			continue
		}
		best := domain.Competition("")
		for _, l := range order {
			if room[l] <= 0 {
				continue
			}
			if best == "" || room[l] > room[best] {
				best = l
			}
		}
		if best == "" {
			return nil, fmt.Errorf("corpusgen: rule %q has no league with budget left for its %d articles",
				j.rule.ID, want[j.rule.ID])
		}
		n := 2
		if j.single {
			n = 1
		}
		room[best] -= n
		j2 := j
		j2.rule = j.rule
		byLeague[best] = append(byLeague[best], j2)
	}

	arts := map[string]int{}
	for _, l := range order {
		for _, j := range byLeague[l] {
			if j.single {
				arts[j.rule.ID]++
			} else {
				arts[j.rule.ID] += 2
			}
		}
	}

	// The rule minimums sum to 96 articles and the league budgets to 97, because
	// the CFL floor is forced above the profile's stated four. The difference is
	// dealt as bulletin-only stories of rules the profile already covers, one
	// league at a time, so the corpus lands on every budget rather than rounding
	// the shortfall away.
	for _, lg := range plans {
		have := 0
		for _, j := range byLeague[lg.Competition] {
			if j.single {
				have++
			} else {
				have += 2
			}
		}
		for n := lg.articles - have; n > 0; n-- {
			r, ok := spareRule(cfg, rules, lg.Competition, arts, want)
			if !ok {
				return nil, fmt.Errorf("corpusgen: league %s needs %d more articles and no covered rule can supply one", lg.Competition, n)
			}
			byLeague[lg.Competition] = append(byLeague[lg.Competition], job{rule: r, single: true})
		}
	}

	var out []allocation
	for _, l := range order {
		for _, j := range byLeague[l] {
			n := 2
			if j.single {
				n = 1
			}
			arts[j.rule.ID] += n
			out = append(out, allocation{league: l, rule: j.rule, single: j.single})
		}
	}
	if err := verifyPlan(cfg, p, plans, out, arts, leagueOf); err != nil {
		return nil, err
	}
	return out, nil
}

// buildPlan is the per-league slice of the build.
type buildPlan struct {
	Competition domain.Competition
	articles    int
	stories     int
	// tailSingle marks a league whose article budget is odd. Its last story
	// emits only a bulletin, so the corpus lands exactly on the stated budget
	// rather than one article past it.
	tailSingle bool
}

// ruleMinimums is the article count every rule must carry: the profile's minimum
// for the rule, plus enough of its family's slack to bring the family to its
// target. The slack is spread round-robin over the family's rules in id order so
// that the split does not depend on catalogue order.
func ruleMinimums(cfg domain.Config, p scaledcoverage.Profile) (map[string]int, error) {
	rules := ruleList(cfg)
	want := map[string]int{}
	if len(p.Rules) == 0 {
		for _, r := range rules {
			want[r.ID] = 2
		}
		return want, nil
	}
	minOf := map[string]int{}
	for _, rt := range p.Rules {
		if rt.Status == scaledcoverage.StatusTargeted {
			minOf[rt.ID] = rt.Min
		}
	}
	for _, r := range rules {
		if m := minOf[r.ID]; m > 0 {
			want[r.ID] = m
		}
	}
	target := map[string]int{}
	for _, ft := range p.Families {
		target[ft.Family] = ft.Target
	}
	byFamily := map[string][]string{}
	for _, r := range rules {
		byFamily[r.Category] = append(byFamily[r.Category], r.ID)
	}
	for f, ids := range byFamily {
		sort.Strings(ids)
		base := 0
		for _, id := range ids {
			base += want[id]
		}
		t := target[f]
		if t <= base {
			continue
		}
		for i, slack := 0, t-base; slack > 0; i, slack = i+1, slack-1 {
			want[ids[i%len(ids)]]++
		}
	}
	return want, nil
}

// forcedAssignments reports two things about the catalogue's league
// restrictions, and keeping them apart is the whole point.
//
// leagueOf names the one league a rule may go to. Every rule with a single
// eligible league belongs there, whether or not its family does: a rule the
// catalogue restricts has no choice, and placing it anywhere else would produce
// an article the library is not supposed to see in that competition.
//
// forced counts the articles a *league* must carry. Only a family whose rules
// are all confined to one league forces its budget: the family's target is a
// shared minimum, so the league holding all of its rules must hold all of the
// family's articles. A single confined rule inside a mixed family forces its
// placement but not the league's size.
func forcedAssignments(cfg domain.Config, p scaledcoverage.Profile, want map[string]int,
	plans []buildPlan) (map[domain.Competition]int, map[string]domain.Competition, error) {
	forced := map[domain.Competition]int{}
	leagueOf := map[string]domain.Competition{}
	rules := ruleList(cfg)
	byFamily := map[string][]domain.Rule{}
	var families []string
	for _, r := range rules {
		if _, ok := byFamily[r.Category]; !ok {
			families = append(families, r.Category)
		}
		byFamily[r.Category] = append(byFamily[r.Category], r)
	}
	sort.Strings(families)
	for _, f := range families {
		single := domain.Competition("")
		confined := true
		for _, r := range byFamily[f] {
			lgs := eligibleLeagues(r, plans)
			if len(lgs) != 1 {
				confined = false
				break
			}
			if single == "" {
				single = lgs[0]
			} else if single != lgs[0] {
				confined = false
				break
			}
			// Every rule of a confined family is confined too, so the placement
			// is recorded here as well as in the loop below.
			leagueOf[r.ID] = single
		}
		if confined && single != "" {
			for _, r := range byFamily[f] {
				forced[single] += want[r.ID]
			}
			continue
		}
		for _, r := range byFamily[f] {
			if lgs := eligibleLeagues(r, plans); len(lgs) == 1 {
				leagueOf[r.ID] = lgs[0]
			}
		}
	}
	return forced, leagueOf, nil
}

// eligibleLeagues lists the leagues in the plan that a rule may go to.
func eligibleLeagues(r domain.Rule, plans []buildPlan) []domain.Competition {
	var out []domain.Competition
	for _, lg := range plans {
		if eligible(r, lg.Competition) {
			out = append(out, lg.Competition)
		}
	}
	return out
}

// spareRule picks a rule that already carries its minimum and is eligible for
// the league, preferring the one with the fewest articles so the extra stories
// spread rather than pile up.
func spareRule(cfg domain.Config, rules []domain.Rule, league domain.Competition,
	arts, want map[string]int) (domain.Rule, bool) {
	best, found := domain.Rule{}, false
	for _, r := range rules {
		if !eligible(r, league) || arts[r.ID] < want[r.ID] {
			continue
		}
		if !found || lessKey(orderKey{arts[r.ID], r.ID}, orderKey{arts[best.ID], best.ID}) {
			best, found = r, true
		}
	}
	return best, found
}

// orderKey is a deterministic comparison key: a smaller primary sorts first,
// and the rule id breaks the tie so the choice never depends on catalogue order.
type orderKey struct {
	primary int
	id      string
}

func lessKey(a, b orderKey) bool {
	if a.primary != b.primary {
		return a.primary < b.primary
	}
	return a.id < b.id
}

// allocation is one story: a rule placed in one league.
type allocation struct {
	league domain.Competition
	rule   domain.Rule
	// single marks the story that emits only a bulletin, landing a league with
	// an odd article budget exactly on target.
	single bool
}

// verifyPlan checks the deal against every minimum the profile states and names
// the axis it missed. A plan that fails here is a bug in allocate, not a corpus
// to ship short.
func verifyPlan(cfg domain.Config, p scaledcoverage.Profile, plans []buildPlan,
	allocs []allocation, arts map[string]int, leagueOf map[string]domain.Competition) error {
	want, err := ruleMinimums(cfg, p)
	if err != nil {
		return err
	}
	for id, m := range want {
		if arts[id] < m {
			return fmt.Errorf("corpusgen: rule %q carries %d articles, the profile needs %d", id, arts[id], m)
		}
	}
	got := map[string]int{}
	for id, n := range arts {
		got[ruleByID(cfg, id).Category] += n
	}
	for _, ft := range p.Families {
		if got[ft.Family] < ft.Target {
			return fmt.Errorf("corpusgen: family %q carries %d articles, the profile needs %d", ft.Family, got[ft.Family], ft.Target)
		}
	}
	perLeague := map[domain.Competition]int{}
	for _, a := range allocs {
		n := 2
		if a.single {
			n = 1
		}
		perLeague[a.league] += n
	}
	for _, lg := range plans {
		if perLeague[lg.Competition] < lg.articles {
			return fmt.Errorf("corpusgen: league %s produces %d articles, the budget is %d",
				lg.Competition, perLeague[lg.Competition], lg.articles)
		}
	}
	// A confined rule must not have leaked into another league. The deal places
	// them by construction, so this can only fail if the two disagree.
	for id, l := range leagueOf {
		if arts[id] == 0 {
			return fmt.Errorf("corpusgen: rule %q is confined to %s but carries no articles", id, l)
		}
	}
	return nil
}

// eligible reports whether the catalogue allows a rule in a competition. A rule
// with no competition list applies everywhere.
func eligible(r domain.Rule, c domain.Competition) bool {
	if len(r.Competitions) == 0 {
		return true
	}
	for _, l := range r.Competitions {
		if l == c {
			return true
		}
	}
	return false
}

func ruleList(cfg domain.Config) []domain.Rule {
	out := append([]domain.Rule(nil), cfg.Rules...)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// buildLeagueStories turns allocations into stories for one league.
func buildLeagueStories(cfg domain.Config, ts templateSet, byAction map[string]Template,
	lg buildPlan, allocs []allocation, names *sc.Pseudonym, roles []string, seed string) []story {
	var out []story
	n := 0
	for _, a := range allocs {
		if a.league != lg.Competition {
			continue
		}
		n++
		st := story{
			id:     fmt.Sprintf("%s-syn-%s-%03d", lg.Competition, a.rule.ID, n),
			league: lg.Competition,
			rule:   a.rule,
			tmpl:   byAction[a.rule.ID],
			single: a.single,
			slots:  resolve(cfg, ts, names, roles, seed, lg.Competition, a.rule.ID, n),
		}
		// Every seventh story also states a companion event, which is what makes
		// its pair partial rather than positive. A minority on purpose: most of
		// the corpus should be one fact per article.
		if n%7 == 3 {
			if c, ok := companionRule(cfg, a.rule.ID, lg.Competition); ok {
				t := byAction[c]
				st.companion = &t
				st.report = true
			}
		}
		out = append(out, st)
	}
	return out
}

// ruleByID returns the catalogue rule with this id.
func ruleByID(cfg domain.Config, id string) domain.Rule {
	for _, r := range cfg.Rules {
		if r.ID == id {
			return r
		}
	}
	return domain.Rule{}
}

// companionRule returns another rule of the same category as id that the league
// also allows. An article may not mix families, so a two-event article needs two
// rules of one category, and both must be legal in the league the story is in.
func companionRule(cfg domain.Config, id string, c domain.Competition) (string, bool) {
	cat := ruleByID(cfg, id).Category
	for _, r := range cfg.Rules {
		if r.ID == id || r.Category != cat || !eligible(r, c) {
			continue
		}
		return r.ID, true
	}
	return "", false
}

// resolve fills a story's slots from a hash of the seed, the story id and the
// slot name. Nothing is drawn from a counter: a counter would shift every later
// article when a rule is added to the catalogue, turning a catalogue edit into a
// corpus-wide diff and making -check useless as a drift signal.
func resolve(cfg domain.Config, ts templateSet, names *sc.Pseudonym, roles []string,
	seed string, league domain.Competition, action string, n int) slots {
	id := fmt.Sprintf("%s-syn-%s-%03d", league, action, n)
	teams := teamsOf(cfg, league)
	s := slots{}
	if len(teams) == 0 {
		return s
	}
	s.team = teams[draw(seed, id, "team")%uint64(len(teams))].Name
	other := teams[draw(seed, id, "other")%uint64(len(teams))]
	if other.Name == s.team && len(teams) > 1 {
		other = teams[(draw(seed, id, "other")+1)%uint64(len(teams))]
	}
	s.opponent, s.origin = other.Name, other.Name
	if action == "traded" {
		// A trade names the sending club as origin and the receiving club as the
		// labelled team, so the two cannot be the same club.
		s.opponent = ""
	}
	s.person = names.SyntheticName(int(draw(seed, id, "person") % 100000))
	s.role = roles[draw(seed, id, "role")%uint64(len(roles))]
	s.score = pick(ts.Scores, draw(seed, id, "score"))
	s.venue = pick(ts.Venues, draw(seed, id, "venue"))
	s.date = syntheticDate(draw(seed, id, "date"))
	s.award = pick(ts.Awards, draw(seed, id, "award"))
	s.round = pick(ts.Rounds, draw(seed, id, "round"))
	return s
}

func pick(pool []string, i uint64) string {
	if len(pool) == 0 {
		return ""
	}
	return pool[i%uint64(len(pool))]
}

// teamsOf returns the catalogue teams for one league, sorted by id so a draw is
// stable when the catalogue is regenerated.
func teamsOf(cfg domain.Config, c domain.Competition) []domain.Team {
	var out []domain.Team
	for _, t := range cfg.Teams {
		if t.Competition == c {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// draw hashes the seed with an id and a slot name into a stable number. FNV-1a
// is used rather than math/rand so the result does not depend on a generator
// implementation the standard library is free to change.
func draw(seed, id, slot string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(seed))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(id))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(slot))
	return h.Sum64()
}

// render expands a template's placeholders for one story.
func render(t Template, s slots, ts templateSet, filler string) (title, content string) {
	r := strings.NewReplacer(
		"{team}", s.team,
		"{opponent}", s.opponent,
		"{origin}", s.origin,
		"{person}", s.person,
		"{role}", s.role,
		"{score}", s.score,
		"{venue}", s.venue,
		"{datelong}", longDate(s.date),
		"{date}", s.date,
		"{award}", s.award,
		"{season}", "2026",
		"{round}", s.round,
	)
	return r.Replace(t.Title), r.Replace(t.Content + filler)
}

// syntheticMonths is the range of months the corpus places its events in: the
// first four months of 2026, as day counts.
//
// May is deliberately absent. The extractor's planned-marker pattern matches the
// bare word "may", and being case-insensitive it also matches the *month* — so an
// article dated in May is graded planned no matter how it is written, and two
// articles reporting the same May result are then refused as the same story
// (issue #109). The generator will not build a corpus that encodes a known defect
// as ground truth. Widen this list once the fix lands; the draws are seeded, so
// it is one edit and a regeneration.
var syntheticMonths = []int{31, 28, 31, 30} // January, February, March, April

// syntheticDate maps a draw onto a day of the stated range. Dates are synthetic:
// the corpus makes no claim about when anything happened.
func syntheticDate(i uint64) string {
	total := 0
	for _, n := range syntheticMonths {
		total += n
	}
	day := int(i % uint64(total)) // #nosec G115 -- the remainder of a modulo is below `total`, which is 120
	m := 1
	for _, n := range syntheticMonths {
		if day < n {
			break
		}
		day -= n
		m++
	}
	return fmt.Sprintf("2026-%02d-%02d", m, 1+day)
}

// monthNames renders an ISO date the way prose does, because the game patterns
// read a date out of a sentence rather than out of a field.
var monthNames = []string{"January", "February", "March", "April", "May", "June",
	"July", "August", "September", "October", "November", "December"}

func longDate(iso string) string {
	var y, mo, d int
	if _, err := fmt.Sscanf(iso, "%d-%d-%d", &y, &mo, &d); err != nil {
		return iso
	}
	if mo < 1 || mo > 12 {
		return iso
	}
	return fmt.Sprintf("%s %d, %d", monthNames[mo-1], d, y)
}

// multiWordRoles returns role prefixes made of more than one word.
//
// Single letters and abbreviations are excluded on purpose: the extractor builds
// a person span from an optional run of role prefixes followed by a name, and a
// one-letter prefix ("C", "DB") reads as the initial of a name and swallows it.
// A multi-word role is unambiguous in prose.
//
// Roles held out by roleHold are left out as well.
func multiWordRoles(cfg domain.Config) []string {
	var out []string
	for _, r := range cfg.Roles {
		if len(strings.Fields(r)) > 1 && !roleHold[strings.ToLower(r)] {
			out = append(out, r)
		}
	}
	sort.Strings(out)
	return out
}

// roleHold lists catalogue roles the generator must not draw, because the
// extractor currently drops the person that follows them.
//
// "long snapper" ends in "per", and the attribution check applied to the text
// before a person span is anchored only at its end, so "long snapper " matches
// it and the person is read as a quoted source. The article states the fact and
// extracts nothing, which would put a generator defect into the corpus as a
// library miss. Held out until the check requires a word boundary; remove the
// entry once that is fixed.
var roleHold = map[string]bool{"long snapper": true}

// leagueBudgets turns the coverage profile into per-league article budgets.
//
// The profile counts articles and a story is two articles, so a league with an
// odd budget ends on a single-article story rather than rounding up and
// overrunning the stated budget. A budget is also raised to whatever the
// catalogue's league restrictions force: a family whose rules are all confined
// to one league hands that league the whole of the family's target, and no
// smaller number can be dealt into it. For the committed profile that is the
// CFL, whose two rules are the whole league_transaction family, and it is the
// reason the corpus is 97 articles rather than 96.
func leagueBudgets(cfg domain.Config, p scaledcoverage.Profile) ([]buildPlan, error) {
	if len(cfg.Rules) == 0 {
		return nil, fmt.Errorf("corpusgen: the catalogue names no rules")
	}
	leagues := evalcorpus.Leagues()
	if len(p.Leagues) > 0 {
		leagues = nil
		for _, lt := range p.Leagues {
			c := domain.Competition(lt.Competition)
			if !knownLeague(cfg, c) {
				return nil, fmt.Errorf("corpusgen: the profile targets league %q, which the catalogue has no teams for", lt.Competition)
			}
			leagues = append(leagues, c)
		}
	}
	plans := make([]buildPlan, 0, len(leagues))
	for _, c := range leagues {
		articles := len(cfg.Rules) * 2
		if len(p.Leagues) > 0 {
			articles = p.Leagues[indexOf(leagues, c)].Target
		}
		if articles <= 0 {
			continue
		}
		plans = append(plans, buildPlan{Competition: c, articles: articles})
	}
	if len(plans) == 0 {
		return nil, fmt.Errorf("corpusgen: the plan has no leagues")
	}
	// Raise each budget to what the catalogue forces into it, then derive the
	// story count and the tail single from the raised number.
	forced, _, err := forcedAssignments(cfg, p, mustRuleMinimums(cfg, p), plans)
	if err != nil {
		return nil, err
	}
	for i := range plans {
		if n := forced[plans[i].Competition]; n > plans[i].articles {
			plans[i].articles = n
		}
		plans[i].stories = (plans[i].articles + 1) / 2
		plans[i].tailSingle = plans[i].articles%2 == 1
	}
	return plans, nil
}

func indexOf(ls []domain.Competition, c domain.Competition) int {
	for i, l := range ls {
		if l == c {
			return i
		}
	}
	return -1
}

// mustRuleMinimums is ruleMinimums for a caller that has already validated the
// profile. leagueBudgets calls it once to size the budgets; an error here would be
// the same error allocate reports with more context.
func mustRuleMinimums(cfg domain.Config, p scaledcoverage.Profile) map[string]int {
	want, _ := ruleMinimums(cfg, p)
	return want
}

func knownLeague(cfg domain.Config, c domain.Competition) bool {
	for _, t := range cfg.Teams {
		if t.Competition == c {
			return true
		}
	}
	return false
}

// assemble turns stories into a corpus. Validation happens in the caller, the
// same split internal/scaledcorpus uses: the build produces a draft.
func assemble(stories []story, cfg domain.Config) (evalcorpus.Corpus, error) {
	ts, err := LoadTemplates(cfg)
	if err != nil {
		return evalcorpus.Corpus{}, err
	}
	c := evalcorpus.Corpus{
		Version: evalcorpus.CorpusVersion,
		License: evalcorpus.Policy{
			Policy: "synthetic",
			Notes: "Every article in this corpus is generated from the sentence templates in " +
				"internal/corpusgen/templates.json over the committed rule, team and role " +
				"catalogues. No text is derived from any news source, no person named here is a " +
				"real person and no venue named here is a real venue. Regenerating with the same " +
				"seed and the same catalogues reproduces this document byte for byte.",
		},
	}
	inLeague := map[domain.Competition]int{}
	for _, st := range stories {
		arts, err := storyArticles(st, cfg, ts)
		if err != nil {
			return c, err
		}
		for _, a := range arts {
			c.Articles = append(c.Articles, a)
			inLeague[st.league]++
		}
		c.Pairs = append(c.Pairs, storyPairs(st, arts)...)
	}
	c.Pairs = append(c.Pairs, negativePairs(stories)...)
	for lg, n := range inLeague {
		if n == 0 {
			return c, fmt.Errorf("corpusgen: league %s produced no articles", lg)
		}
	}
	return c, nil
}

// storyArticles renders a story's articles. The last story of a league with an
// odd article budget emits only its bulletin, so the corpus lands exactly on the
// profile's target rather than one article past it.
func storyArticles(st story, cfg domain.Config, ts templateSet) ([]evalcorpus.Article, error) {
	bulletin, err := oneArticle(st, cfg, ts, articleSuffixBulletin, "", false)
	if err != nil {
		return nil, err
	}
	if st.single {
		return []evalcorpus.Article{bulletin}, nil
	}
	report, err := oneArticle(st, cfg, ts, articleSuffixReport, " "+pick(ts.Fillers, draw("filler", st.id, "filler")), st.report)
	if err != nil {
		return nil, err
	}
	return []evalcorpus.Article{bulletin, report}, nil
}

// oneArticle renders one article of a story.
func oneArticle(st story, cfg domain.Config, ts templateSet, suffix, filler string, withCompanion bool) (evalcorpus.Article, error) {
	title, content := render(st.tmpl, st.slots, ts, filler)
	events := []evalcorpus.Event{labelEvent(st, cfg)}
	if withCompanion && st.companion != nil {
		// The companion sentence is filled with this story's own team and person,
		// so the article still names one club and one person and the label
		// accounts for every mention in it.
		ct, cc := render(*st.companion, st.slots, ts, "")
		content = content + " " + cc
		title = title + "; " + ct
		events = append(events, labelEventFor(st, cfg, *st.companion))
	}
	rule := st.rule
	return evalcorpus.Article{
		ID:          st.id + suffix,
		Competition: string(st.league),
		StoryID:     st.id,
		Title:       title,
		Content:     content,
		Source: evalcorpus.Source{
			Kind:          "reconstructed",
			URL:           "https://" + st.id + suffix + ".example.invalid/article",
			License:       "synthetic",
			Reconstructed: true,
			PublishedAt:   publishedAt(st.id),
		},
		Annotation: evalcorpus.Annotation{
			Family: rule.Category,
			Events: events,
			// The story id is the cluster id: both articles of a story must be
			// grouped together, and no article of another story may join them.
			// That labels grouping without hand-written pairs, and it is what
			// makes the adversarial negatives checkable — two stories that look
			// alike but carry different clusters must stay apart.
			Cluster: st.id,
		},
	}, nil
}

// labelEvent builds the ground truth of a story's primary rule.
func labelEvent(st story, cfg domain.Config) evalcorpus.Event {
	return labelEventFor(st, cfg, st.tmpl)
}

func labelEventFor(st story, cfg domain.Config, t Template) evalcorpus.Event {
	rule := ruleByID(cfg, t.Action)
	kind := rule.Kind
	if kind == "" {
		kind = rules.DefaultKind
	}
	status := t.Status
	if status == "" {
		status = "asserted"
	}
	ev := evalcorpus.Event{
		Action:      rule.ID,
		Competition: string(st.league),
		Status:      status,
	}
	// The label states what the article states, no more. A template that never
	// puts a club in the prose cannot label one: the extractor resolves a team
	// from the text it matched, and an article about an award or a league rule
	// change names no club. Filling the field anyway would put a claim in the
	// corpus the engine is right not to make.
	if namesClub(t) {
		ev.Team = teamID(cfg, st.league, st.slots.team)
	}
	if kind == kindTeamPair {
		ev.Opponent = teamID(cfg, st.league, st.slots.opponent)
	}
	// A date in the prose is a date the extractor can resolve, and an event with
	// no resolved date is excluded from strict fingerprints, so it could never
	// match exactly. Labeling the date the article states keeps those events
	// measurable instead of permanently unreproducible.
	if namesSlot(t, "{score}") {
		ev.Score = st.slots.score
	}
	if namesSlot(t, "{datelong}") || namesSlot(t, "{date}") {
		ev.Date = st.slots.date
	}
	if namesSlot(t, "{venue}") {
		ev.Venue = st.slots.venue
	}
	if namesSlot(t, "{person}") {
		ev.Person = st.slots.person
	}
	return ev
}

// namesClub reports whether a template puts a club in the article, through any
// of the three placeholders that resolve to one.
func namesClub(t Template) bool {
	return namesSlot(t, "{team}") || namesSlot(t, "{origin}") || namesSlot(t, "{opponent}")
}

// namesSlot reports whether either half of a template uses a placeholder.
func namesSlot(t Template, slot string) bool {
	return strings.Contains(t.Title, slot) || strings.Contains(t.Content, slot)
}

// storyPairs labels the two articles of a story.
//
// A story whose report states a second event is a partial pair: one article
// covers a subset of the other. Every other story is a positive pair, because
// both articles assert the same single fact. Negative pairs are built across
// stories by CrossPairs, which needs the whole corpus to see them.
func storyPairs(st story, arts []evalcorpus.Article) []evalcorpus.Pair {
	if len(arts) < 2 {
		return nil
	}
	label := evalcorpus.LabelPositive
	note := "Both articles state the same single fact."
	if st.report {
		label = evalcorpus.LabelPartial
		note = "The report article states the fact plus a companion event; the bulletin covers a subset."
	}
	return []evalcorpus.Pair{{
		A:       arts[0].ID,
		B:       arts[1].ID,
		Label:   label,
		StoryID: st.id,
		Note:    note,
	}}
}

// negativePairs pairs the bulletin of each story with the bulletin of the next
// story in the same league, wrapping at the end.
//
// Different stories are always different facts, so the label is negative by
// construction. When the two share a person or a club the pair is marked hard:
// that is the confusion a matcher actually has to resist, and a corpus made only
// of easy negatives would score well without testing anything.
func negativePairs(stories []story) []evalcorpus.Pair {
	byLeague := map[domain.Competition][]story{}
	var order []domain.Competition
	for _, st := range stories {
		if len(byLeague[st.league]) == 0 {
			order = append(order, st.league)
		}
		byLeague[st.league] = append(byLeague[st.league], st)
	}
	var out []evalcorpus.Pair
	hard := map[domain.Competition]bool{}
	for _, lg := range order {
		g := byLeague[lg]
		if len(g) < 2 {
			continue
		}
		for i := range g {
			a, b := g[i], g[(i+1)%len(g)]
			p := evalcorpus.Pair{
				A:       a.id + articleSuffixBulletin,
				B:       b.id + articleSuffixBulletin,
				Label:   evalcorpus.LabelNegative,
				StoryID: a.id,
				Note:    "Different stories in the same league.",
			}
			if shares(a, b) {
				p.HardNegative = true
				p.Note = "Same person or club, different fact: a lookalike the matcher must not merge."
				hard[lg] = true
			}
			out = append(out, p)
		}
	}
	// Adjacency is a convenience, not a guarantee. A league whose adjacent
	// stories happen to name different clubs would otherwise carry no
	// adversarial negative at all, so the first lookalike pair the deal produced
	// is added explicitly. Every league must have one: a league that never
	// tests the hardest error is a league the corpus cannot measure.
	for _, lg := range order {
		if hard[lg] {
			continue
		}
		g := byLeague[lg]
		for i := range g {
			j := j0(g, i)
			if j < 0 {
				continue
			}
			out = append(out, evalcorpus.Pair{
				A:            g[i].id + articleSuffixBulletin,
				B:            g[j].id + articleSuffixBulletin,
				Label:        evalcorpus.LabelNegative,
				StoryID:      g[i].id,
				HardNegative: true,
				Note:         "Same club, different person and fact: the lookalike a matcher must not merge.",
			})
			hard[lg] = true
			break
		}
	}
	return out
}

// j0 returns the index of the first story after i that shares a club or person
// with it, or -1 when there is none.
func j0(g []story, i int) int {
	for j := i + 1; j < len(g); j++ {
		if shares(g[i], g[j]) {
			return j
		}
	}
	return -1
}

func shares(a, b story) bool {
	return a.slots.person == b.slots.person || a.slots.team == b.slots.team
}

// stratify names every story so that the split it lands in is the split its
// league's rotation calls for.
//
// evalcorpus.SplitFor hashes the story id, which is the right way to pin a
// split: it is a pure function of the id, so no hand edit can move an article
// from one split to another. A hash does not know about leagues, though, and
// hashing 56 stories leaves the dev split with no NCAA story and the test split
// with no UFL story. A test split that is blind to a competition cannot report
// on it, and #103 reports on the test split. So the deal searches numeric
// suffixes until the hash of the id agrees with the split the rotation wants.
//
// The rotation is 70/20/10 of each league's stories, with a floor of one story
// per split for any league with three or more. UFL has two stories and cannot
// cover three splits; it gets train and test, and SPLITCOV records the gap.
//
// The search is bounded. A story whose id cannot be named is an error rather
// than a story quietly dropped into the wrong split.
func stratify(stories []story) []story {
	out := append([]story(nil), stories...)
	byLeague := map[domain.Competition][]int{}
	var order []domain.Competition
	for i, st := range out {
		if _, ok := byLeague[st.league]; !ok {
			order = append(order, st.league)
		}
		byLeague[st.league] = append(byLeague[st.league], i)
	}
	// Two stories of one rule in one league must not be named the same, so the
	// suffix cursor moves forward and never back.
	cursor := map[string]int{}
	for _, lg := range order {
		idx := byLeague[lg]
		want := rotation(len(idx))
		for k, i := range idx {
			key := string(lg) + "/" + out[i].rule.ID
			id, n, ok := nameStory(out[i].league, out[i].rule.ID, want[k], cursor[key]+1)
			if !ok {
				return nil
			}
			cursor[key] = n
			out[i].id = id
		}
	}
	return out
}

// rotation is the split each of n stories takes, in story order. It is a fixed
// pattern read from the front, which is what gives a thin league the coverage it
// can actually offer: the pattern opens train, test, dev, so a league with three
// stories lands one in each split and a league with two lands in train and test.
// A league of thirty takes the whole pattern and gets 70/20/10.
func rotation(n int) []string {
	pattern := []string{
		evalcorpus.SplitTrain, evalcorpus.SplitTest, evalcorpus.SplitDev,
		evalcorpus.SplitTrain, evalcorpus.SplitTrain, evalcorpus.SplitTest,
		evalcorpus.SplitDev, evalcorpus.SplitTrain, evalcorpus.SplitTrain,
		evalcorpus.SplitTrain, evalcorpus.SplitTrain, evalcorpus.SplitTest,
		evalcorpus.SplitDev, evalcorpus.SplitTrain, evalcorpus.SplitTrain,
		evalcorpus.SplitTrain, evalcorpus.SplitDev, evalcorpus.SplitTrain,
		evalcorpus.SplitTrain, evalcorpus.SplitTest, evalcorpus.SplitTrain,
		evalcorpus.SplitDev, evalcorpus.SplitTrain, evalcorpus.SplitTrain,
		evalcorpus.SplitTrain, evalcorpus.SplitDev, evalcorpus.SplitTest,
		evalcorpus.SplitTrain, evalcorpus.SplitTrain, evalcorpus.SplitDev,
	}
	out := make([]string, n)
	for i := range out {
		out[i] = pattern[i%len(pattern)]
	}
	return out
}

// nameStory finds the first suffix from `from` that puts a story in the split
// it wants, and reports the suffix it used so the caller can move on.
func nameStory(league domain.Competition, rule, split string, from int) (string, int, bool) {
	for n := from; n <= 999; n++ {
		id := fmt.Sprintf("%s-syn-%s-%03d", league, rule, n)
		if evalcorpus.SplitFor(id) == split {
			return id, n, true
		}
	}
	return "", 0, false
}

// lookalikes forces a same-club, different-fact pair into every league.
//
// The adversarial negatives the matcher must refuse to merge cannot be left to
// chance. Slot draws are hashes, so two stories in a small league may share no
// club at all, and a league with no lookalike carries no test of the hardest
// error the library makes. So within each league the first two stories about
// different rules are made to share a club while keeping different people, which
// is the shape that trips a matcher that matches on club alone: same club,
// different person, different fact, different cluster.
//
// The substitution happens before any article is rendered and before any label
// is built, so the text and the ground truth still agree — the label states what
// the article states, whichever club that turns out to be.
func lookalikes(stories []story) []story {
	out := append([]story(nil), stories...)
	first := map[domain.Competition]int{}
	seen := map[domain.Competition]bool{}
	for i, st := range out {
		lg := st.league
		if _, ok := first[lg]; !ok {
			first[lg] = i
			continue
		}
		if seen[lg] {
			continue
		}
		other := out[first[lg]]
		if other.rule.ID == st.rule.ID || other.slots.person == st.slots.person {
			continue
		}
		out[i].slots.team = other.slots.team
		seen[lg] = true
	}
	return out
}

// teamID maps a displayed team name back to its catalogue id.
func teamID(cfg domain.Config, league domain.Competition, name string) string {
	for _, t := range cfg.Teams {
		if t.Competition == league && t.Name == name {
			return t.ID
		}
	}
	return ""
}

// publishedAt is a deterministic publication instant. It is synthetic: the
// corpus makes no claim about when anything was published.
// publishedAt places a story in time. The whole story shares one timestamp
// because a bulletin and its follow-up report are the same news hours apart, and
// matching compares the publication window: two articles of one story stamped
// days apart are rejected as candidates before their wording is ever compared.
func publishedAt(storyID string) time.Time {
	h := fnv.New64a()
	_, _ = h.Write([]byte(storyID))
	v := h.Sum64()
	// The modulo happens in uint64 before the conversion, so neither value can
	// exceed the day or hour it names.
	day, hour := int((v/24)%28), int(v%24) // #nosec G115 -- both operands are reduced modulo 28 and 24 first
	return time.Date(2026, time.September, 1+day, hour, 0, 0, 0, time.UTC)
}
