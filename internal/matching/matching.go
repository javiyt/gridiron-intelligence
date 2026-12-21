// Package matching implements pairwise story matching, complete-link
// clustering and consumer-pool candidate retrieval (ARCHITECTURE.md,
// boundaries B5-B7). Matching is structured-first: lexical similarity can
// never override or create a match when structured events disagree.
package matching

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"net/url"
	"sort"
	"strings"

	"github.com/javiyt/gridiron-intelligence/internal/diagnostics"
	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/normalization"
)

// FingerprintVersion identifies the versioned SHA-256 event fingerprint
// scheme (ARCHITECTURE.md B5, "Fingerprint migration policy"). It is the
// first element of the hashed preimage, "gpfp:<version>|<event key>": the
// "gpfp:" prefix keeps versioned digests distinguishable from any bare-key
// digest. The identity schema it versions is the ordered set of EventKey
// components plus the strict-fingerprint guards in Fingerprint; a change to
// the event key composition, field order, separator or guards must land in
// a new version, never by mutating a live version's output. Fingerprints
// from different versions never compare equal by construction.
const FingerprintVersion = "1"

// Fingerprint returns a strict event ID only when the actual event date is
// known and verified: an asserted, primary event whose resolved date is
// day-precise, verified and not retrospective (ticket #23). A guessed,
// week- or season-scoped or historical date must never produce a strict
// identity. The fingerprint is SHA-256 over the versioned preimage
// "gpfp:" + FingerprintVersion + "|" + EventKey (ARCHITECTURE.md B5); it is
// content-derived and never stored.
func Fingerprint(v domain.Event) (string, bool) {
	if v.Date == nil || v.Date.Precision != domain.DatePrecisionDay || v.Date.Uncertainty != domain.DateUncertaintyVerified || v.Date.Retrospective {
		return "", false
	}
	if v.EventDate == "" || v.Status != domain.Asserted || !v.Primary {
		return "", false
	}
	if v.Kind == "person" && v.Person == nil {
		return "", false
	}
	if v.Team == "" && v.Kind != "league" && v.Action != "draft_declared" {
		return "", false
	}
	h := sha256.Sum256([]byte("gpfp:" + FingerprintVersion + "|" + domain.EventKey(v)))
	return hex.EncodeToString(h[:]), true
}

// Conflict tags are the explicit hard-conflict rules of ticket #26: two
// events are incompatible for pairing when any rule fires, and textual
// similarity can never override or create a match across a conflict. Tags
// are emitted in this fixed rule order (the order of the add calls in
// conflicts), which makes reported reasons deterministic.
func conflicts(cfg domain.Config, a, b domain.Event) []string {
	var tags []string
	seen := map[string]bool{}
	add := func(cond bool, tag string) {
		if cond && !seen[tag] {
			seen[tag] = true
			tags = append(tags, tag)
		}
	}
	add(!a.Primary || !b.Primary, "not_primary")
	// Asymmetric confirmation only (ticket #103): the conflict is one side
	// asserting the event while the other grades it differently (rumored,
	// planned, denied, ...) — that is the #26 "different statuses" conflict
	// (asserted vs rumored). Two events that grade the event the same way
	// agree rather than conflict: two reports that both plan the same upcoming
	// signing or preview are the same story, so symmetry is not a conflict.
	add(a.Status != b.Status && (a.Status == domain.Asserted || b.Status == domain.Asserted), "status")
	add(a.Action != b.Action, "action")
	add(a.Competition != b.Competition, "competition")
	add(a.ArticleCompetition != b.ArticleCompetition && (!a.CrossLeague || !b.CrossLeague), "article_competition")
	add(a.Team != b.Team, "team")
	add(a.Opponent != b.Opponent, "opponent")
	add(a.Kind != b.Kind, "kind")
	// Origin: both sides present and disagreeing (one-sided origin never
	// conflicts; the field is optional context, ARCHITECTURE.md B5).
	add(a.Origin != "" && b.Origin != "" && a.Origin != b.Origin, "origin")
	// Cross-league perspective pairs (articles from different competitions)
	// require consistent explicit origin/destination evidence (ticket #28):
	// when either side records an origin, both must record it and they must
	// agree, so a one-sided endpoint is missing evidence and conflicts.
	// Both-empty stays compatible: the rule-level CrossLeague flag is the
	// explicit-support gate (article_competition below).
	add(a.ArticleCompetition != b.ArticleCompetition && ((a.Origin != "") != (b.Origin != "")), "origin_missing")
	add((a.Person == nil) != (b.Person == nil), "person")
	add(a.Person != nil && b.Person != nil && a.Person.Key != b.Person.Key, "person")
	add(a.EventDate != "" && b.EventDate != "" && a.EventDate != b.EventDate, "event_date")
	// One-sided day precision never auto-matches (ticket #23): an
	// undated (or week/season-scoped) event cannot be placed against a
	// dated one; the publication window must not stand in for a missing
	// event date.
	add((a.EventDate != "") != (b.EventDate != ""), "event_date_missing")
	// Family-specific identity attributes (ticket #21) are hard identity
	// conflicts when both sides carry the attribute and disagree: the same
	// two opponents in different seasons, or a draft pick with and without
	// round/pick identity, are distinct events. Missing attributes never
	// fabricate a conflict (both-present rule, like Origin).
	add(a.Season != "" && b.Season != "" && a.Season != b.Season, "identity")
	add(a.GameID != "" && b.GameID != "" && a.GameID != b.GameID, "identity")
	add(a.DraftYear != "" && b.DraftYear != "" && a.DraftYear != b.DraftYear, "identity")
	add(a.DraftRound != 0 && b.DraftRound != 0 && a.DraftRound != b.DraftRound, "identity")
	add(a.DraftPick != 0 && b.DraftPick != 0 && a.DraftPick != b.DraftPick, "identity")
	add(a.Award != "" && b.Award != "" && a.Award != b.Award, "identity")
	add(a.Sanction != "" && b.Sanction != "" && a.Sanction != b.Sanction, "identity")
	add(a.RuleID != "" && b.RuleID != "" && a.RuleID != b.RuleID, "identity")
	// Legacy short-circuit, preserved verbatim: two events whose verified
	// event dates are both present and equal are placeable against each
	// other even for the otherwise-never-auto-matching team-pair/league/team
	// kinds (games are distinguished by their verified date), and the
	// publication window does not apply to them: a known event date always
	// takes precedence over publication time (ticket #23/#28). Known
	// conflicting dates (the event_date rule above) override proximity.
	if a.EventDate != "" && b.EventDate != "" && a.EventDate == b.EventDate {
		return tags
	}
	add(a.Kind == "team_pair" || a.Kind == "league" || a.Kind == "team", "kind_excluded")
	// Publication time window: per event family when configured,
	// otherwise the global default (ticket #28). Both boundaries are
	// inclusive: a separation of exactly the window passes.
	add(math.Abs(a.PublishedAt.Sub(b.PublishedAt).Hours()) > float64(cfg.WindowHoursFor(a.Kind)), "time_window")
	return tags
}

// compatible reports whether two events pass every hard-conflict rule.
func compatible(cfg domain.Config, a, b domain.Event) bool {
	return len(conflicts(cfg, a, b)) == 0
}

// pairEvents computes the one-to-one pairing of the primary events of two
// feature sets (ticket #26). It maximizes the number of pairs (maximum
// cardinality bipartite matching over the compatible edges, Kuhn
// augmenting-path search) and then applies the documented tie-break order:
// left events are processed in slice order and each augmentation explores
// right events in ascending index order, so the result is deterministic
// for fixed inputs and never depends on map iteration. Reassignment is
// allowed: pairing may move an earlier left event to free a better pair.
// ai/bi are the indices (into the Events slices) of the primary events.
func pairEvents(cfg domain.Config, a, b []domain.Event, ai, bi []int) []domain.EventPair {
	matchOf := map[int]int{} // right event index -> left event index
	var augment func(x int, seen map[int]bool) bool
	augment = func(x int, seen map[int]bool) bool {
		for z := range bi {
			if seen[bi[z]] || !compatible(cfg, a[ai[x]], b[bi[z]]) {
				continue
			}
			seen[bi[z]] = true
			if owner, taken := matchOf[bi[z]]; !taken || augment(owner, seen) {
				matchOf[bi[z]] = ai[x]
				return true
			}
		}
		return false
	}
	for x := range ai {
		augment(x, map[int]bool{})
	}
	byLeft := map[int]int{}
	for right, left := range matchOf {
		byLeft[left] = right
	}
	var pairs []domain.EventPair
	for _, i := range ai {
		if j, ok := byLeft[i]; ok {
			pairs = append(pairs, domain.EventPair{A: i, B: j, Reason: "compatible asserted event, participants and time"})
		}
	}
	return pairs
}

// canonicalURL drops fragments and utm_* parameters for duplicate detection.
// A query that is empty after tracking removal must also drop the bare "?"
// that url.Parse records in ForceQuery: otherwise "…/a?" canonicalizes to
// "…/a?" while "…/a?utm_source=x" canonicalizes to "…/a", and two articles
// differing only by a tracking parameter would never be seen as duplicates
// (found by the ticket #35 fuzz target).
func canonicalURL(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return ""
	}
	u.Fragment = ""
	q := u.Query()
	for k := range q {
		if strings.HasPrefix(strings.ToLower(k), "utm_") {
			q.Del(k)
		}
	}
	u.RawQuery = q.Encode()
	u.ForceQuery = false
	u.Host = strings.ToLower(u.Host)
	return u.String()
}

// grams is the stop-worded uni/bi/trigram token set of an article, shared
// with the TF-IDF retrieval layer through internal/normalization
// (ticket #27; the tokenization contract lives there).
func grams(a domain.Article) map[string]bool {
	return normalization.TextGrams(a.Title + " " + a.Description + " " + a.Content)
}

// similarity is cosine similarity of binary uni/bi/trigram sets: a
// review-candidate signal only, never a merge signal.
func similarity(a, b domain.Article) float64 {
	x, y := grams(a), grams(b)
	if len(x) == 0 || len(y) == 0 {
		return 0
	}
	n := 0
	for k := range x {
		if y[k] {
			n++
		}
	}
	return float64(n) / math.Sqrt(float64(len(x))*float64(len(y)))
}

func primary(v []domain.Event) []int {
	var p []int
	for i, x := range v {
		if x.Primary {
			p = append(p, i)
		}
	}
	return p
}

// Match decides the relationship between two articles' features:
// duplicate, same_story, related, candidate or separate.
func Match(cfg domain.Config, a, b domain.Features) domain.Match {
	m := match(cfg, a, b)
	noteMatchDiagnostics(&m, a, b, cfg.Limits.Resolve().MaxDiagnostics)
	return m
}

// match is the decision algorithm; Match adds the coded diagnostics.
func match(cfg domain.Config, a, b domain.Features) domain.Match {
	m := domain.Match{Decision: domain.Separate, TextSimilarity: similarity(a.Article, b.Article)}
	u, v := canonicalURL(a.Article.URL), canonicalURL(b.Article.URL)
	if u != "" && u == v {
		m.Decision = domain.Duplicate
		m.Reasons = []string{"same canonical URL"}
		return m
	}
	if a.Article.Competition == b.Article.Competition && a.Article.Content != "" && normalization.Norm(a.Article.Content) == normalization.Norm(b.Article.Content) && normalization.Norm(a.Article.Title) == normalization.Norm(b.Article.Title) {
		m.Decision = domain.Duplicate
		m.Reasons = []string{"identical normalized title and body"}
		return m
	}
	ai, bi := primary(a.Events), primary(b.Events)
	m.Pairs = pairEvents(cfg, a.Events, b.Events, ai, bi)
	m.Unmatched = unmatched(cfg, a, b, ai, bi, m.Pairs)
	n := len(m.Pairs)
	if n > 0 {
		m.Overlap = float64(n) / float64(min(len(ai), len(bi)))
		m.Jaccard = float64(n) / float64(len(ai)+len(bi)-n)
		if n == len(ai) && n == len(bi) {
			m.Decision = domain.SameStory
			m.Reasons = []string{"all primary events match"}
		} else {
			m.Decision = domain.Related
			m.Reasons = []string{"shared event; distinct or additional primary events prevent story merge"}
		}
		return m
	}
	if len(ai) > 0 && len(bi) > 0 {
		m.Reasons = []string{"structured events do not match; text cannot override"}
		return m
	}
	if a.Article.Competition == b.Article.Competition && math.Abs(a.Article.PublishedAt.Sub(b.Article.PublishedAt).Hours()) <= float64(cfg.WindowHours) && m.TextSimilarity >= cfg.TextThreshold {
		m.Decision = domain.Candidate
		m.Reasons = []string{"text similarity only; review candidate, never auto-merge"}
		return m
	}
	m.Reasons = []string{"insufficient evidence"}
	return m
}

// noteMatchDiagnostics records the coded form of the reasons Match already
// computed (ticket #37). It is derived from the decision, never from the
// article text: a conflict names the rule that fired and the event index it
// fired against, and a candidate rejection names the window. Diagnostics are
// evidence for review; they never change a decision.
func noteMatchDiagnostics(m *domain.Match, a, b domain.Features, limit int) {
	// Nothing was refused, so there is nothing to report. Match is called in
	// quadratic loops by grouping, so this early return keeps the common
	// same-story path free of diagnostic allocation.
	if len(m.Unmatched) == 0 {
		return
	}
	set := diagnostics.NewSet(limit)
	for _, u := range m.Unmatched {
		articleID := b.Article.ID
		if u.Article == "a" {
			articleID = a.Article.ID
		}
		for _, tag := range u.Reasons {
			d := diagnostics.Diagnostic{
				Code:       diagnostics.CodeEventConflict,
				Severity:   diagnostics.SeverityWarning,
				Message:    "hard conflict prevented this event from pairing",
				ArticleID:  articleID,
				Tag:        tag,
				EventIndex: u.Index,
				Start:      -1,
				End:        -1,
			}
			switch tag {
			case "no_candidate_events":
				d.Code = diagnostics.CodeNoCandidateEvents
				d.Severity = diagnostics.SeverityInfo
				d.Message = "the other article has no events to pair against"
			case "time_window":
				// Candidate filtering: the events may describe the same thing,
				// but they were published too far apart in time.
				d.Code = diagnostics.CodeCandidateWindowRejected
				d.Message = "events are outside the configured publication window; they stay review candidates"
			}
			set.Add(d)
		}
	}
	m.Diagnostics = set.Items()
}

// unmatched reports every primary event without a one-to-one counterpart,
// with the order-deduplicated union of the hard-conflict tags found
// against every event on the other side (ticket #26).
func unmatched(cfg domain.Config, a, b domain.Features, ai, bi []int, pairs []domain.EventPair) []domain.UnmatchedEvent {
	matched := map[int]bool{}
	for _, p := range pairs {
		matched[p.A] = true
		matched[p.B] = true
	}
	var out []domain.UnmatchedEvent
	collect := func(article string, side []domain.Event, idx []int, other []domain.Event, self int) {
		if matched[self] {
			return
		}
		u := domain.UnmatchedEvent{Article: article, Index: self, Reasons: []string{"no_candidate_events"}}
		if len(other) > 0 {
			var tags []string
			seen := map[string]bool{}
			for _, o := range other {
				for _, t := range conflicts(cfg, side[self], o) {
					if !seen[t] {
						seen[t] = true
						tags = append(tags, t)
					}
				}
			}
			u.Reasons = tags
		}
		out = append(out, u)
	}
	for _, i := range ai {
		collect("a", a.Events, ai, b.Events, i)
	}
	for _, j := range bi {
		collect("b", b.Events, bi, a.Events, j)
	}
	return out
}

// Cluster uses complete-link matching: every pair must be compatible.
// Related articles are not merged. Sorted by time and ID so results do not
// depend on input ordering. Intended for bounded batches.
func Cluster(cfg domain.Config, features []domain.Features) [][]domain.Features {
	clusters, _ := cluster(nil, cfg, features)
	return clusters
}

// ClusterContext is Cluster with cooperative cancellation (ticket #36): the
// context is inspected once per article and a cancelled scan returns ctx.Err()
// instead of a partial clustering.
func ClusterContext(ctx context.Context, cfg domain.Config, features []domain.Features) ([][]domain.Features, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	clusters, cancelled := cluster(stopFunc(ctx), cfg, features)
	if cancelled {
		return nil, ctx.Err()
	}
	return clusters, nil
}

// cluster is the shared implementation; a nil stop never cancels.
func cluster(stop func() bool, cfg domain.Config, features []domain.Features) ([][]domain.Features, bool) {
	v := append([]domain.Features(nil), features...)
	sortFeatures(v)
	var clusters [][]domain.Features
	for _, f := range v {
		if stop != nil && stop() {
			return nil, true
		}
		added := false
		for i, c := range clusters {
			ok := true
			for _, member := range c {
				d := match(cfg, member, f).Decision
				if d != domain.SameStory && d != domain.Duplicate {
					ok = false
					break
				}
			}
			if ok {
				clusters[i] = append(clusters[i], f)
				added = true
				break
			}
		}
		if !added {
			clusters = append(clusters, []domain.Features{f})
		}
	}
	return clusters, false
}

// sortFeatures is the canonical batch order shared by Cluster and Group
// (ticket #29): (PublishedAt, id, url, title), a total order for distinct
// articles that makes every downstream output a function of the input
// set, never of the input order.
func sortFeatures(v []domain.Features) {
	sort.SliceStable(v, func(i, j int) bool {
		a, b := v[i].Article, v[j].Article
		if !a.PublishedAt.Equal(b.PublishedAt) {
			return a.PublishedAt.Before(b.PublishedAt)
		}
		if a.ID != b.ID {
			return a.ID < b.ID
		}
		if a.URL != b.URL {
			return a.URL < b.URL
		}
		return a.Title < b.Title
	})
}

// Candidates restricts matching to recent same-league articles and explicit
// cross-league events inside a consumer-supplied feature pool. No
// persistent index is implemented; use bounded batches.
func Candidates(cfg domain.Config, f domain.Features, pool []domain.Features) []domain.Features {
	out, _ := candidates(nil, cfg, f, pool)
	return out
}

// CandidatesContext is Candidates with cooperative cancellation (ticket #36):
// the context is inspected once per pool entry and a cancelled scan returns
// ctx.Err() instead of a partial candidate set.
func CandidatesContext(ctx context.Context, cfg domain.Config, f domain.Features, pool []domain.Features) ([]domain.Features, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out, cancelled := candidates(stopFunc(ctx), cfg, f, pool)
	if cancelled {
		return nil, ctx.Err()
	}
	return out, nil
}

// candidates is the shared implementation; a nil stop never cancels.
func candidates(stop func() bool, cfg domain.Config, f domain.Features, pool []domain.Features) ([]domain.Features, bool) {
	var out []domain.Features
	for _, x := range pool {
		if stop != nil && stop() {
			return nil, true
		}
		if f.Article.ID != "" && f.Article.ID == x.Article.ID {
			continue
		}
		if f.Article.Competition == x.Article.Competition && math.Abs(f.Article.PublishedAt.Sub(x.Article.PublishedAt).Hours()) <= float64(cfg.WindowHours) {
			out = append(out, x)
			continue
		}
		found := false
		for _, a := range f.Events {
			for _, b := range x.Events {
				if compatible(cfg, a, b) {
					found = true
					break
				}
			}
			if found {
				break
			}
		}
		if found {
			out = append(out, x)
		}
	}
	return out, false
}
