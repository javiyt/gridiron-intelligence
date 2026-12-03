package gridironintelligence

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"net/url"
	"sort"
	"strings"
	"unicode"
)

// Fingerprint returns a strict ID only when the actual event date is known.
func Fingerprint(v Event) (string, bool) {
	if v.EventDate == "" || v.Status != Asserted || !v.Primary {
		return "", false
	}
	if v.Kind == "person" && v.Person == nil {
		return "", false
	}
	if v.Team == "" && v.Kind != "league" && v.Action != "draft_declared" {
		return "", false
	}
	h := sha256.Sum256([]byte(eventKey(v)))
	return hex.EncodeToString(h[:]), true
}
func (e *Engine) compatible(a, b Event) bool {
	if !a.Primary || !b.Primary || a.Status != Asserted || b.Status != Asserted || a.Action != b.Action || a.Competition != b.Competition || a.Team != b.Team || a.Opponent != b.Opponent || a.Kind != b.Kind {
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
	if a.Kind == "team_pair" || a.Kind == "league" || a.Kind == "team" {
		return false
	}
	return math.Abs(a.PublishedAt.Sub(b.PublishedAt).Hours()) <= float64(e.config.WindowHours)
}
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
func tokens(s string) []string {
	return strings.FieldsFunc(norm(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\'' })
}

var stop = map[string]bool{"the": true, "a": true, "an": true, "to": true, "in": true, "on": true, "of": true, "and": true, "for": true, "with": true, "is": true, "was": true, "has": true, "have": true}

func grams(a Article) map[string]bool {
	v := tokens(a.Title + " " + a.Description + " " + a.Content)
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
func similarity(a, b Article) float64 {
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
func primary(v []Event) []int {
	var p []int
	for i, x := range v {
		if x.Primary {
			p = append(p, i)
		}
	}
	return p
}
func (e *Engine) Match(a, b Features) Match {
	m := Match{Decision: Separate, TextSimilarity: similarity(a.Article, b.Article)}
	u, v := canonicalURL(a.Article.URL), canonicalURL(b.Article.URL)
	if u != "" && u == v {
		m.Decision = Duplicate
		m.Reasons = []string{"same canonical URL"}
		return m
	}
	if a.Article.Competition == b.Article.Competition && a.Article.Content != "" && norm(a.Article.Content) == norm(b.Article.Content) && norm(a.Article.Title) == norm(b.Article.Title) {
		m.Decision = Duplicate
		m.Reasons = []string{"identical normalized title and body"}
		return m
	}
	ai, bi := primary(a.Events), primary(b.Events)
	used := map[int]bool{}
	for _, i := range ai {
		for _, j := range bi {
			if !used[j] && e.compatible(a.Events[i], b.Events[j]) {
				used[j] = true
				m.Pairs = append(m.Pairs, EventPair{A: i, B: j, Reason: "compatible asserted event, participants and time"})
				break
			}
		}
	}
	n := len(m.Pairs)
	if n > 0 {
		m.Overlap = float64(n) / float64(min(len(ai), len(bi)))
		m.Jaccard = float64(n) / float64(len(ai)+len(bi)-n)
		if n == len(ai) && n == len(bi) {
			m.Decision = SameStory
			m.Reasons = []string{"all primary events match"}
		} else {
			m.Decision = Related
			m.Reasons = []string{"shared event; distinct or additional primary events prevent story merge"}
		}
		return m
	}
	if len(ai) > 0 && len(bi) > 0 {
		m.Reasons = []string{"structured events do not match; text cannot override"}
		return m
	}
	if a.Article.Competition == b.Article.Competition && math.Abs(a.Article.PublishedAt.Sub(b.Article.PublishedAt).Hours()) <= float64(e.config.WindowHours) && m.TextSimilarity >= e.config.TextThreshold {
		m.Decision = Candidate
		m.Reasons = []string{"text similarity only; review candidate, never auto-merge"}
		return m
	}
	m.Reasons = []string{"insufficient evidence"}
	return m
}

// Cluster uses complete-link matching: every pair must be compatible. Related articles are not merged.
// Sort by time and ID so results do not depend on input ordering. Intended for bounded batches.
func (e *Engine) Cluster(features []Features) [][]Features {
	v := append([]Features(nil), features...)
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
	var clusters [][]Features
	for _, f := range v {
		added := false
		for i, c := range clusters {
			ok := true
			for _, member := range c {
				d := e.Match(member, f).Decision
				if d != SameStory && d != Duplicate {
					ok = false
					break
				}
			}
			if ok {
				clusters[i] = append(c, f)
				added = true
				break
			}
		}
		if !added {
			clusters = append(clusters, []Features{f})
		}
	}
	return clusters
}

// Candidates restricts matching to recent same-league articles and explicit cross-league events.
func (e *Engine) Candidates(f Features, pool []Features) []Features {
	var out []Features
	for _, x := range pool {
		if f.Article.ID != "" && f.Article.ID == x.Article.ID {
			continue
		}
		if f.Article.Competition == x.Article.Competition && math.Abs(f.Article.PublishedAt.Sub(x.Article.PublishedAt).Hours()) <= float64(e.config.WindowHours) {
			out = append(out, x)
			continue
		}
		found := false
		for _, a := range f.Events {
			for _, b := range x.Events {
				if e.compatible(a, b) {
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
