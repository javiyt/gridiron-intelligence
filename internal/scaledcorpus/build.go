package scaledcorpus

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
)

// Story is one news-store record as extracted. It is the input the
// generator is handed; the generator performs no I/O, so loading the
// snapshot is the caller's job.
type Story struct {
	StoryID     string   `json:"story_id"`
	PublishedAt string   `json:"published_at"`
	League      string   `json:"league"`
	Teams       []string `json:"teams"`
	Source      string   `json:"source"`
	Title       string   `json:"title"`
	Summary     string   `json:"summary"`
}

// Event is one labelled event of an article. Team is a news-store slug, not
// a catalogue id, so the generator owns the translation.
type Event struct {
	Action string `json:"action"`
	Person string `json:"person,omitempty"`
	Team   string `json:"team,omitempty"`
	Status string `json:"status,omitempty"`
}

// Rewrite is the model-produced replacement text for one story, plus the
// annotation that goes with it.
//
// Persons are real names, on purpose: the generator owns the substitution, so
// the rewrite cannot accidentally give the same person two pseudonyms or leak
// a real one. Text that names a person not listed here is a leak the builder
// rejects rather than silently passes through.
type Rewrite struct {
	StoryID string `json:"story_id"`
	// Relation says how this rendering relates to the first rendering of the
	// same story. "same" means it adds nothing new, so the two are a positive
	// pair; "partial" means it covers the same event with less detail, so they
	// are a partial pair. Empty means it is the only rendering.
	//
	// The relation is declared, never inferred from text length. Deriving it
	// from the rewrite would make the ground truth a function of the thing
	// being measured, which is the opposite of what a labelled corpus is for.
	Relation string `json:"relation,omitempty"`
	Title    string `json:"title"`
	Content  string `json:"content"`
	Family   string `json:"family"`
	// Diagnostics are diagnostic codes the article must produce. Empty means
	// the article is expected to yield nothing, which is how a story the rule
	// catalogue has no rule for is recorded: the text stays, the label does
	// not pretend to a rule that does not exist.
	Diagnostics []string `json:"diagnostics,omitempty"`
	Persons     []string `json:"persons"`
	Events      []Event  `json:"events"`
}

// Build assembles a corpus from a snapshot and its rewrites.
//
// Build does not validate. evalcorpus.Validate requires a complete corpus —
// all four leagues, all three pair labels, all three splits — and a caller
// building one batch legitimately has none of those yet, so the result is a
// corpus draft that the caller validates once the corpus is whole.
//
// cfg supplies the team catalogue used to translate store slugs into
// canonical ids. It is passed in rather than read from disk so the caller
// decides which catalogue version the corpus is labelled against.
func Build(seed string, stories []Story, rewrites []Rewrite, cfg domain.Config) (evalcorpus.Corpus, error) {
	if strings.TrimSpace(seed) == "" {
		return evalcorpus.Corpus{}, fmt.Errorf("scaledcorpus: seed is required")
	}
	if len(rewrites) == 0 {
		return evalcorpus.Corpus{}, fmt.Errorf("scaledcorpus: no rewrites")
	}
	byID := make(map[string]Story, len(stories))
	for _, s := range stories {
		if s.StoryID == "" {
			return evalcorpus.Corpus{}, fmt.Errorf("scaledcorpus: story without id")
		}
		if _, dup := byID[s.StoryID]; dup {
			return evalcorpus.Corpus{}, fmt.Errorf("scaledcorpus: duplicate story id %q", s.StoryID)
		}
		byID[s.StoryID] = s
	}
	// Several rewrites may describe one story. That is not duplication by
	// accident: a headline-only item and a fuller report about the same event
	// are exactly what the library's clustering must tell apart, and a
	// same-story pair is the only way to label a positive pair at all.
	variants := map[string]int{}

	// Collect every real person name first, so the pseudonym table covers
	// the whole corpus at once. A per-article table would hand one person a
	// different pseudonym in each article and destroy cross-article
	// consistency, which is the property the corpus exists to test.
	seen := map[string]bool{}
	var names []string
	for _, rw := range rewrites {
		for _, p := range rw.Persons {
			k := Normalize(p)
			if k == "" || seen[k] {
				continue
			}
			seen[k] = true
			names = append(names, k)
		}
		for _, ev := range rw.Events {
			k := Normalize(ev.Person)
			if k == "" || seen[k] {
				continue
			}
			seen[k] = true
			names = append(names, k)
		}
	}
	sort.Strings(names)
	pseudo := NewPseudonym(seed)
	table, err := pseudo.Map(names)
	if err != nil {
		return evalcorpus.Corpus{}, err
	}

	index, byTeamID, err := newIndex(cfg)
	if err != nil {
		return evalcorpus.Corpus{}, err
	}
	ruleByID := make(map[string]domain.Rule, len(cfg.Rules))
	for _, r := range cfg.Rules {
		ruleByID[r.ID] = r
	}

	c := evalcorpus.Corpus{
		// The corpus schema version, not the generator version: a reader of the
		// file needs the schema it can parse, not the tool that wrote it.
		Version: evalcorpus.CorpusVersion,
		License: evalcorpus.Policy{
			Policy: "reconstructed-fixtures",
			Notes: "Text is model-rewritten from facts observed in a news-store " +
				"snapshot; no stored sentence is reproduced. Team names are kept " +
				"because the library resolves article text against the committed " +
				"catalogue and an invented team would resolve to nothing. " +
				"Person names are replaced by deterministic pseudonyms derived " +
				"from the seed; the mapping is not stored.",
		},
	}
	usedIDs := map[string]bool{}
	for _, rw := range rewrites {
		story, ok := byID[rw.StoryID]
		if !ok {
			return evalcorpus.Corpus{}, fmt.Errorf("scaledcorpus: rewrite %q has no matching story", rw.StoryID)
		}
		variant := variants[rw.StoryID]
		variants[rw.StoryID]++
		league, ok := League(story.League)
		if !ok {
			return evalcorpus.Corpus{}, fmt.Errorf("scaledcorpus: story %s has unknown league %q", story.StoryID, story.League)
		}

		// The article id varies per rendering; the story key does not. That is
		// what lets two renderings of one story be labelled a positive pair.
		articleID := corpusID("article", story.StoryID, variant)
		storyKey := corpusKey(story.StoryID)
		if usedIDs[articleID] {
			return evalcorpus.Corpus{}, fmt.Errorf("scaledcorpus: article id collision on %q", articleID)
		}
		usedIDs[articleID] = true

		title, leak := Substitute(rw.Title, table)
		content, cleak := Substitute(rw.Content, table)
		if len(leak) > 0 || len(cleak) > 0 {
			return evalcorpus.Corpus{}, fmt.Errorf("scaledcorpus: real name survives in %s: %s",
				articleID, strings.Join(append(append([]string{}, leak...), cleak...), ", "))
		}
		// A person named in text but not declared would keep their real name
		// in the output, so the whole-word component check below is the
		// backstop; the declared list is what makes the substitution work.
		if err := checkNoRealNames(title+" "+content, rw, table); err != nil {
			return evalcorpus.Corpus{}, fmt.Errorf("scaledcorpus: %s: %w", articleID, err)
		}

		ann := evalcorpus.Annotation{Family: rw.Family}
		for _, code := range rw.Diagnostics {
			ann.Diagnostics = append(ann.Diagnostics, evalcorpus.Diagnostic{Code: code})
		}
		for _, ev := range rw.Events {
			rule, ok := ruleByID[ev.Action]
			if !ok {
				return evalcorpus.Corpus{}, fmt.Errorf(
					"scaledcorpus: story %s: action %q is not a rule in the catalogue", story.StoryID, ev.Action)
			}
			if len(ann.Events) == 0 {
				ann.Family = rule.Category
			} else if existing := ann.Events[0]; existing.Action != "" && categoryOf(ruleByID, existing.Action) != rule.Category {
				return evalcorpus.Corpus{}, fmt.Errorf(
					"scaledcorpus: story %s: events span categories %q and %q; an article belongs to one family",
					story.StoryID, categoryOf(ruleByID, existing.Action), rule.Category)
			}
			teamID := ""
			if ev.Team != "" {
				id, ok := index[SlugForm(ev.Team)]
				if !ok {
					return evalcorpus.Corpus{}, fmt.Errorf("scaledcorpus: story %s: slug %q is not in the catalogue", story.StoryID, ev.Team)
				}
				teamID = id
			}
			person := ""
			if ev.Person != "" {
				person = table[Normalize(ev.Person)]
				if person == "" {
					return evalcorpus.Corpus{}, fmt.Errorf("scaledcorpus: story %s: person %q is not declared", story.StoryID, ev.Person)
				}
			}
			if teamID != "" && byTeamID[teamID] != league {
				// The store tags cross-league teams on a story -- a CFL signing
				// note also lists the NFL club that once drafted the player.
				// Labeling such a team would tie the event to a competition the
				// article does not belong to, which the validator rejects.
				return evalcorpus.Corpus{}, fmt.Errorf(
					"scaledcorpus: story %s: team %s belongs to %s, not %s",
					story.StoryID, teamID, byTeamID[teamID], league)
			}
			ann.Events = append(ann.Events, evalcorpus.Event{
				Action:      ev.Action,
				Person:      person,
				Team:        teamID,
				Competition: string(league),
				Status:      ev.Status,
			})
		}

		if len(ann.Events) == 0 && !isCategory(cfg, ann.Family) {
			// An article with no labelled event still names the family it is
			// shaped like, and that name has to be one the schema accepts.
			return evalcorpus.Corpus{}, fmt.Errorf(
				"scaledcorpus: story %s: family %q is not a rule catalogue category", story.StoryID, ann.Family)
		}

		c.Articles = append(c.Articles, evalcorpus.Article{
			ID:          articleID,
			Competition: string(league),
			StoryID:     storyKey,
			Title:       title,
			Content:     content,
			Source: evalcorpus.Source{
				Kind:          "reconstructed",
				URL:           "https://example.invalid/corpus/" + articleID,
				License:       "model-rewritten-facts",
				Reconstructed: true,
				// A synthetic date, not the store's. Publication time is a
				// quasi-identifier: a team, a city and a date narrow a story
				// down to one article even with the names changed. Deriving it
				// from the story key keeps renderings of one story together in
				// time -- which the clustering window depends on -- while
				// revealing nothing about when the real story ran.
				PublishedAt: syntheticTime(storyKey),
			},
			Annotation: ann,
		})
	}

	// Labelled teams must agree with what the store recorded. A rewrite that
	// drops a team the store labelled, or invents one, is wrong in a way the
	// text alone will not show.
	if err := checkTeamLabels(c.Articles, rewrites, byID, index); err != nil {
		return evalcorpus.Corpus{}, err
	}
	if err := addPairs(&c, rewrites); err != nil {
		return evalcorpus.Corpus{}, err
	}
	return c, nil
}

// addPairs derives cluster labels from the renderings declared in the input.
//
// Only same-story pairs are emitted. Whether two stories about the same
// competition belong together is a judgement the store cannot supply -- it
// records one article per story and no cluster membership -- so inventing
// cross-story positives here would be fabricating ground truth.
func addPairs(c *evalcorpus.Corpus, rewrites []Rewrite) error {
	byStory := map[string][]int{}
	for i, rw := range rewrites {
		key := corpusKey(rw.StoryID)
		byStory[key] = append(byStory[key], i)
	}
	for key, idx := range byStory {
		if len(idx) < 2 {
			continue
		}
		base := idx[0]
		for _, i := range idx[1:] {
			switch rewrites[i].Relation {
			case "same":
				c.Pairs = append(c.Pairs, evalcorpus.Pair{
					A: c.Articles[base].ID, B: c.Articles[i].ID,
					Label: evalcorpus.LabelPositive, StoryID: key,
					Note: "two renderings of one story that add nothing new",
				})
			case "partial":
				c.Pairs = append(c.Pairs, evalcorpus.Pair{
					A: c.Articles[base].ID, B: c.Articles[i].ID,
					Label: evalcorpus.LabelPartial, StoryID: key,
					Note: "headline-only rendering of the same event",
				})
			default:
				return fmt.Errorf("scaledcorpus: rendering %d of story %s has no relation", i, key)
			}
		}
	}
	// Negative pairs come from distinct stories, which are distinct by
	// construction: the store records one article per story and never links two
	// stories together, so no two stored stories can be the same event.
	// Pairing neighbours keeps the sample bounded and deterministic.
	var bases []string
	seenStory := map[string]bool{}
	for _, rw := range rewrites {
		key := corpusKey(rw.StoryID)
		if seenStory[key] {
			continue
		}
		seenStory[key] = true
		for i, a := range c.Articles {
			if a.StoryID == key {
				bases = append(bases, a.ID)
				_ = i
				break
			}
		}
	}
	storyOf := map[string]string{}
	for _, a := range c.Articles {
		storyOf[a.ID] = a.StoryID
	}
	for i := 0; i+1 < len(bases); i++ {
		c.Pairs = append(c.Pairs, evalcorpus.Pair{
			A: bases[i], B: bases[i+1],
			Label:   evalcorpus.LabelNegative,
			StoryID: storyOf[bases[i+1]],
			Note:    "distinct stories in the source snapshot",
		})
	}
	return nil
}

// checkNoRealNames fails if any declared person's surname still appears in
// the text. Full-name substitution can miss a bare surname reference, and a
// surviving surname is exactly the re-identification this package exists to
// prevent.
func checkNoRealNames(text string, rw Rewrite, table map[string]string) error {
	for _, p := range rw.Persons {
		k := Normalize(p)
		if k == "" {
			continue
		}
		// Only surnames are checked. A given name is frequently an ordinary
		// word or a place ("Diego" in "San Diego"), so testing it would fail
		// builds that are perfectly correct.
		parts := strings.Fields(k)
		surname := parts[len(parts)-1]
		if len(surname) < 4 {
			continue
		}
		if wordBoundaryIn(text, surname) {
			return fmt.Errorf("surname %q of %q survives in the text", surname, k)
		}
	}
	return nil
}

// checkTeamLabels verifies that labelled events name teams the store actually
// recorded, and that at least one is named.
//
// It deliberately does not require every stored team to appear in an event.
// The store's team extraction picks up programmes a story merely mentions in
// passing -- a CFL signing note also tags the NFL club that once drafted the
// player, a Baylor hire also tags the SEC school he is leaving -- so insisting
// on full coverage would reject correct annotations. What must hold is the
// other direction: no event may invent a team the store never associated with
// the story.
func checkTeamLabels(articles []evalcorpus.Article, rewrites []Rewrite, byID map[string]Story, index map[string]string) error {
	allowed := map[string]map[string]bool{}
	for i, rw := range rewrites {
		if i >= len(articles) {
			break
		}
		story := byID[rw.StoryID]
		set := map[string]bool{}
		for _, slug := range story.Teams {
			if id, ok := index[SlugForm(slug)]; ok {
				set[id] = true
			}
		}
		allowed[articles[i].ID] = set
	}
	for _, a := range articles {
		named := 0
		for _, ev := range a.Annotation.Events {
			if ev.Team == "" {
				continue
			}
			named++
			if !allowed[a.ID][ev.Team] {
				return fmt.Errorf("scaledcorpus: %s: event names %s, which the store did not associate with this story", a.ID, ev.Team)
			}
		}
		if len(a.Annotation.Events) > 0 && named == 0 {
			return fmt.Errorf("scaledcorpus: %s: no event names a team", a.ID)
		}
	}
	return nil
}

// newIndex indexes the catalogue by every surface form a store slug can take.
// isCategory reports whether name is a rule catalogue category, which is
// what an annotation family is.
func isCategory(cfg domain.Config, name string) bool {
	for _, r := range cfg.Rules {
		if r.Category == name {
			return true
		}
	}
	return false
}

// categoryOf returns the catalogue category of a rule id, or "" when the
// catalogue has no such rule.
func categoryOf(rules map[string]domain.Rule, id string) string {
	if r, ok := rules[id]; ok {
		return r.Category
	}
	return ""
}

func newIndex(cfg domain.Config) (map[string]string, map[string]domain.Competition, error) {
	idx := make(map[string]string, len(cfg.Teams)*3)
	comp := make(map[string]domain.Competition, len(cfg.Teams))
	for _, t := range cfg.Teams {
		comp[t.ID] = domain.Competition(t.Competition)
	}
	for _, t := range cfg.Teams {
		key := SlugForm(t.Name)
		if key != "" {
			if prev, ok := idx[key]; ok && prev != t.ID {
				return nil, nil, fmt.Errorf("scaledcorpus: catalogue name %q is ambiguous (%s, %s)", t.Name, prev, t.ID)
			}
			idx[key] = t.ID
		}
		for _, a := range t.Aliases {
			k := SlugForm(a)
			if k != "" {
				idx[k] = t.ID
			}
		}
		for _, ab := range t.Abbreviations {
			k := SlugForm(ab)
			if k != "" {
				idx[k] = t.ID
			}
		}
	}
	return idx, comp, nil
}

// syntheticDateBase is the first day the synthetic calendar can land on.
var syntheticDateBase = time.Date(2026, time.October, 1, 12, 0, 0, 0, time.UTC)

// syntheticTime maps a story key onto a deterministic timestamp spread over
// about a year, at one-hour granularity.
func syntheticTime(storyKey string) time.Time {
	sum := sha256.Sum256([]byte("time\x00" + storyKey))
	hours := binary.BigEndian.Uint64(sum[:8]) % (365 * 24)
	return syntheticDateBase.Add(time.Duration(hours) * time.Hour)
}

// corpusKey derives the story identifier, which is stable across the
// renderings of that story.
func corpusKey(storeID string) string { return corpusID("story", storeID, 0) }

// corpusIDSalt is fixed on purpose. See corpusID.
const corpusIDSalt = "gridiron-corpus-identity-v1"

// corpusID derives a corpus identifier from a store id without recording the
// store id itself. Store row identifiers must not reach a public repository,
// and a truncated hash of them is enough to keep ids stable and unique.
//
// The salt is fixed and deliberately NOT the pseudonym seed. Corpus identity
// has to survive a seed change: evalcorpus.SplitFor derives the train/dev/test
// split from the story id, so if the seed fed into it every regeneration would
// reshuffle the splits and invalidate any threshold calibrated against the
// previous corpus. The seed protects people; it must not move data between
// splits.
func corpusID(domain, storeID string, variant int) string {
	key := fmt.Sprintf("%s\x00%s\x00%d", domain, storeID, variant)
	sum := sha256.Sum256([]byte(corpusIDSalt + key))
	return domain[:2] + "-" + hex.EncodeToString(sum[:8])
}
