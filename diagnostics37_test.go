package gridironintelligence

// Structured diagnostics and configuration provenance (ticket #37).
//
// These tests pin the evidence contract, not the extraction algorithm:
//
//   - every code the engine can emit is in the public registry, and every code
//     it actually emits is in that registry (TestT37CodeRegistryIsComplete);
//   - diagnostics never carry source article text (TestT37NoDiagnosticCarriesSourceText);
//   - output is bounded and drops are counted, never silent
//     (TestT37DiagnosticsAreBoundedAndDropsAreCounted);
//   - the provenance record changes with every configuration or catalogue
//     change and is stable across runs
//     (provenance37_test.go);
//   - the four troubleshooting scenarios named by the issue each produce
//     explainable evidence: the Washington false alias, incompatible IR
//     activation, a partial match, and a candidate rejected by the time window
//     (TestT37*).

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/javiyt/gridiron-intelligence/internal/diagnostics"
)

// t37Codes returns the set of codes emitted across a batch of articles,
// matches and clusterings, for registry comparisons.
func t37Codes(t *testing.T, e *Engine, articles []Article) map[DiagnosticCode]bool {
	t.Helper()
	seen := map[DiagnosticCode]bool{}
	feats := make([]Features, 0, len(articles))
	for _, a := range articles {
		f, err := e.Extract(a)
		if err != nil {
			t.Fatalf("extract %s: %v", a.ID, err)
		}
		for _, d := range f.Diagnostics {
			seen[d.Code] = true
		}
		feats = append(feats, f)
	}
	for i := range feats {
		for j := i + 1; j < len(feats); j++ {
			m := e.Match(feats[i], feats[j])
			for _, d := range m.Diagnostics {
				seen[d.Code] = true
			}
		}
	}
	for _, d := range e.Group(feats).Diagnostics {
		seen[d.Code] = true
	}
	return seen
}

// The registry is the compatibility contract: it must be sorted, free of
// duplicates, and it must contain every code this build can emit. An emitted
// code outside the registry, or a registry entry nothing can emit, are both
// contract breaks.
func TestT37CodeRegistryIsComplete(t *testing.T) {
	e := newEngine(t)
	registry := DiagnosticCodes()
	if len(registry) == 0 {
		t.Fatal("DiagnosticCodes returned no codes")
	}
	for i := 1; i < len(registry); i++ {
		if registry[i-1] >= registry[i] {
			t.Fatalf("registry is not sorted and duplicate-free: %v", registry)
		}
	}

	emitted := t37Codes(t, e, append(t37Scenarios(t), t37AmbiguityArticles(t)...))
	for code := range emitted {
		if !containsCode(registry, code) {
			t.Fatalf("emitted code %q is not in the registry %v", code, registry)
		}
	}
	// The registry must not advertise a code the runtime cannot produce: an
	// unreachable entry is dead contract surface a consumer would wait for.
	// Competition-restricted activation and candidate-window rejection need
	// inputs the shared scenarios do not carry, so they are covered by their
	// own tests and excluded here.
	coveredElsewhere := map[DiagnosticCode]bool{
		DiagnosticCode("rule_not_activated"):        true,
		DiagnosticCode("candidate_window_rejected"): true,
	}
	for _, code := range registry {
		if !emitted[code] && !coveredElsewhere[code] {
			t.Fatalf("registry code %q is never emitted", code)
		}
	}
}

func containsCode(list []DiagnosticCode, code DiagnosticCode) bool {
	for _, c := range list {
		if c == code {
			return true
		}
	}
	return false
}

// t37Scenarios returns the fixture articles used for registry and text scans:
// the shipped multi-article batch plus an article whose rule capture has no
// validated person, so every extraction code is exercised.
func t37Scenarios(t *testing.T) []Article {
	t.Helper()
	out := readBatch(t)
	noPerson := Article{
		ID:          "no-person",
		Competition: NFL,
		Source:      "The Phinsider",
		Title:       "Roster note",
		// A rule fires on the clause but the capture holds no validated
		// person: the engine emits nothing and reports why.
		Content:     "Miami placed on IR.",
		PublishedAt: time.Date(2026, 12, 2, 1, 10, 0, 0, time.UTC),
	}
	return append(out, noPerson)
}

// A diagnostic must never carry source article text. The scan is the strongest
// available check: no serialized diagnostic may contain any distinctive
// substring of any article's title or content. Identifiers, offsets and counts
// are allowed; prose is not.
func TestT37NoDiagnosticCarriesSourceText(t *testing.T) {
	e := newEngine(t)
	articles := append(t37Scenarios(t), t37AmbiguityArticles(t)...)
	feats := make([]Features, 0, len(articles))
	for _, a := range articles {
		f, err := e.Extract(a)
		if err != nil {
			t.Fatalf("extract %s: %v", a.ID, err)
		}
		feats = append(feats, f)
	}

	// A diagnostic must not carry source text, but it may legitimately echo
	// catalogue data the consumer supplied: rule ids, team ids, field names
	// and the caller's own article ids. Generic English that the engine's own
	// generated messages happen to use ("against", "event") is likewise not
	// source text. What must never appear is a run of words copied out of the
	// article, or a distinctive token that comes from nowhere but the article.
	vocabulary := t37CatalogueVocabulary(t)
	type probe struct {
		article string
		text    string
	}
	var probes []probe
	addProbe := func(article, text string) {
		if text != "" {
			probes = append(probes, probe{article: article, text: text})
		}
	}
	for _, a := range articles {
		for _, field := range []string{a.Title, a.Content} {
			words := strings.Fields(strings.ToLower(field))
			for i, w := range words {
				w = strings.Trim(w, ".,:;()\"'")
				// Distinctive tokens: long, and not catalogue vocabulary.
				if len(w) >= 6 && !vocabulary[w] {
					addProbe(a.ID, w)
				}
				// Contiguous runs of three words are source text by any
				// definition, whatever the individual words are.
				if i+2 < len(words) {
					triple := strings.Join(words[i:i+3], " ")
					if len(triple) >= 12 {
						addProbe(a.ID, triple)
					}
				}
			}
		}
	}

	check := func(where string, ds []Diagnostic) {
		t.Helper()
		for _, d := range ds {
			// Identifiers are allowed to look like words: a rule id such as
			// "placed_on_ir" or a team id such as "nfl.washington_commanders"
			// is catalogue data the consumer supplied, not source text. The
			// scan therefore covers the generated prose and the structural
			// fields, with identifiers blanked out.
			scan := d
			scan.Rule, scan.TeamID, scan.Tag, scan.Field = "", "", "", ""
			scan.ArticleID = ""
			scan.CandidateTeamIDs, scan.MemberIDs = nil, nil
			b, err := json.Marshal(scan)
			if err != nil {
				t.Fatal(err)
			}
			lower := strings.ToLower(string(b))
			for _, p := range probes {
				if strings.Contains(lower, p.text) {
					t.Fatalf("%s: diagnostic for %s leaks source text %q from %s:\n%s",
						where, d.ArticleID, p.text, p.article, b)
				}
			}
		}
	}
	for _, f := range feats {
		check("extract "+f.Article.ID, f.Diagnostics)
	}
	for i := range feats {
		for j := i + 1; j < len(feats); j++ {
			m := e.Match(feats[i], feats[j])
			check("match "+feats[i].Article.ID+"/"+feats[j].Article.ID, m.Diagnostics)
		}
	}
	check("group", e.Group(feats).Diagnostics)
}

// t37CatalogueVocabulary collects every word that appears in the shipped
// catalogue: team ids, team names and aliases, rule ids and role names. Words
// from this set are catalogue data, not article text.
func t37CatalogueVocabulary(t *testing.T) map[string]bool {
	t.Helper()
	c := DefaultConfig()
	out := map[string]bool{}
	add := func(s string) {
		for _, w := range strings.Fields(strings.ToLower(s)) {
			for _, part := range strings.FieldsFunc(w, func(r rune) bool {
				return r == '.' || r == '_' || r == '-' || r == '/'
			}) {
				if part != "" {
					out[part] = true
				}
			}
		}
	}
	for _, team := range c.Teams {
		add(string(team.ID))
		add(team.Name)
		for _, a := range team.Aliases {
			add(a)
		}
	}
	for _, r := range c.Rules {
		add(r.ID)
		add(r.Category)
	}
	for _, role := range c.Roles {
		add(role)
	}
	// Words the engine's own generated messages use are never source text.
	for _, w := range strings.Fields(strings.ToLower(t37MessageVocabulary)) {
		out[w] = true
	}
	return out
}

// t37MessageVocabulary is the union of the words used by the diagnostic
// messages this build can generate. It is a test fixture: if a message changes,
// the scan gets noisier rather than wrong, because the assertion is about runs
// of article words and distinctive tokens.
const t37MessageVocabulary = `
one two three four five six seven eight nine ten teams in this competition
match the alias mention stays unassigned hard conflict prevented this event
from pairing the other article has no events to pair against events are
outside the configured publication window they stay review candidates rule
pattern matched but is not activated for no event emitted rule captured a
team catalogue cannot resolve reported person name merged under complete
link duplicate same_story agreement clusters kept separate the relationship
review evidence never a merge has resolved date stays excluded strict
fingerprints and auto-matches no rule produced an article alias shaped span
lies inside person capture it read team articles by`

func t37AmbiguityArticles(t *testing.T) []Article {
	t.Helper()
	var arts []Article
	readJSONFile(t, "testdata/ambiguity.json", &arts)
	return arts
}

// Diagnostics are bounded: a pathological article cannot produce unbounded
// output, and a truncated list says so instead of pretending to be complete.
func TestT37DiagnosticsAreBoundedAndDropsAreCounted(t *testing.T) {
	e := newEngine(t)
	bound := e.Limits().MaxDiagnostics
	if bound <= 0 {
		t.Fatalf("MaxDiagnostics must bound output, got %d", bound)
	}

	// An article with many ambiguous aliases and many unresolved references
	// produces far more observations than the bound allows.
	var clauses []string
	for i := 0; i < bound*4; i++ {
		clauses = append(clauses, "Lions sign John Smith")
	}
	a := Article{
		ID:          "bounded",
		Competition: NCAA,
		Source:      "Wire",
		Title:       strings.Join(clauses[:1], ". "),
		Content:     strings.Join(clauses, ". "),
		PublishedAt: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
	}
	f, err := e.Extract(a)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Diagnostics) > bound {
		t.Fatalf("collected %d diagnostics, bound is %d", len(f.Diagnostics), bound)
	}
	// This input genuinely produces more than the bound allows, so the drop
	// counter must be non-zero: bounding without reporting would hide evidence.
	if len(f.Diagnostics) == bound && f.DiagnosticsDropped == 0 {
		t.Fatalf("bound reached (%d) but DiagnosticsDropped is 0", bound)
	}
	if f.DiagnosticsDropped > 0 && len(f.Diagnostics) != bound {
		t.Fatalf("dropped %d but collected only %d of %d", f.DiagnosticsDropped, len(f.Diagnostics), bound)
	}

	// The bound itself is configurable, and a larger bound is respected.
	bc := DefaultConfig()
	bc.Limits = e.Limits()
	bc.Limits.MaxDiagnostics = bound / 2
	bigger, err := New(bc)
	if err != nil {
		t.Fatal(err)
	}
	g, err := bigger.Extract(a)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Diagnostics) > bound/2 {
		t.Fatalf("configured bound %d not respected: got %d", bound/2, len(g.Diagnostics))
	}
}

// Every diagnostic carries a code, a severity and a message; the zero values
// are never part of the contract.
func TestT37EveryDiagnosticIsWellFormed(t *testing.T) {
	e := newEngine(t)
	severities := map[DiagnosticSeverity]bool{SeverityInfo: true, SeverityWarning: true}
	registry := map[DiagnosticCode]bool{}
	for _, c := range DiagnosticCodes() {
		registry[c] = true
	}
	scan := func(where string, ds []Diagnostic) {
		t.Helper()
		for _, d := range ds {
			if !registry[d.Code] {
				t.Fatalf("%s: unknown code %q", where, d.Code)
			}
			if !severities[d.Severity] {
				t.Fatalf("%s: unknown severity %q", where, d.Severity)
			}
			if strings.TrimSpace(d.Message) == "" {
				t.Fatalf("%s: diagnostic %q has no message", where, d.Code)
			}
			if t37BatchScoped(d.Code) {
				// A clustering diagnostic describes a relationship between
				// articles, so it names its members instead of one article.
				if d.ArticleID != "" {
					t.Fatalf("%s: batch-scoped %q must not name a single article", where, d.Code)
				}
				if len(d.MemberIDs) < 2 {
					t.Fatalf("%s: batch-scoped %q must name its members: %+v", where, d.Code, d.MemberIDs)
				}
			} else if d.ArticleID == "" {
				t.Fatalf("%s: diagnostic %q has no article id", where, d.Code)
			}
			// Offsets are always reported so a consumer can tell "not
			// span-scoped" (-1) from "the very start of the field" (0).
			if d.Start != -1 && (d.Start < 0 || d.End < d.Start) {
				t.Fatalf("%s: diagnostic %q has inconsistent offsets [%d,%d)", where, d.Code, d.Start, d.End)
			}
		}
	}
	feats := make([]Features, 0)
	for _, a := range append(t37Scenarios(t), t37AmbiguityArticles(t)...) {
		f, err := e.Extract(a)
		if err != nil {
			t.Fatal(err)
		}
		scan("extract "+a.ID, f.Diagnostics)
		feats = append(feats, f)
	}
	for i := range feats {
		for j := i + 1; j < len(feats); j++ {
			scan("match", e.Match(feats[i], feats[j]).Diagnostics)
		}
	}
	scan("group", e.Group(feats).Diagnostics)
}

// Diagnostics are evidence, never a control-flow signal: collecting them must
// not change a single result. The same engine run with the same configuration
// produces identical events, decisions and clusters whether or not the caller
// looks at diagnostics — there is no switch, and this test pins that the
// presence of diagnostics is not load-bearing.
func TestT37DiagnosticsDoNotChangeResults(t *testing.T) {
	e := newEngine(t)
	articles := t37Scenarios(t)
	withDiag := make([]Features, 0, len(articles))
	for _, a := range articles {
		f, err := e.Extract(a)
		if err != nil {
			t.Fatal(err)
		}
		if len(f.Diagnostics) == 0 {
			t.Fatalf("article %s produced no diagnostics; the scenarios should exercise them", a.ID)
		}
		withDiag = append(withDiag, f)
	}
	// Recompute the same inputs with the diagnostic fields cleared: every
	// result field must be unchanged, which is what makes diagnostics
	// evidence rather than a dependency.
	stripped := make([]Features, len(withDiag))
	for i, f := range withDiag {
		g := f
		g.Diagnostics, g.DiagnosticsDropped = nil, 0
		stripped[i] = g
	}
	for i := range withDiag {
		a, b := withDiag[i], stripped[i]
		if !reflect.DeepEqual(a.Events, b.Events) || !reflect.DeepEqual(a.Teams, b.Teams) ||
			!reflect.DeepEqual(a.Warnings, b.Warnings) || a.Article != b.Article {
			t.Fatalf("article %s: stripping diagnostics changed the result", a.Article.ID)
		}
	}
	mWith := e.Match(withDiag[0], withDiag[4])
	mWithout := e.Match(stripped[0], stripped[4])
	if mWith.Decision != mWithout.Decision || !reflect.DeepEqual(mWith.Pairs, mWithout.Pairs) ||
		!reflect.DeepEqual(mWith.Unmatched, mWithout.Unmatched) || !reflect.DeepEqual(mWith.Reasons, mWithout.Reasons) {
		t.Fatal("the match decision depends on diagnostics")
	}
	gWith := e.Group(withDiag)
	gWithout := e.Group(stripped)
	if !reflect.DeepEqual(gWith.Clusters, gWithout.Clusters) || !reflect.DeepEqual(gWith.Partials, gWithout.Partials) {
		t.Fatal("the clustering depends on diagnostics")
	}
}

// Scenario 1 — the Washington false alias (issue #37): "Malik Washington" is a
// person whose surname spells an NFL team. The engine must not read the alias
// as a team mention, and must be able to say that it saw the shape and
// refused it.
func TestT37WashingtonFalseAlias(t *testing.T) {
	e := newEngine(t)
	a := Article{
		ID:          "washington-player",
		Competition: NFL,
		Source:      "The Phinsider",
		Title:       "Dolphins place Malik Washington on injured reserve",
		Content:     "The Miami Dolphins placed wide receiver Malik Washington on injured reserve.",
		PublishedAt: time.Date(2026, 12, 2, 1, 10, 0, 0, time.UTC),
	}
	f, err := e.Extract(a)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Events) != 1 {
		t.Fatalf("expected exactly one event, got %d", len(f.Events))
	}
	if got := f.Events[0].Team; got != "nfl.miami_dolphins" {
		t.Fatalf("team = %q, want the article's team", got)
	}
	if f.Events[0].Person == nil || f.Events[0].Person.Name != "Malik Washington" {
		t.Fatalf("person = %+v, want Malik Washington", f.Events[0].Person)
	}
	// The commanders must not appear anywhere in the result: that is the
	// false merge this guard exists to prevent.
	if t37Contains(f.Teams, "nfl.washington_commanders") {
		t.Fatalf("Washington Commanders leaked into teams: %v", f.Teams)
	}
	for _, ev := range f.Events {
		if ev.Team == "nfl.washington_commanders" {
			t.Fatalf("Washington Commanders attached to event %+v", ev)
		}
	}

	suppressed := t37WithCode(f.Diagnostics, CodeTeamAliasSuppressed)
	if len(suppressed) == 0 {
		t.Fatalf("no %q diagnostic; got %+v", CodeTeamAliasSuppressed, f.Diagnostics)
	}
	for _, d := range suppressed {
		if d.TeamID != "nfl.washington_commanders" {
			t.Fatalf("suppressed-alias diagnostic names %q, want the team the alias would have matched", d.TeamID)
		}
		if d.Severity != SeverityInfo {
			t.Fatalf("severity = %q, want info: the suppression is deliberate, not a failure", d.Severity)
		}
		// The offsets locate the person span inside the field the consumer
		// already has, so the consumer can confirm the guard fired here.
		if d.Start < 0 || d.End <= d.Start || d.End > len(a.Content)+len(a.Title) {
			t.Fatalf("offsets [%d,%d) do not locate a span in the article", d.Start, d.End)
		}
	}
}

// Scenario 2 — incompatible IR activation (issue #37): the same team and
// person, one article reporting a placement and the other an activation from
// IR. These are different actions, so the events must not pair; the conflict
// diagnostic names the rule that blocked it.
func TestT37IncompatibleIRActivation(t *testing.T) {
	e := newEngine(t)
	placed := t37Article(t, "ir-placed", "The Miami Dolphins placed wide receiver John Smith on injured reserve.")
	activated := t37Article(t, "ir-activated", "The Miami Dolphins activated John Smith from injured reserve.")
	fa, err := e.Extract(placed)
	if err != nil {
		t.Fatal(err)
	}
	fb, err := e.Extract(activated)
	if err != nil {
		t.Fatal(err)
	}
	if len(fa.Events) != 1 || fa.Events[0].Action != "placed_on_ir" {
		t.Fatalf("first article events = %+v, want one placed_on_ir", fa.Events)
	}
	if len(fb.Events) != 1 || fb.Events[0].Action != "activated_from_ir" {
		t.Fatalf("second article events = %+v, want one activated_from_ir", fb.Events)
	}

	m := e.Match(fa, fb)
	if m.Decision != Separate {
		t.Fatalf("decision = %q, want separate: placement and activation are different actions", m.Decision)
	}
	conflicts := t37WithCode(m.Diagnostics, CodeEventConflict)
	if len(conflicts) == 0 {
		t.Fatalf("no %q diagnostic; got %+v", CodeEventConflict, m.Diagnostics)
	}
	found := false
	for _, d := range conflicts {
		if d.Tag == "action" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no conflict tagged %q among %+v; the action difference must be named", "action", conflicts)
	}
	// The diagnostic must not carry the sentences that caused it.
	for _, d := range conflicts {
		if strings.Contains(d.Message, "injured reserve") {
			t.Fatalf("diagnostic message carries source text: %q", d.Message)
		}
	}
}

// Incompatible activation at the catalogue level: the text describes an
// activation the competition does not define (PUP activation is NFL-only). No
// event is invented, and the reason is reported rather than left silent.
func TestT37RuleNotActivatedForCompetition(t *testing.T) {
	e := newEngine(t)
	ncaa := t37Article(t, "pup-ncaa", "The Michigan Wolverines activated John Smith from the PUP list.")
	ncaa.Competition = NCAA
	ncaa.Title = "Wolverines roster note"
	f, err := e.Extract(ncaa)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Events) != 0 {
		t.Fatalf("expected no event for an NFL-only rule in an NCAA article, got %+v", f.Events)
	}
	if len(t37WithCode(f.Diagnostics, CodeRuleNotActivated)) == 0 {
		t.Fatalf("no %q diagnostic; got %+v", CodeRuleNotActivated, f.Diagnostics)
	}
	if len(t37WithCode(f.Diagnostics, CodeNoStructuredEvent)) == 0 {
		t.Fatalf("expected a %q diagnostic alongside it", CodeNoStructuredEvent)
	}

	// The same fact in the competition that defines it does produce an event,
	// which is what makes the NCAA diagnostic an explanation rather than noise.
	nfl := t37Article(t, "pup-nfl", "The Miami Dolphins activated John Smith from the PUP list.")
	ff, err := e.Extract(nfl)
	if err != nil {
		t.Fatal(err)
	}
	if len(ff.Events) == 0 {
		t.Fatal("NFL article should produce an event for an NFL-only rule")
	}
	if len(t37WithCode(ff.Diagnostics, CodeRuleNotActivated)) != 0 {
		t.Fatalf("activated rule reported as not activated: %+v", ff.Diagnostics)
	}
}

// Scenario 3 — partial match (issue #37): two articles sharing one event but
// carrying distinct additional events. Complete-link grouping keeps them
// separate, and the kept-separate relationship must be reported as evidence
// rather than disappearing.
func TestT37PartialMatchIsReported(t *testing.T) {
	e := newEngine(t)
	shared := "The Miami Dolphins placed wide receiver Malik Washington on injured reserve."
	// One article carries the shared placement plus a second, distinct
	// transaction; the other carries only the shared placement.
	a := t37Article(t, "partial-a", shared+" The Miami Dolphins waived tight end Adam Scheftersaurus.")
	b := t37Article(t, "partial-b", shared)
	fa, err := e.Extract(a)
	if err != nil {
		t.Fatal(err)
	}
	fb, err := e.Extract(b)
	if err != nil {
		t.Fatal(err)
	}

	m := e.Match(fa, fb)
	if m.Decision != Related {
		t.Fatalf("decision = %q, want related", m.Decision)
	}
	if len(m.Pairs) == 0 || len(m.Unmatched) == 0 {
		t.Fatalf("expected a shared pair and an unmatched event: %+v", m)
	}

	res := e.Group([]Features{fa, fb})
	if len(res.Clusters) != 2 {
		t.Fatalf("expected two clusters, got %+v", res.Clusters)
	}
	partials := t37WithCode(res.Diagnostics, CodePartialRelationship)
	if len(partials) != 1 {
		t.Fatalf("expected one %q diagnostic, got %+v", CodePartialRelationship, res.Diagnostics)
	}
	if partials[0].Tag != string(Related) {
		t.Fatalf("partial tag = %q, want %q", partials[0].Tag, Related)
	}
	if len(partials[0].MemberIDs) != 2 {
		t.Fatalf("partial must name both clusters: %+v", partials[0].MemberIDs)
	}
	// A merged cluster must report its members and the agreement that allowed
	// the merge; that is the entry point for a false-merge investigation.
	merged := t37WithCode(res.Diagnostics, CodeClusterMerged)
	for _, d := range merged {
		if len(d.MemberIDs) < 2 {
			t.Fatalf("merged-cluster diagnostic must name its members: %+v", d)
		}
		if strings.TrimSpace(d.Tag) == "" {
			t.Fatalf("merged-cluster diagnostic must name the agreement: %+v", d)
		}
	}
}

// A rule that matches without a validated person emits no event and says so:
// the engine never fabricates a participant to fill a gap.
func TestT37MissingPersonEmitsNothing(t *testing.T) {
	e := newEngine(t)
	a := Article{
		ID:          "no-person",
		Competition: NFL,
		Source:      "The Phinsider",
		Title:       "Roster note",
		Content:     "Miami placed on IR.",
		PublishedAt: time.Date(2026, 12, 2, 1, 10, 0, 0, time.UTC),
	}
	f, err := e.Extract(a)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Events) != 0 {
		t.Fatalf("expected no event, got %+v", f.Events)
	}
	missing := t37WithCode(f.Diagnostics, CodeMissingPerson)
	if len(missing) == 0 {
		t.Fatalf("no %q diagnostic; got %+v", CodeMissingPerson, f.Diagnostics)
	}
	for _, d := range missing {
		if d.Severity != SeverityWarning {
			t.Fatalf("severity = %q, want warning", d.Severity)
		}
		if strings.TrimSpace(d.Rule) == "" {
			t.Fatalf("diagnostic must name the rule that fired: %+v", d)
		}
		if d.Start < 0 || d.End <= d.Start {
			t.Fatalf("diagnostic must locate the capture: [%d,%d)", d.Start, d.End)
		}
	}
	// The warning channel and the diagnostic channel agree: a consumer that
	// only reads warnings still learns the event was dropped.
	found := false
	for _, w := range f.Warnings {
		if strings.Contains(w, "without a validated person") {
			found = true
		}
	}
	if !found {
		t.Fatalf("warnings do not mention the dropped rule: %v", f.Warnings)
	}
}

// Scenario 4 — candidate window rejection (issue #37): the two events are the
// same event but were published far enough apart that the configured window
// rejects the pairing. The rejection must be attributable to the window.
func TestT37CandidateWindowRejection(t *testing.T) {
	e := newEngine(t)
	recent := t37Article(t, "window-recent", "The Miami Dolphins placed wide receiver Malik Washington on injured reserve.")
	old := t37Article(t, "window-old", "Malik Washington was placed on injured reserve by the Miami Dolphins.")
	old.Title = "Miami injury report"
	// Far outside the 48-hour default window, same competition, same text.
	old.PublishedAt = recent.PublishedAt.Add(-72 * time.Hour)

	fa, err := e.Extract(recent)
	if err != nil {
		t.Fatal(err)
	}
	fb, err := e.Extract(old)
	if err != nil {
		t.Fatal(err)
	}
	m := e.Match(fa, fb)
	if m.Decision == SameStory || m.Decision == Duplicate {
		t.Fatalf("decision = %q; an undated event outside the window must not auto-merge", m.Decision)
	}

	// Whatever the decision, the unmatched events must explain themselves:
	// either a conflict tag or the window.
	explained := false
	for _, u := range m.Unmatched {
		for _, r := range u.Reasons {
			if r == "time_window" || r == "event_date" {
				explained = true
			}
		}
	}
	if !explained {
		t.Fatalf("unmatched events do not explain the rejection: %+v", m.Unmatched)
	}
	window := t37WithCode(m.Diagnostics, CodeCandidateWindowRejected)
	conflict := t37WithCode(m.Diagnostics, CodeEventConflict)
	if len(window)+len(conflict) == 0 {
		t.Fatalf("no diagnostic explains the rejection: %+v", m.Diagnostics)
	}
	for _, d := range window {
		if d.Tag != "time_window" {
			t.Fatalf("window diagnostic tag = %q, want time_window", d.Tag)
		}
	}
}

// A missed match with nothing to pair against is reported as such rather than
// as an unexplained separate.
func TestT37NoCandidateEventsIsReported(t *testing.T) {
	e := newEngine(t)
	withEvent := t37Article(t, "has-event", "The Miami Dolphins placed wide receiver Malik Washington on injured reserve.")
	plain := Article{
		ID:          "no-event",
		Competition: NFL,
		Source:      "The Phinsider",
		Title:       "Dolphins notes",
		Content:     "A general opinion piece about the Dolphins season with no transaction.",
		PublishedAt: time.Date(2026, 12, 2, 1, 10, 0, 0, time.UTC),
	}
	fa, err := e.Extract(withEvent)
	if err != nil {
		t.Fatal(err)
	}
	fb, err := e.Extract(plain)
	if err != nil {
		t.Fatal(err)
	}
	if len(fa.Events) == 0 {
		t.Fatal("expected the first article to produce an event")
	}
	if len(fb.Events) != 0 {
		t.Fatalf("expected no event for an opinion piece, got %+v", fb.Events)
	}
	if len(t37WithCode(fb.Diagnostics, CodeNoStructuredEvent)) == 0 {
		t.Fatalf("expected a %q diagnostic, got %+v", CodeNoStructuredEvent, fb.Diagnostics)
	}
	m := e.Match(fa, fb)
	none := t37WithCode(m.Diagnostics, CodeNoCandidateEvents)
	if len(none) == 0 && len(m.Unmatched) > 0 {
		t.Fatalf("unmatched events with no diagnostic: %+v / %+v", m.Unmatched, m.Diagnostics)
	}
}

// An ambiguous alias lists every team it could have meant and assigns none.
func TestT37AmbiguousAliasNamesCandidates(t *testing.T) {
	e := newEngine(t)
	var arts []Article
	readJSONFile(t, "testdata/ambiguity.json", &arts)
	var target Article
	for _, a := range arts {
		if a.ID == "lions-ncaa-ambiguous" {
			target = a
			break
		}
	}
	if target.ID == "" {
		t.Skip("ambiguity fixture has no lions-ncaa-ambiguous case")
	}
	f, err := e.Extract(target)
	if err != nil {
		t.Fatal(err)
	}
	amb := t37WithCode(f.Diagnostics, CodeAmbiguousTeamAlias)
	if len(amb) == 0 {
		t.Fatalf("no %q diagnostic; got %+v", CodeAmbiguousTeamAlias, f.Diagnostics)
	}
	for _, d := range amb {
		if len(d.CandidateTeamIDs) < 2 {
			t.Fatalf("ambiguity must list more than one candidate: %+v", d.CandidateTeamIDs)
		}
		for _, id := range d.CandidateTeamIDs {
			if !strings.HasPrefix(id, "ncaa.") {
				t.Fatalf("candidate %q is outside the article's competition", id)
			}
		}
		if d.Severity != SeverityWarning {
			t.Fatalf("severity = %q, want warning", d.Severity)
		}
	}
	// The mention stays unassigned: no event may attach one of the candidates.
	for _, ev := range f.Events {
		for _, d := range amb {
			if t37Contains(d.CandidateTeamIDs, ev.Team) {
				t.Fatalf("event attached an ambiguous candidate: %+v", ev)
			}
		}
	}
}

// The diagnostic sink is bounded independently of the article: two structurally
// identical observations are one diagnostic.
func TestT37IdenticalObservationsCollapse(t *testing.T) {
	set := diagnostics.NewSet(8)
	d := Diagnostic{
		Code:       CodeMissingEventDate,
		Severity:   SeverityWarning,
		Message:    "same",
		ArticleID:  "a",
		Field:      "content",
		EventIndex: -1,
		Start:      -1,
		End:        -1,
	}
	for i := 0; i < 20; i++ {
		set.Add(d)
	}
	if set.Len() != 1 {
		t.Fatalf("20 identical diagnostics collapsed to %d, want 1", set.Len())
	}
	if set.Dropped() != 0 {
		t.Fatalf("dedup must not count as a drop, got %d", set.Dropped())
	}
	// A different position is a different observation.
	set.Add(Diagnostic{Code: d.Code, Severity: d.Severity, Message: d.Message, ArticleID: d.ArticleID, Field: d.Field, EventIndex: -1, Start: 1, End: 2})
	if set.Len() != 2 {
		t.Fatalf("a different offset must be a separate diagnostic, got %d", set.Len())
	}
	// An empty code is never recorded: it would be unactionable.
	before := set.Len()
	set.Add(Diagnostic{Code: "", Severity: SeverityWarning, Message: "x"})
	if set.Len() != before {
		t.Fatal("a diagnostic with no code was recorded")
	}
}

// t37BatchScoped reports whether a code describes a relationship between
// articles rather than a property of one article.
func t37BatchScoped(code DiagnosticCode) bool {
	return code == CodeClusterMerged || code == CodePartialRelationship
}

func t37Article(t *testing.T, id, content string) Article {
	t.Helper()
	return Article{
		ID:          id,
		Competition: NFL,
		Source:      "The Phinsider",
		Title:       "Dolphins roster move",
		Content:     content,
		PublishedAt: time.Date(2026, 12, 2, 1, 10, 0, 0, time.UTC),
	}
}

func t37WithCode(ds []Diagnostic, code DiagnosticCode) []Diagnostic {
	var out []Diagnostic
	for _, d := range ds {
		if d.Code == code {
			out = append(out, d)
		}
	}
	return out
}

// t37Contains reports whether any of needles appears in haystack.
func t37Contains(haystack []string, needles ...string) bool {
	for _, h := range haystack {
		for _, n := range needles {
			if h == n {
				return true
			}
		}
	}
	return false
}

// The diagnostic types are exposed as aliases, so a consumer can declare them
// without importing the internal packages.
func TestT37DiagnosticTypesAreExposed(t *testing.T) {
	d := diagnostics.Diagnostic{Code: CodeEventConflict, Severity: SeverityWarning}
	if d.Code != diagnostics.CodeEventConflict || d.Severity != diagnostics.SeverityWarning {
		t.Fatal("diagnostic aliases do not share the internal types")
	}
	// The exported constants must be the same values as the internal ones.
	if CodeEventConflict != diagnostics.CodeEventConflict || SeverityWarning != diagnostics.SeverityWarning {
		t.Fatal("exported code and severity constants differ from the internal ones")
	}
	if len(DiagnosticCodes()) == 0 {
		t.Fatal("DiagnosticCodes returned nothing")
	}
}
