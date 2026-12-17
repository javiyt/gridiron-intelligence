// Package evalcorpus implements the labeled multi-competition evaluation
// corpus contract (ticket #31): the versioned corpus schema, its
// structural validation and the deterministic coverage report.
//
// The corpus is data, not runtime state: this package is a pure validator
// and reporter over parsed corpus values. It performs no I/O, holds no
// catalogues of players or coaches, and never feeds the extraction core —
// the corpus exists so consumers (and the repository tests) can measure
// matching and grouping quality against human-labeled, license-safe
// fixtures across NFL, NCAA, CFL and UFL.
package evalcorpus

import (
	"fmt"
	"hash/fnv"
	"sort"
	"strings"
	"time"

	"github.com/javiyt/gridiron-intelligence/internal/diagnostics"
	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/rules"
)

// CorpusVersion is the schema version this package writes.
//
// Version 2 widened the schema: events can name an opponent, score, venue and
// date; annotations can carry expected diagnostics, an expected cluster and
// evidence spans; and the family and action vocabularies come from the rule
// catalogue instead of a list kept here by hand.
//
// Version 1 documents stay readable. Every new field is optional, so a v1
// corpus validates as before apart from the vocabulary checks, and a consumer
// holding an older corpus is not broken by this package. Choosing to add a
// version and keep the old one readable rather than migrate in place is a
// decision about a versioned document, and this repository treats its
// versioned documents as readable forwards.
const CorpusVersion = "2"

// ReadableVersions lists the corpus schema versions this package accepts.
var ReadableVersions = map[string]bool{"1": true, "2": true}

// Labels of a story pair.
const (
	LabelPositive = "positive" // both articles report the same underlying event
	LabelPartial  = "partial"  // one article covers a subset of the other's events
	LabelNegative = "negative" // different underlying events
)

// Leagues the corpus must cover.
var leagues = []domain.Competition{domain.NFL, domain.NCAA, domain.CFL, domain.UFL}

// Leagues returns the leagues a corpus must cover, in the order Validate
// reports them. A generator building a corpus asks here rather than keeping its
// own list: the set the validator insists on and the set a generator emits are
// the same set, so they cannot drift apart.
func Leagues() []domain.Competition {
	out := make([]domain.Competition, len(leagues))
	copy(out, leagues)
	return out
}

// Source records the provenance and licensing of one corpus article.
// Full copyrighted articles are never redistributed: Kind is
// "reconstructed" for synthetic text reproducing only the facts, or
// "permitted_snippet"/"link_only" for license-safe excerpts and links.
type Source struct {
	Kind          string    `json:"kind"`
	URL           string    `json:"url"`
	License       string    `json:"license"`
	Reconstructed bool      `json:"reconstructed"`
	PublishedAt   time.Time `json:"published_at"`
}

// Event is one ground-truth annotated event of an article. Team is a
// catalogue team id (e.g. "nfl.miami_dolphins"); Competition must equal
// the article competition (mandatory competition context, A1).
//
// Action names a rule id from the rule catalogue, and the article family is
// that rule category, so the vocabulary belongs to the catalogue rather than
// to a second list kept here. The two cannot drift because there is only one.
type Event struct {
	Action      string `json:"action"`
	Person      string `json:"person"`
	Team        string `json:"team"`
	Competition string `json:"competition"`
	Status      string `json:"status,omitempty"`
	// Opponent names the other side of a team_pair event. A game result with
	// no opponent is not a result, so the validator rejects one.
	Opponent string `json:"opponent,omitempty"`
	// Score, Venue and Date describe a result. A score requires a date: one
	// cannot be placed against another game without it.
	Score string `json:"score,omitempty"`
	Venue string `json:"venue,omitempty"`
	Date  string `json:"date,omitempty"`
}

// Diagnostic is an expected diagnostic. The engine emits diagnostics (#37)
// and a wrong abstention is exactly what a regression suite should catch, so
// the corpus can say which ones an article must produce. Code names a code
// from internal/diagnostics; a code the engine cannot emit is a stale label.
type Diagnostic struct {
	Code string `json:"code"`
	Rule string `json:"rule,omitempty"`
	Note string `json:"note,omitempty"`
}

// Span is an expected evidence span (#24): the byte range within Field the
// extractor must point at. It mirrors domain.Evidence without carrying a
// rule, which the event already names.
type Span struct {
	Field string `json:"field"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

// Annotation is the ground-truth label block of one article.
type Annotation struct {
	Family string  `json:"family"`
	Events []Event `json:"events"`
	// Diagnostics are the diagnostics this article must produce.
	Diagnostics []Diagnostic `json:"diagnostics,omitempty"`
	// Cluster is the group this article is expected to be clustered into.
	// Articles sharing a cluster id must be grouped together, which labels
	// grouping without hand-written pairs. Empty means no cluster.
	Cluster string `json:"cluster,omitempty"`
	// Spans are the evidence spans this article must produce.
	Spans []Span `json:"spans,omitempty"`
}

// Article is one versioned corpus entry: reconstructed or permitted
// article text plus its annotation and the underlying-story reference.
type Article struct {
	ID          string     `json:"id"`
	Competition string     `json:"competition"`
	StoryID     string     `json:"story_id"`
	Title       string     `json:"title"`
	Content     string     `json:"content"`
	Source      Source     `json:"source"`
	Annotation  Annotation `json:"annotation"`
}

// Pair is a labeled story pair. Positive and partial pairs reference
// articles of one underlying story; negative pairs reference different
// stories. HardNegative marks adversarial pairs (same person opposite
// action, same teams different games, cross-league lookalikes).
type Pair struct {
	A            string `json:"a"`
	B            string `json:"b"`
	Label        string `json:"label"`
	StoryID      string `json:"story_id"`
	HardNegative bool   `json:"hard_negative,omitempty"`
	Note         string `json:"note,omitempty"`
}

// Policy is the corpus-level licensing record.
type Policy struct {
	Policy string `json:"policy"`
	Notes  string `json:"notes"`
}

// Corpus is the versioned evaluation corpus (testdata/corpus/corpus.json).
type Corpus struct {
	Version  string    `json:"version"`
	License  Policy    `json:"license"`
	Articles []Article `json:"articles"`
	Pairs    []Pair    `json:"pairs"`
}

// Split is the deterministic evaluation split of one underlying story.
// Splits are assigned from the story id (never the article), so articles
// of the same story can never leak across splits.
const (
	SplitTrain = "train"
	SplitDev   = "dev"
	SplitTest  = "test"
)

// SplitFor maps an underlying story id deterministically to its split:
// 70% train, 20% dev, 20% test. The mapping is a pure function of the
// story id (FNV-1a modulo 10) — reproducible across runs and machines,
// with no randomness and no wall clock.
func SplitFor(storyID string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(storyID))
	switch h.Sum32() % 10 {
	case 0, 1, 2, 3, 4, 5, 6:
		return SplitTrain
	case 7, 8:
		return SplitDev
	default:
		return SplitTest
	}
}

// Report is the deterministic coverage summary of a validated corpus.
type Report struct {
	CorpusVersion    string         `json:"corpus_version"`
	TotalArticles    int            `json:"total_articles"`
	TotalPairs       int            `json:"total_pairs"`
	ArticlesByLeague map[string]int `json:"articles_by_league"`
	ArticlesByFamily map[string]int `json:"articles_by_family"`
	ArticlesBySplit  map[string]int `json:"articles_by_split"`
	PairsByLabel     map[string]int `json:"pairs_by_label"`
	PairsBySplit     map[string]int `json:"pairs_by_split"`
	HardNegatives    int            `json:"hard_negatives"`
	Stories          int            `json:"stories"`
}

// Counts returns the coverage report. It fails when the corpus is invalid,
// so a report can never be produced from a broken corpus. The catalogue is
// needed because the family and action vocabularies are the catalogue's.
func (c Corpus) Report(cfg domain.Config) (Report, error) {
	if err := Validate(c, cfg); err != nil {
		return Report{}, err
	}
	r := Report{
		CorpusVersion:    c.Version,
		TotalArticles:    len(c.Articles),
		TotalPairs:       len(c.Pairs),
		ArticlesByLeague: map[string]int{},
		ArticlesByFamily: map[string]int{},
		ArticlesBySplit:  map[string]int{},
		PairsByLabel:     map[string]int{},
		PairsBySplit:     map[string]int{},
	}
	stories := map[string]bool{}
	for _, a := range c.Articles {
		r.ArticlesByLeague[a.Competition]++
		r.ArticlesByFamily[a.Annotation.Family]++
		r.ArticlesBySplit[SplitFor(a.StoryID)]++
		stories[a.StoryID] = true
	}
	for _, p := range c.Pairs {
		r.PairsByLabel[p.Label]++
		split := SplitFor(p.StoryID)
		if p.Label == LabelNegative {
			// Negative pairs pair two stories: report under both splits.
			sa, sb := storySplitOf(c, p.A), storySplitOf(c, p.B)
			r.PairsBySplit[sa]++
			r.PairsBySplit[sb]++
		} else {
			r.PairsBySplit[split]++
		}
		if p.HardNegative {
			r.HardNegatives++
		}
	}
	r.Stories = len(stories)
	return r, nil
}

func storySplitOf(c Corpus, articleID string) string {
	for _, a := range c.Articles {
		if a.ID == articleID {
			return SplitFor(a.StoryID)
		}
	}
	return "?"
}

// Validate structurally validates the corpus and returns a joined error
// listing every violation (empty when valid). Checks: schema version,
// licensing record, unique article ids, mandatory competition context
// (all four leagues valid and covered), non-empty text, provenance kind
// and license per article, annotation family and event shape against the
// rule catalogue, team_pair events naming an opponent, expected diagnostics
// and evidence spans, pair references and label semantics
// (positive/partial within one story, negative across stories),
// hard-negative flagging, full label coverage and non-empty splits.
//
// The catalogue is a parameter rather than a package-level import because
// this package performs no I/O. Taking it as an argument is also what keeps
// the two vocabularies from drifting: a rule added to the catalogue without
// corpus coverage is visible here, because the family and action vocabularies
// are the catalogue's.
func Validate(c Corpus, cfg domain.Config) error {
	var errs []string
	add := func(format string, args ...any) { errs = append(errs, fmt.Sprintf(format, args...)) }

	ruleByID := map[string]domain.Rule{}
	categories := map[string]bool{}
	for _, r := range cfg.Rules {
		ruleByID[r.ID] = r
		categories[r.Category] = true
	}
	knownCodes := map[string]bool{}
	for _, code := range diagnostics.Codes() {
		knownCodes[string(code)] = true
	}

	if !ReadableVersions[c.Version] {
		add("corpus: unsupported version %q (want %q)", c.Version, CorpusVersion)
	}
	if c.License.Policy == "" || c.License.Notes == "" {
		add("corpus: license policy and notes are required")
	}
	if len(c.Articles) == 0 {
		add("corpus: no articles")
	}

	byID := map[string]Article{}
	leagueSeen := map[domain.Competition]bool{}
	for _, a := range c.Articles {
		if a.ID == "" {
			add("article: empty id")
			continue
		}
		if prev, ok := byID[a.ID]; ok {
			add("article %s: duplicate id", a.ID)
			_ = prev
			continue
		}
		byID[a.ID] = a
		comp := domain.Competition(a.Competition)
		if !comp.Valid() {
			add("article %s: invalid competition %q", a.ID, a.Competition)
		} else {
			leagueSeen[comp] = true
		}
		if a.StoryID == "" {
			add("article %s: empty story id", a.ID)
		}
		if a.Title == "" || a.Content == "" {
			add("article %s: title and content are required", a.ID)
		}
		switch a.Source.Kind {
		case "reconstructed":
			if !a.Source.Reconstructed {
				add("article %s: reconstructed source must set reconstructed=true", a.ID)
			}
		case "permitted_snippet", "link_only":
			// Excerpts and links must be attributed to a real license.
		default:
			add("article %s: unknown source kind %q", a.ID, a.Source.Kind)
		}
		if a.Source.License == "" || a.Source.URL == "" {
			add("article %s: source url and license are required", a.ID)
		}
		if !categories[a.Annotation.Family] {
			add("article %s: unknown annotation family %q; families are rule catalogue categories", a.ID, a.Annotation.Family)
		}
		for i, ev := range a.Annotation.Events {
			if ev.Action == "" {
				add("article %s: event %d requires an action", a.ID, i)
			}
			if domain.Competition(ev.Competition) != comp {
				add("article %s: event %d competition %q must equal article competition %q", a.ID, i, ev.Competition, a.Competition)
			}
			if ev.Status == "" {
				add("article %s: event %d requires a status", a.ID, i)
			}
			rule, ok := ruleByID[ev.Action]
			switch {
			case ev.Action != "" && !ok:
				add("article %s: event %d action %q is not a rule in the catalogue", a.ID, i, ev.Action)
			case ok && rule.Category != a.Annotation.Family:
				add("article %s: event %d belongs to category %q but the article family is %q", a.ID, i, rule.Category, a.Annotation.Family)
			}
			// What an event must name is the rule's, not a blanket requirement.
			// A game result has no person; a signing has no opponent. Demanding
			// both of every event would make the team_pair rules unlabelable.
			// An empty kind means the catalogue did not declare one, which is
			// the same default the rulebook applies -- guessing differently here
			// would let 36 of the 41 rules escape both checks.
			if ok {
				kind := rule.Kind
				if kind == "" {
					kind = rules.DefaultKind
				}
				switch kind {
				case "person":
					if strings.TrimSpace(ev.Person) == "" {
						add("article %s: event %d is a %s rule and must name a person", a.ID, i, rule.ID)
					}
				case "team_pair":
					if strings.TrimSpace(ev.Opponent) == "" {
						add("article %s: event %d is a %s rule and must name an opponent", a.ID, i, rule.ID)
					}
					if strings.TrimSpace(ev.Team) == "" {
						add("article %s: event %d is a %s rule and must name a team", a.ID, i, rule.ID)
					}
				}
			} else if ev.Person == "" {
				// No action, so nothing in the catalogue can be consulted. Fall
				// back to the original requirement rather than let a malformed
				// event pass unchecked: "requires an action" has already fired.
				add("article %s: event %d requires a person", a.ID, i)
			}
			if ev.Score != "" && strings.TrimSpace(ev.Date) == "" {
				add("article %s: event %d records a score with no date", a.ID, i)
			}
			if ev.Date != "" {
				if _, err := time.Parse("2006-01-02", ev.Date); err != nil {
					add("article %s: event %d date %q is not YYYY-MM-DD", a.ID, i, ev.Date)
				}
			}
		}
		for i, d := range a.Annotation.Diagnostics {
			if !knownCodes[d.Code] {
				add("article %s: diagnostic %d code %q is not a code the engine can emit", a.ID, i, d.Code)
			}
			if d.Rule != "" {
				if _, ok := ruleByID[d.Rule]; !ok {
					add("article %s: diagnostic %d names rule %q, which the catalogue does not have", a.ID, i, d.Rule)
				}
			}
		}
		if a.Annotation.Cluster != "" && strings.TrimSpace(a.Annotation.Cluster) != a.Annotation.Cluster {
			add("article %s: cluster id %q has surrounding whitespace", a.ID, a.Annotation.Cluster)
		}
		for i, sp := range a.Annotation.Spans {
			switch sp.Field {
			case "title", "content", "description":
			default:
				add("article %s: span %d has unknown field %q", a.ID, i, sp.Field)
			}
			if sp.Start < 0 || sp.End <= sp.Start {
				add("article %s: span %d must satisfy 0 <= start < end, got %d..%d", a.ID, i, sp.Start, sp.End)
			}
			if sp.Field == "title" && sp.End > len(a.Title) {
				add("article %s: span %d ends at %d, past the %d-byte title", a.ID, i, sp.End, len(a.Title))
			}
			if sp.Field == "content" && sp.End > len(a.Content) {
				add("article %s: span %d ends at %d, past the %d-byte content", a.ID, i, sp.End, len(a.Content))
			}
		}
	}
	for _, l := range leagues {
		if !leagueSeen[l] {
			add("corpus: league %s is not represented", l)
		}
	}

	labelSeen := map[string]bool{}
	for _, p := range c.Pairs {
		a, okA := byID[p.A]
		b, okB := byID[p.B]
		if !okA || !okB {
			add("pair %s/%s: references unknown article(s)", p.A, p.B)
			continue
		}
		if p.A == p.B {
			add("pair %s: article paired with itself", p.A)
		}
		switch p.Label {
		case LabelPositive, LabelPartial, LabelNegative:
		default:
			add("pair %s/%s: unknown label %q", p.A, p.B, p.Label)
			continue
		}
		labelSeen[p.Label] = true
		sameStory := a.StoryID == b.StoryID && a.StoryID != ""
		switch {
		case p.Label == LabelNegative && sameStory:
			add("pair %s/%s: negative pair must reference different stories", p.A, p.B)
		case p.Label != LabelNegative && !sameStory:
			add("pair %s/%s: %s pair must reference one story", p.A, p.B, p.Label)
		}
		if p.HardNegative && p.Label != LabelNegative {
			add("pair %s/%s: hard negatives must be labeled negative", p.A, p.B)
		}
		if p.HardNegative && p.Note == "" {
			add("pair %s/%s: hard negatives must record why they are hard", p.A, p.B)
		}
		if p.StoryID == "" {
			add("pair %s/%s: empty story id", p.A, p.B)
		}
	}
	for _, l := range []string{LabelPositive, LabelPartial, LabelNegative} {
		if !labelSeen[l] {
			add("corpus: label %s is not represented", l)
		}
	}
	splits := map[string]int{}
	for _, a := range c.Articles {
		splits[SplitFor(a.StoryID)]++
	}
	for _, s := range []string{SplitTrain, SplitDev, SplitTest} {
		if splits[s] == 0 {
			add("corpus: split %s is empty", s)
		}
	}

	if len(errs) > 0 {
		sort.Strings(errs)
		return fmt.Errorf("corpus: %s", strings.Join(errs, "; "))
	}
	return nil
}
