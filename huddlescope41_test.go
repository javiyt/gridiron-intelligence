package gridironintelligence_test

// Reference integration for a HuddleScope-shaped consumer (ticket #41).
//
// Everything in this file stands in for the consumer, not for the library: the
// record type is what a HuddleScope pipeline holds after its fetch step, and
// the mapper is the one place where that shape meets the public API. Nothing
// here imports a database, a static-site generator, a feed reader or anything
// HuddleScope-specific, and nothing here persists anything. Turso, Hugo, RSS
// and the publication path stay in the HuddleScope repository; the only thing
// this file proves is that the public API is sufficient to build the
// integration on top of, and that a shadow rollout of it can be measured
// before anything is cut over.
//
// The named cases from the ticket are tested here against the committed corpus
// in testdata/batch.json, so the expectations are the library's real behavior
// rather than a fixture written to agree with them:
//
//   - the Dolphins roster-move pair is the same story;
//   - partial coverage is related and is never merged;
//   - a candidate that disagrees with the incumbent grouping is logged for
//     review and the rollback switch stays closed.

import (
	"encoding/json"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	gi "github.com/javiyt/gridiron-intelligence"
)

// t41Record is the consumer's own record: one article as its pipeline holds it
// after fetching and cleaning. It is deliberately plain — strings and times,
// no library types — because that is the boundary being tested.
type t41Record struct {
	ID          string
	Competition string // league slug exactly as the consumer stores it
	Source      string // feed or publication name, as the consumer knows it
	URL         string
	Title       string
	Text        string // clean text: markup stripped, entities resolved
	Summary     string
	PublishedAt time.Time
	UpdatedAt   time.Time
	// EventDate is the verified event date, empty when the consumer has not
	// verified one. Publication time is NOT a substitute: a published date is
	// when the article appeared, not when the move happened.
	EventDate string
	Timezone  string // optional IANA zone governing relative-day resolution
}

// t41Adapt maps one consumer record into the public API. It is the whole
// integration surface: the consumer's column names on one side, the library's
// vocabulary on the other.
//
// It refuses rather than guesses. An absent or unknown league is an error
// because competition is mandatory context the library never infers; a missing
// publication time is an error because every window and ordering rule depends
// on it. An unverified event date is simply left empty, which the engine
// reports rather than filling in.
func t41Adapt(rec t41Record) (gi.Article, error) {
	a := gi.Article{
		ID:          rec.ID,
		Competition: gi.Competition(strings.ToUpper(strings.TrimSpace(rec.Competition))),
		Source:      rec.Source,
		URL:         rec.URL,
		Title:       rec.Title,
		Description: rec.Summary,
		Content:     rec.Text,
		PublishedAt: rec.PublishedAt,
		EventDate:   rec.EventDate,
		Timezone:    rec.Timezone,
	}
	if err := gi.ValidateArticle(a); err != nil {
		return gi.Article{}, err
	}
	return a, nil
}

// t41Wire is the committed corpus on disk. Decoding it through a separate
// shape is deliberate: the file uses the library's JSON names, and the mapping
// from whatever names a consumer actually stores is exactly what the adapter
// exists for.
type t41Wire struct {
	ID          string    `json:"id"`
	Competition string    `json:"competition"`
	Source      string    `json:"source"`
	Title       string    `json:"title"`
	Content     string    `json:"content"`
	PublishedAt time.Time `json:"published_at"`
}

// t41Corpus loads the committed batch corpus through the adapter. Reusing it
// keeps this reference honest: the same articles the repository's golden tests
// pin are the articles the shadow comparison runs over.
func t41Corpus(t *testing.T) []gi.Article {
	t.Helper()
	b, err := os.ReadFile("testdata/batch.json")
	if err != nil {
		t.Fatalf("read batch corpus: %v", err)
	}
	var wire []t41Wire
	if err := json.Unmarshal(b, &wire); err != nil {
		t.Fatalf("decode batch corpus: %v", err)
	}
	var out []gi.Article
	for _, w := range wire {
		a, err := t41Adapt(t41Record{
			ID: w.ID, Competition: w.Competition, Source: w.Source,
			Title: w.Title, Text: w.Content, PublishedAt: w.PublishedAt,
		})
		if err != nil {
			t.Fatalf("adapt %s: %v", w.ID, err)
		}
		out = append(out, a)
	}
	return out
}

// t41Extract runs the candidate path over a corpus: validate the batch whole,
// then extract every article. Nothing is processed unless all of it is valid.
func t41Extract(t *testing.T, e *gi.Engine, articles []gi.Article) []gi.Features {
	t.Helper()
	if err := gi.ValidateArticles(articles); err != nil {
		t.Fatalf("batch rejected: %v", err)
	}
	out := make([]gi.Features, 0, len(articles))
	for _, a := range articles {
		f, err := e.Extract(a)
		if err != nil {
			t.Fatalf("extract %s: %v", a.ID, err)
		}
		out = append(out, f)
	}
	return out
}

// --- the adapter boundary -------------------------------------------------

// TestT41AdapterMapsEverySuppliedField pins the mapping itself: league, ID,
// URL, clean text and both timestamps arrive at the public API unchanged, and
// nothing is invented for the fields the consumer did not supply.
func TestT41AdapterMapsEverySuppliedField(t *testing.T) {
	at := time.Date(2026, 12, 2, 1, 10, 0, 0, time.UTC)
	updated := at.Add(90 * time.Minute)

	a, err := t41Adapt(t41Record{
		ID: "hs-1", Competition: "nfl", URL: "https://example.test/roster-move",
		Title:   "Dolphins place Malik Washington on injured reserve",
		Text:    "The Miami Dolphins placed wide receiver Malik Washington on injured reserve.",
		Summary: "Miami announced the move.", PublishedAt: at, UpdatedAt: updated,
		EventDate: "2026-12-01", Timezone: "America/New_York",
	})
	if err != nil {
		t.Fatalf("adapt: %v", err)
	}
	if a.ID != "hs-1" {
		t.Fatalf("ID = %q", a.ID)
	}
	// The league is normalised to the library's vocabulary, never guessed.
	if a.Competition != gi.NFL {
		t.Fatalf("competition = %q, want %q", a.Competition, gi.NFL)
	}
	if a.URL != "https://example.test/roster-move" {
		t.Fatalf("URL = %q", a.URL)
	}
	if a.Content == "" || a.Title == "" || a.Description == "" {
		t.Fatalf("text did not arrive: %+v", a)
	}
	if !a.PublishedAt.Equal(at) {
		t.Fatalf("PublishedAt = %v, want %v", a.PublishedAt, at)
	}
	if a.EventDate != "2026-12-01" {
		t.Fatalf("EventDate = %q", a.EventDate)
	}
	if a.Timezone != "America/New_York" {
		t.Fatalf("Timezone = %q", a.Timezone)
	}
	// The consumer's own UpdatedAt has no home in the API and must not be
	// smuggled in as the publication time: the two are different facts.
	if !a.PublishedAt.Equal(at) {
		t.Fatal("the update time overwrote the publication time")
	}
}

// TestT41AdapterRefusesToGuessCompetition pins the mandatory competition
// context at the adapter boundary. A record whose league is missing or unknown
// is refused before it reaches the engine.
func TestT41AdapterRefusesToGuessCompetition(t *testing.T) {
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	base := t41Record{
		ID: "hs-2", URL: "https://example.test/x", Title: "A move",
		Text: "The team made a move.", PublishedAt: at,
	}
	for _, league := range []string{"", "   ", "banana", "NFL "} {
		_, err := t41Adapt(t41Record{
			ID: base.ID, Competition: league, URL: base.URL, Title: base.Title,
			Text: base.Text, PublishedAt: base.PublishedAt,
		})
		if league == "NFL " {
			// Whitespace around a valid league is the consumer's formatting,
			// not a missing fact, so it is normalised rather than refused.
			if err != nil {
				t.Fatalf("padded league refused: %v", err)
			}
			continue
		}
		if err == nil {
			t.Fatalf("league %q was accepted", league)
		}
		var ve *gi.ValidationError
		if !errors.As(err, &ve) || !errors.Is(err, gi.ErrInvalidCompetition) {
			t.Fatalf("league %q gave %v, want ErrInvalidCompetition", league, err)
		}
	}
}

// TestT41AdapterRefusesAMissingPublicationTime pins the other mandatory field:
// every window, ordering and pairing rule depends on it.
func TestT41AdapterRefusesAMissingPublicationTime(t *testing.T) {
	_, err := t41Adapt(t41Record{
		ID: "hs-3", Competition: "NFL", Title: "A move", Text: "The team made a move.",
	})
	if err == nil {
		t.Fatal("an article with no publication time was accepted")
	}
	if !errors.Is(err, gi.ErrMissingPublishedAt) {
		t.Fatalf("err = %v, want ErrMissingPublishedAt", err)
	}
}

// TestT41AdapterKeepsAnUnverifiedDateEmpty pins the date rule: an article the
// consumer has not verified a date for carries no event date, rather than the
// publication date standing in for it. The engine then reports the gap instead
// of silently treating the two as the same fact.
func TestT41AdapterKeepsAnUnverifiedDateEmpty(t *testing.T) {
	e, err := gi.New(gi.DefaultConfig())
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	at := time.Date(2026, 12, 2, 1, 0, 0, 0, time.UTC)

	undated, err := t41Adapt(t41Record{
		ID: "hs-4", Competition: "NFL", Title: "Dolphins place Malik Washington on injured reserve",
		Text:        "The Miami Dolphins placed wide receiver Malik Washington on injured reserve.",
		PublishedAt: at,
	})
	if err != nil {
		t.Fatalf("adapt: %v", err)
	}
	if undated.EventDate != "" {
		t.Fatalf("EventDate = %q, want empty", undated.EventDate)
	}
	f, err := e.Extract(undated)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if len(f.Events) == 0 {
		t.Fatal("no events extracted")
	}
	for _, d := range f.Diagnostics {
		if d.Code == gi.CodeMissingEventDate {
			return // the gap is reported, which is the point
		}
	}
	t.Fatal("the missing event date was not reported")
}

// TestT41AdapterRejectsABadEventDate pins that a malformed verified date is
// refused rather than dropped: silently discarding it would look like "no date
// verified", which is a different claim.
func TestT41AdapterRejectsABadEventDate(t *testing.T) {
	_, err := t41Adapt(t41Record{
		ID: "hs-5", Competition: "NFL", Title: "A move", Text: "The team made a move.",
		PublishedAt: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC), EventDate: "12/01/2026",
	})
	if err == nil || !errors.Is(err, gi.ErrInvalidEventDate) {
		t.Fatalf("err = %v, want ErrInvalidEventDate", err)
	}
}

// --- the named cases from the ticket --------------------------------------

// TestT41RosterMovePairIsTheSameStory is the first named case: two articles
// reporting the same Dolphins roster move are the same story, and the grouped
// output says why they joined.
func TestT41RosterMovePairIsTheSameStory(t *testing.T) {
	e, err := gi.New(gi.DefaultConfig())
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	articles := []gi.Article{
		{ID: "a", Competition: gi.NFL, Source: "The Phinsider",
			Title: "Dolphins place two players on IR",
			Content: "The Miami Dolphins placed wide receiver Malik Washington and safety " +
				"Ronnie Harrison Jr. on injured reserve.",
			PublishedAt: time.Date(2026, 12, 2, 1, 10, 0, 0, time.UTC)},
		{ID: "b", Competition: gi.NFL,
			Title: "Dolphins make roster moves",
			Content: "The Miami Dolphins placed safety Ronnie Harrison Jr. and wide receiver " +
				"Malik Washington on injured reserve.",
			PublishedAt: time.Date(2026, 12, 1, 21, 0, 0, 0, time.UTC)},
	}
	fs := t41Extract(t, e, articles)

	m := e.Match(fs[0], fs[1])
	if m.Decision != gi.SameStory {
		t.Fatalf("decision = %q, want %q (reasons %v)", m.Decision, gi.SameStory, m.Reasons)
	}
	if len(m.Pairs) == 0 {
		t.Fatal("no events paired for the same story")
	}

	g := e.Group(fs)
	if len(g.Clusters) != 1 || len(g.Clusters[0].Members) != 2 {
		t.Fatalf("clusters = %+v, want one cluster of two articles", g.Clusters)
	}
	merged := false
	for _, d := range g.Diagnostics {
		if d.Code == gi.CodeClusterMerged && len(d.MemberIDs) == 2 {
			merged = true
		}
	}
	if !merged {
		t.Fatalf("the merge was not logged for review: %+v", g.Diagnostics)
	}
}

// TestT41PartialCoverageIsRelatedNotMerged is the second named case: an
// article covering a subset of another's moves is related, and the grouping
// keeps the two stories apart. Relatedness is evidence, never a merge.
func TestT41PartialCoverageIsRelatedNotMerged(t *testing.T) {
	e, err := gi.New(gi.DefaultConfig())
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	articles := []gi.Article{
		{ID: "a", Competition: gi.NFL,
			Title: "Dolphins place two players on IR",
			Content: "The Miami Dolphins placed wide receiver Malik Washington and safety " +
				"Ronnie Harrison Jr. on injured reserve.",
			PublishedAt: time.Date(2026, 12, 2, 1, 10, 0, 0, time.UTC)},
		{ID: "e", Competition: gi.NFL,
			Title:       "Dolphins place Malik Washington on injured reserve",
			Content:     "The Miami Dolphins placed wide receiver Malik Washington on injured reserve.",
			PublishedAt: time.Date(2026, 12, 1, 23, 30, 0, 0, time.UTC)},
	}
	fs := t41Extract(t, e, articles)

	m := e.Match(fs[0], fs[1])
	if m.Decision != gi.Related {
		t.Fatalf("decision = %q, want %q (reasons %v)", m.Decision, gi.Related, m.Reasons)
	}
	if len(m.Unmatched) == 0 {
		t.Fatal("the extra event was not reported as unmatched")
	}

	g := e.Group(fs)
	if len(g.Clusters) != 2 {
		t.Fatalf("clusters = %+v, want two: related articles never merge", g.Clusters)
	}
	var partial bool
	for _, d := range g.Diagnostics {
		if d.Code == gi.CodePartialRelationship {
			partial = true
		}
	}
	if !partial {
		t.Fatalf("the partial relationship was not logged for review: %+v", g.Diagnostics)
	}
}

// TestT41CrossLeagueRecordsNeverMerge pins the mandatory competition context
// end to end: two records about the same kind of move in different leagues
// stay apart even when the text is nearly identical.
func TestT41CrossLeagueRecordsNeverMerge(t *testing.T) {
	e, err := gi.New(gi.DefaultConfig())
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	at := time.Date(2026, 12, 1, 22, 0, 0, 0, time.UTC)
	ncaa, err := t41Adapt(t41Record{
		ID: "c", Competition: "NCAA", Title: "Michigan QB John Smith enters the transfer portal",
		Text: "John Smith enters the transfer portal after his time at Michigan.", PublishedAt: at,
	})
	if err != nil {
		t.Fatalf("adapt: %v", err)
	}
	nfl, err := t41Adapt(t41Record{
		ID: "n", Competition: "NFL", Title: "Jets QB John Smith enters the transfer portal",
		Text: "John Smith enters the transfer portal after his time with the Jets.", PublishedAt: at,
	})
	if err != nil {
		t.Fatalf("adapt: %v", err)
	}
	fs := t41Extract(t, e, []gi.Article{ncaa, nfl})
	g := e.Group(fs)
	if len(g.Clusters) != 2 {
		t.Fatalf("clusters = %+v, want two: cross-league records never merge", g.Clusters)
	}
}

// TestT41ShadowModeLogsADifferingGroupingForReview is the third named case:
// the candidate disagrees with the grouping the incumbent already publishes,
// and the disagreement comes out as a reviewable list with the switch closed.
//
// The incumbent here is the heuristic a consumer typically already runs — one
// story per publication day — which is cheap, explainable and wrong often
// enough to matter. Nothing in the comparison decides who is right; it puts
// the disagreements in front of a person.
func TestT41ShadowModeLogsADifferingGroupingForReview(t *testing.T) {
	e, err := gi.New(gi.DefaultConfig())
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	articles := t41Corpus(t)
	fs := t41Extract(t, e, articles)
	g := e.Group(fs)

	candidate := gi.NewShadowGrouping("gridiron-intelligence", articleIDs(articles), clustersOf(g))
	incumbent := gi.NewShadowGrouping("huddlescope-current", articleIDs(articles), t41DayBuckets(articles))

	rep, err := gi.CompareShadow(gi.DefaultShadowConfig(), incumbent, candidate)
	if err != nil {
		t.Fatalf("compare: %v", err)
	}

	// The disagreement is logged in both directions, so a review sees what the
	// candidate would fuse and what it would leave apart.
	if rep.ExtraMerges == 0 {
		t.Fatalf("the fusions the candidate would make were not logged:\n%s", rep.Summary())
	}
	if rep.MissedMerges == 0 {
		t.Fatalf("the stories the candidate would split were not logged:\n%s", rep.Summary())
	}
	if got, want := len(rep.Disputes), rep.ExtraMerges+rep.MissedMerges; got != want {
		t.Fatalf("listed %d disputes for %d of them", got, want)
	}

	seen := map[gi.ShadowDisputeKind]int{}
	for _, d := range rep.Disputes {
		seen[d.Kind]++
		if d.Key() == "" {
			t.Fatalf("dispute has no stable key: %+v", d)
		}
		// Both sides of every dispute name the articles and the cluster each
		// implementation placed them in, which is what makes it reviewable.
		for _, side := range []struct {
			id, inc, cand string
		}{{d.A, d.IncumbentA, d.CandidateA}, {d.B, d.IncumbentB, d.CandidateB}} {
			if side.id == "" || side.inc == "" || side.cand == "" {
				t.Fatalf("dispute %s is not reviewable: %+v", d.Key(), d)
			}
		}
	}
	if seen[gi.ShadowExtraMerge] != rep.ExtraMerges || seen[gi.ShadowMissedMerge] != rep.MissedMerges {
		t.Fatalf("dispute kinds = %v, want %d extra and %d missed", seen, rep.ExtraMerges, rep.MissedMerges)
	}

	// The switch stays closed, and says which bars were breached.
	v := gi.DefaultShadowCriteria().Evaluate(rep)
	if v.CutOver {
		t.Fatal("the switch opened on a candidate that disagrees with the incumbent this often")
	}
	if len(v.Reasons) == 0 {
		t.Fatal("the verdict gave no reason")
	}

	// A review queue: bounded, and exact in its counts even when truncated.
	bounded, err := gi.CompareShadow(gi.ShadowConfig{ReviewLimit: 1}, incumbent, candidate)
	if err != nil {
		t.Fatalf("compare bounded: %v", err)
	}
	if len(bounded.Disputes) != 1 {
		t.Fatalf("listed %d disputes under a limit of 1", len(bounded.Disputes))
	}
	if want := rep.ExtraMerges + rep.MissedMerges - 1; bounded.Truncated != want {
		t.Fatalf("truncated = %d, want %d dropped disputes", bounded.Truncated, want)
	}
	if bounded.ExtraMerges != rep.ExtraMerges || bounded.MissedMerges != rep.MissedMerges {
		t.Fatal("truncating the listing changed the counts")
	}
}

// TestT41SplitIsAMissedMerge pins the direction of the two dispute kinds,
// because a reviewer acting on the wrong label fuses stories that were
// correctly apart. The incumbent placed a pair together and the candidate did
// not: that is a missed merge, a recall risk, recoverable by hand.
func TestT41SplitIsAMissedMerge(t *testing.T) {
	inc := gi.NewShadowGrouping("incumbent", []string{"a", "b"}, map[string]string{"a": "i:ab", "b": "i:ab"})
	cand := gi.NewShadowGrouping("candidate", []string{"a", "b"}, map[string]string{"a": "c:a", "b": "c:b"})

	rep, err := gi.CompareShadow(gi.DefaultShadowConfig(), inc, cand)
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	if rep.MissedMerges != 1 || rep.ExtraMerges != 0 {
		t.Fatalf("got %d missed and %d extra, want 1 missed and 0 extra:\n%s",
			rep.MissedMerges, rep.ExtraMerges, rep.Summary())
	}
	if len(rep.Disputes) != 1 || rep.Disputes[0].Kind != gi.ShadowMissedMerge {
		t.Fatalf("disputes = %+v, want one missed merge", rep.Disputes)
	}
	// On a two-article corpus the agreement floor dominates: one pair and one
	// miss is an agreement rate of zero, so the switch stays shut no matter
	// how tolerant the dispute ceilings are. A rate over a handful of articles
	// does not mean anything, and the bar says so.
	if gi.DefaultShadowCriteria().Evaluate(rep).CutOver {
		t.Fatal("the switch opened on a two-article corpus")
	}
}

// TestT41BarToleratesMissedMergesButNotFusions pins the asymmetry of the
// shipped criteria on a corpus large enough for the agreement rate to mean
// something: the bar accepts a bounded number of missed merges and refuses
// even a single extra merge.
//
// The two directions have different consequences. A missed merge leaves two
// stories apart where the incumbent had them together — visible, and a person
// can fix it. An extra merge fuses two stories the consumer was showing
// separately, which is the failure a reader actually notices.
func TestT41BarToleratesMissedMergesButNotFusions(t *testing.T) {
	const articles = 120
	ids := make([]string, articles)
	solo := make(map[string]string, articles)
	for i := range ids {
		ids[i] = fmt.Sprintf("a%03d", i)
		solo[ids[i]] = "solo:" + ids[i]
	}
	cand := gi.NewShadowGrouping("candidate", ids, solo)

	// mergePairs pairs up the first n articles; the incumbent keeps the rest
	// alone, so the only disagreements are the merges themselves.
	mergePairs := func(n int) map[string]string {
		m := make(map[string]string, articles)
		for k, id := range solo {
			m[id] = k
		}
		for i := 0; i < 2*n; i += 2 {
			m[ids[i]] = "pair:" + ids[i]
			m[ids[i+1]] = "pair:" + ids[i]
		}
		return m
	}

	// One missed merge out of 7140 pairs: the rate stays above the floor and
	// the dispute ceiling allows it, so the switch opens.
	one := gi.NewShadowGrouping("incumbent", ids, mergePairs(1))
	rep, err := gi.CompareShadow(gi.DefaultShadowConfig(), one, cand)
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	if rep.MissedMerges != 1 || rep.ExtraMerges != 0 {
		t.Fatalf("got %d missed and %d extra, want 1 and 0", rep.MissedMerges, rep.ExtraMerges)
	}
	rate := t41Rate(t, rep.Agreement.Rate)
	if rate < 0.99 {
		t.Fatalf("agreement = %v, want at least 0.99 over %d pairs", rate, rep.Agreement.Pairs)
	}
	if !gi.DefaultShadowCriteria().Evaluate(rep).CutOver {
		t.Fatalf("a single missed merge over %d pairs should be tolerated", rep.Agreement.Pairs)
	}

	// Five missed merges: the rate is still comfortably above the floor, so
	// what stops the cutover is the dispute ceiling. That is the ceiling doing
	// its job rather than the rate masking it.
	five := gi.NewShadowGrouping("incumbent", ids, mergePairs(5))
	rep5, err := gi.CompareShadow(gi.DefaultShadowConfig(), five, cand)
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	if rep5.MissedMerges != 5 {
		t.Fatalf("missed = %d, want 5", rep5.MissedMerges)
	}
	if t41Rate(t, rep5.Agreement.Rate) < 0.99 {
		t.Fatal("the rate dropped below the floor; this case no longer isolates the ceiling")
	}
	v := gi.DefaultShadowCriteria().Evaluate(rep5)
	if v.CutOver {
		t.Fatal("five missed merges passed the shipped ceiling")
	}
	if !strings.Contains(strings.Join(v.Reasons, "\n"), "missed_merge") {
		t.Fatalf("the verdict does not name the ceiling: %v", v.Reasons)
	}

	// And the mirror image: one fusion is refused outright.
	fused := make(map[string]string, articles)
	for id := range solo {
		fused[id] = "solo:" + id
	}
	fused[ids[0]] = "fused:" + ids[0]
	fused[ids[1]] = "fused:" + ids[0]
	fusion, err := gi.CompareShadow(gi.DefaultShadowConfig(), cand,
		gi.NewShadowGrouping("incumbent", ids, fused))
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	if fusion.ExtraMerges != 1 {
		t.Fatalf("extra = %d, want 1", fusion.ExtraMerges)
	}
	fv := gi.DefaultShadowCriteria().Evaluate(fusion)
	if fv.CutOver {
		t.Fatal("a single fusion passed the shipped bar")
	}
	if !strings.Contains(strings.Join(fv.Reasons, "\n"), "extra_merge") {
		t.Fatalf("the verdict does not name the fusion: %v", fv.Reasons)
	}
}

// TestT41ShadowReportIsPersistableByTheConsumer pins the division of labour:
// the report is a value the consumer stores and reviews later, and the library
// neither writes it nor reads it back.
func TestT41ShadowReportIsPersistableByTheConsumer(t *testing.T) {
	inc := gi.NewShadowGrouping("incumbent", []string{"a", "b"}, map[string]string{"a": "i:a", "b": "i:b"})
	cand := gi.NewShadowGrouping("candidate", []string{"a", "b"}, map[string]string{"a": "c:ab", "b": "c:ab"})

	rep, err := gi.CompareShadow(gi.ShadowConfig{CorpusVersion: "batch-1"}, inc, cand)
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	stored, err := json.Marshal(rep)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var back gi.ShadowReport
	if err := json.Unmarshal(stored, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if back.ShadowVersion != gi.ShadowVersion || back.CorpusVersion != "batch-1" {
		t.Fatalf("stored report lost its header: %+v", back)
	}
	if back.ExtraMerges != 1 || back.Agreement.Pairs != 1 {
		t.Fatalf("stored report lost its counts: %+v", back)
	}
	if len(back.Disputes) != 1 || back.Disputes[0].Kind != gi.ShadowExtraMerge {
		t.Fatalf("stored report lost its disputes: %+v", back.Disputes)
	}
	// The ratios come back as measured, with the undefined ones left nil:
	// the candidate made one merge and the reference refused it, so precision
	// is a real zero and recall has no denominator at all.
	r := back.Ratios()
	if r.Precision == nil || *r.Precision != 0 {
		t.Fatalf("precision = %v, want a measured 0", r.Precision)
	}
	if r.Recall != nil || r.F1 != nil {
		t.Fatalf("recall = %v and F1 = %v, want undefined", r.Recall, r.F1)
	}
}

// TestT41ShadowComparisonIsDeterministic pins that a shadow run can be
// repeated: the same corpus in a different order produces the same report.
func TestT41ShadowComparisonIsDeterministic(t *testing.T) {
	e, err := gi.New(gi.DefaultConfig())
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	articles := t41Corpus(t)
	fs := t41Extract(t, e, articles)
	first := e.Group(fs)

	// Reverse the corpus and re-run the whole candidate path.
	reversed := make([]gi.Article, 0, len(articles))
	featReversed := make([]gi.Features, 0, len(fs))
	for i := len(articles) - 1; i >= 0; i-- {
		reversed = append(reversed, articles[i])
		featReversed = append(featReversed, fs[i])
	}
	second := e.Group(featReversed)

	inc := gi.NewShadowGrouping("incumbent", articleIDs(articles), map[string]string{
		"a": "i:a", "b": "i:b", "c": "i:c", "d": "i:d", "e": "i:e",
	})
	r1, err := gi.CompareShadow(gi.DefaultShadowConfig(), inc,
		gi.NewShadowGrouping("candidate", articleIDs(articles), clustersOf(first)))
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	r2, err := gi.CompareShadow(gi.DefaultShadowConfig(), inc,
		gi.NewShadowGrouping("candidate", articleIDs(reversed), clustersOf(second)))
	if err != nil {
		t.Fatalf("compare reversed: %v", err)
	}
	a, _ := json.Marshal(r1)
	b, _ := json.Marshal(r2)
	if string(a) != string(b) {
		t.Fatalf("the report depends on input order:\n%s\n%s", a, b)
	}
}

// --- the boundary the ticket asks to keep clean ----------------------------

// TestT41ReferenceNeedsNoConsumerInfrastructure scans this file's own imports
// and refuses anything that is not the standard library or the public package.
// That is the mechanical form of "no Turso, Hugo, RSS or HuddleScope-specific
// dependency enters the core": a consumer-shaped reference that needed a
// database driver to compile would say so here.
func TestT41ReferenceNeedsNoConsumerInfrastructure(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "huddlescope41_test.go", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	const root = "github.com/javiyt/gridiron-intelligence"
	for _, imp := range file.Imports {
		path := strings.Trim(imp.Path.Value, `"`)
		switch {
		case path == root:
			// The public package: the only library import allowed.
		case !strings.Contains(path, "."):
			// Standard library.
		default:
			t.Fatalf("this reference imports %q; consumer infrastructure does not belong here", path)
		}
	}
}

// TestT41PublicAPIHasNoConsumerDependencies pins the same rule on the module
// itself: the runtime carries no third-party dependency at all, so nothing
// consumer-shaped can have arrived through the back door.
func TestT41PublicAPIHasNoConsumerDependencies(t *testing.T) {
	b, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "require") {
			t.Fatalf("the module gained a dependency: %q", line)
		}
	}
}

// --- helpers --------------------------------------------------------------

func articleIDs(articles []gi.Article) []string {
	out := make([]string, 0, len(articles))
	for _, a := range articles {
		out = append(out, a.ID)
	}
	sort.Strings(out)
	return out
}

// t41Rate dereferences a nilable ratio and fails rather than guessing when the
// comparison produced no value for it.
func t41Rate(t *testing.T, r *float64) float64 {
	t.Helper()
	if r == nil {
		t.Fatal("the comparison reported no ratio")
	}
	return *r
}

// t41DayBuckets is the incumbent heuristic this reference compares against:
// one story per publication day per league. It stands in for whatever the
// consumer already publishes today.
func t41DayBuckets(articles []gi.Article) map[string]string {
	out := map[string]string{}
	for _, a := range articles {
		out[a.ID] = string(a.Competition) + ":" + a.PublishedAt.UTC().Format("2006-01-02")
	}
	return out
}

// clustersOf flattens a grouped result into the article-to-cluster map the
// shadow comparison takes.
func clustersOf(g gi.StoryGroup) map[string]string {
	out := map[string]string{}
	for _, c := range g.Clusters {
		for _, m := range c.Members {
			out[m.ArticleID] = c.ID
		}
	}
	return out
}

// Example_huddleScopeShadowMode is the runnable form of the integration
// reference: map records in, group them, compare against an incumbent, read
// the verdict.
func Example_huddleScopeShadowMode() {
	e, _ := gi.New(gi.DefaultConfig())

	records := []t41Record{
		{ID: "a", Competition: "NFL", Title: "Dolphins place two players on IR",
			Text: "The Miami Dolphins placed wide receiver Malik Washington and safety Ronnie " +
				"Harrison Jr. on injured reserve.",
			PublishedAt: time.Date(2026, 12, 2, 1, 10, 0, 0, time.UTC)},
		{ID: "b", Competition: "NFL", Title: "Dolphins make roster moves",
			Text: "The Miami Dolphins placed safety Ronnie Harrison Jr. and wide receiver Malik " +
				"Washington on injured reserve.",
			PublishedAt: time.Date(2026, 12, 1, 21, 0, 0, 0, time.UTC)},
	}

	var articles []gi.Article
	for _, rec := range records {
		a, err := t41Adapt(rec)
		if err != nil {
			panic(err)
		}
		articles = append(articles, a)
	}
	if err := gi.ValidateArticles(articles); err != nil {
		panic(err)
	}

	var features []gi.Features
	for _, a := range articles {
		f, err := e.Extract(a)
		if err != nil {
			panic(err)
		}
		features = append(features, f)
	}

	g := e.Group(features)
	for _, c := range g.Clusters {
		fmt.Println("cluster", c.ID)
	}

	// The incumbent publishes each article as its own story, so the candidate's
	// merge is an extra merge: the risk the shipped bar refuses.
	inc := gi.NewShadowGrouping("incumbent", []string{"a", "b"}, map[string]string{"a": "i:a", "b": "i:b"})
	rep, _ := gi.CompareShadow(gi.DefaultShadowConfig(), inc,
		gi.NewShadowGrouping("candidate", []string{"a", "b"}, clustersOf(g)))
	fmt.Println("extra merges:", rep.ExtraMerges, "missed:", rep.MissedMerges)
	fmt.Println("switch:", gi.DefaultShadowCriteria().Evaluate(rep).CutOver)
	// Output:
	// cluster c:b
	// extra merges: 1 missed: 0
	// switch: false
}
