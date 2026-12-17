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

	"github.com/javiyt/gridiron-intelligence/internal/domain"
)

// CorpusVersion is the schema version of the shipped corpus file.
const CorpusVersion = "1"

// Labels of a story pair.
const (
	LabelPositive = "positive" // both articles report the same underlying event
	LabelPartial  = "partial"  // one article covers a subset of the other's events
	LabelNegative = "negative" // different underlying events
)

// Families of annotated event coverage.
var families = map[string]bool{
	"transaction": true,
	"injury":      true,
	"portal":      true,
	"coaching":    true,
}

// IsFamily reports whether name is an annotation family the schema accepts.
// Exported so a coverage profile can be checked against the set the schema
// actually allows rather than a copy of it.
func IsFamily(name string) bool { return families[name] }

// Leagues the corpus must cover.
var leagues = []domain.Competition{domain.NFL, domain.NCAA, domain.CFL, domain.UFL}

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
type Event struct {
	Action      string `json:"action"`
	Person      string `json:"person"`
	Team        string `json:"team"`
	Competition string `json:"competition"`
	Status      string `json:"status,omitempty"`
}

// Annotation is the ground-truth label block of one article.
type Annotation struct {
	Family string  `json:"family"`
	Events []Event `json:"events"`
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
// so a report can never be produced from a broken corpus.
func (c Corpus) Report() (Report, error) {
	if err := Validate(c); err != nil {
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
// and license per article, annotation family and event shape, pair
// references and label semantics (positive/partial within one story,
// negative across stories), hard-negative flagging, full label coverage
// and non-empty splits.
func Validate(c Corpus) error {
	var errs []string
	add := func(format string, args ...any) { errs = append(errs, fmt.Sprintf(format, args...)) }

	if c.Version != CorpusVersion {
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
		if !families[a.Annotation.Family] {
			add("article %s: unknown annotation family %q", a.ID, a.Annotation.Family)
		}
		for i, ev := range a.Annotation.Events {
			if ev.Action == "" || ev.Person == "" {
				add("article %s: event %d requires action and person", a.ID, i)
			}
			if domain.Competition(ev.Competition) != comp {
				add("article %s: event %d competition %q must equal article competition %q", a.ID, i, ev.Competition, a.Competition)
			}
			if ev.Status == "" {
				add("article %s: event %d requires a status", a.ID, i)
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
