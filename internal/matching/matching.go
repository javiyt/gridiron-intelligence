// Package matching implements pairwise story matching, complete-link
// clustering and consumer-pool candidate retrieval (ARCHITECTURE.md,
// boundaries B5-B7). Matching is structured-first: lexical similarity can
// never override or create a match when structured events disagree.
package matching

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"net/url"
	"sort"
	"strings"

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

func compatible(cfg domain.Config, a, b domain.Event) bool {
	if !a.Primary || !b.Primary || a.Status != domain.Asserted || b.Status != domain.Asserted || a.Action != b.Action || a.Competition != b.Competition || a.Team != b.Team || a.Opponent != b.Opponent || a.Kind != b.Kind {
		return false
	}
	if a.ArticleCompetition != b.ArticleCompetition && (!a.CrossLeague || !b.CrossLeague) {
		return false
	}
	if a.Origin != "" && b.Origin != "" && a.Origin != b.Origin {
		return false
	}
	if (a.Person == nil) != (b.Person == nil) {
		return false
	}
	if a.Person != nil && a.Person.Key != b.Person.Key {
		return false
	}
	if a.EventDate != "" && b.EventDate != "" {
		return a.EventDate == b.EventDate
	} // Games need verified date to distinguish repeated opponents.
	// One-sided day precision never auto-matches (ticket #23): an
	// undated (or week/season-scoped) event cannot be placed against a
	// dated one; the publication window must not stand in for a missing
	// event date.
	if (a.EventDate != "") != (b.EventDate != "") {
		return false
	}
	if a.Kind == "team_pair" || a.Kind == "league" || a.Kind == "team" {
		return false
	}
	return math.Abs(a.PublishedAt.Sub(b.PublishedAt).Hours()) <= float64(cfg.WindowHours)
}

// canonicalURL drops fragments and utm_* parameters for duplicate detection.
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
	u.Host = strings.ToLower(u.Host)
	return u.String()
}

var stop = map[string]bool{"the": true, "a": true, "an": true, "to": true, "in": true, "on": true, "of": true, "and": true, "for": true, "with": true, "is": true, "was": true, "has": true, "have": true}

func grams(a domain.Article) map[string]bool {
	v := normalization.Tokens(a.Title + " " + a.Description + " " + a.Content)
	m := map[string]bool{}
	for i, t := range v {
		if !stop[t] {
			m[t] = true
		}
		for n := 2; n <= 3 && i+n <= len(v); n++ {
			m[strings.Join(v[i:i+n], " ")] = true
		}
	}
	return m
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
	used := map[int]bool{}
	for _, i := range ai {
		for _, j := range bi {
			if !used[j] && compatible(cfg, a.Events[i], b.Events[j]) {
				used[j] = true
				m.Pairs = append(m.Pairs, domain.EventPair{A: i, B: j, Reason: "compatible asserted event, participants and time"})
				break
			}
		}
	}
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

// Cluster uses complete-link matching: every pair must be compatible.
// Related articles are not merged. Sorted by time and ID so results do not
// depend on input ordering. Intended for bounded batches.
func Cluster(cfg domain.Config, features []domain.Features) [][]domain.Features {
	v := append([]domain.Features(nil), features...)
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
	var clusters [][]domain.Features
	for _, f := range v {
		added := false
		for i, c := range clusters {
			ok := true
			for _, member := range c {
				d := Match(cfg, member, f).Decision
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
	return clusters
}

// Candidates restricts matching to recent same-league articles and explicit
// cross-league events inside a consumer-supplied feature pool. No
// persistent index is implemented; use bounded batches.
func Candidates(cfg domain.Config, f domain.Features, pool []domain.Features) []domain.Features {
	var out []domain.Features
	for _, x := range pool {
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
	return out
}
