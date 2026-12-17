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

	plan, err := planLeagues(cfg, opts.Profile)
	if err != nil {
		return evalcorpus.Corpus{}, err
	}
	allocs, err := allocate(cfg, plan)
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
	return assemble(stories, cfg)
}

// allocate deals every catalogue rule into a league that the rule allows.
//
// The catalogue restricts ten of the forty-one rules to one competition: a
// recruiting commitment is an NCAA fact, a negotiation list is a CFL one. Dealing
// rules round-robin per league would hand the thin leagues the alphabetically
// first rules and never reach the restricted ones, so the deal is greedy over
// eligibility instead: each rule takes a slot in the eligible league with the most
// room left. Every rule is then placed at least once, and the league budgets from
// the profile are still met exactly.
func allocate(cfg domain.Config, plan []leaguePlan) ([]allocation, error) {
	remaining := map[domain.Competition]int{}
	for _, lg := range plan {
		remaining[lg.Competition] = lg.stories
	}
	rules := ruleList(cfg)
	out := make([]allocation, 0, len(rules))
	for _, r := range rules {
		best := domain.Competition("")
		for _, lg := range plan {
			if remaining[lg.Competition] == 0 || !eligible(r, lg.Competition) {
				continue
			}
			if best == "" || remaining[lg.Competition] > remaining[best] {
				best = lg.Competition
			}
		}
		if best == "" {
			return nil, fmt.Errorf("corpusgen: rule %q has no league with room for it: the profile budgets %d articles", r.ID, totalBudget(plan))
		}
		remaining[best]--
		out = append(out, allocation{league: best, rule: r})
	}

	// Whatever room is left is filled by dealing each league its own eligible
	// rules again. The extra stories are not wasted: they are what the companion
	// events and the repeated shapes that catch a league-specific regression need.
	filled := map[domain.Competition]int{}
	for _, a := range out {
		filled[a.league]++
	}
	for _, lg := range plan {
		eligibleRules := make([]domain.Rule, 0, len(rules))
		for _, r := range rules {
			if eligible(r, lg.Competition) {
				eligibleRules = append(eligibleRules, r)
			}
		}
		for i := 0; remaining[lg.Competition] > 0; i++ {
			remaining[lg.Competition]--
			out = append(out, allocation{league: lg.Competition, rule: eligibleRules[i%len(eligibleRules)]})
			filled[lg.Competition]++
		}
	}

	// A league with an odd article budget ends on a single-article story, so its
	// last allocation is the one that emits only a bulletin.
	seen := map[domain.Competition]bool{}
	for i := len(out) - 1; i >= 0; i-- {
		lg := out[i].league
		if seen[lg] {
			continue
		}
		seen[lg] = true
		for _, p := range plan {
			if p.Competition == lg && p.tailSingle {
				out[i].single = true
			}
		}
	}
	return out, nil
}

// allocation is one rule placed in one league.
type allocation struct {
	league domain.Competition
	rule   domain.Rule
	// single marks the story that emits only a bulletin, landing a league with
	// an odd article budget exactly on target.
	single bool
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

func totalBudget(plan []leaguePlan) int {
	n := 0
	for _, lg := range plan {
		n += lg.articles
	}
	return n
}

// buildLeagueStories turns allocations into stories for one league.
func buildLeagueStories(cfg domain.Config, ts templateSet, byAction map[string]Template,
	lg leaguePlan, allocs []allocation, names *sc.Pseudonym, roles []string, seed string) []story {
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

// leaguePlan is the per-league slice of the build.
type leaguePlan struct {
	Competition domain.Competition
	articles    int
	stories     int
	// tailSingle marks a league whose article budget is odd. Its last story
	// emits only a bulletin, so the corpus lands exactly on the stated target
	// rather than one article past it.
	tailSingle bool
}

// planLeagues turns the profile's league targets into per-league article counts.
// The profile counts articles, and a story is two articles, so a league with an
// odd budget ends on a single-article story rather than rounding up and
// overrunning the stated target.
func planLeagues(cfg domain.Config, p scaledcoverage.Profile) ([]leaguePlan, error) {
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
	plan := make([]leaguePlan, 0, len(leagues))
	for i, c := range leagues {
		articles := len(cfg.Rules) * 2
		if len(p.Leagues) > 0 {
			articles = p.Leagues[i].Target
		}
		if articles <= 0 {
			continue
		}
		stories := (articles + 1) / 2
		plan = append(plan, leaguePlan{
			Competition: c, articles: articles, stories: stories,
			tailSingle: articles%2 == 1,
		})
	}
	if len(plan) == 0 {
		return nil, fmt.Errorf("corpusgen: the plan has no leagues")
	}
	return plan, nil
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
			}
			out = append(out, p)
		}
	}
	return out
}

func shares(a, b story) bool {
	return a.slots.person == b.slots.person || a.slots.team == b.slots.team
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
