// Adapter B: the batch path phins-news-engine uses for its nightly rebuild.
// It converts the whole feed into an intermediate shape, validates the batch as
// a unit, and only then hands articles to the library. Different code, different
// ordering, different validation boundary — the same destination.
//
// Two independently written adapters over one public API that agree is evidence
// the API is shaped for consumers. Two that cannot agree is evidence the API is
// pushing each consumer toward its own workaround, which is how a library ends
// up with a second, private fork.
package main

import (
	"fmt"
	"sort"
	"strings"

	gi "github.com/javiyt/gridiron-intelligence"
)

// pending is the intermediate shape this adapter builds before producing an
// article. Adapter A has no equivalent: it converts directly. The intermediate
// shape is what makes the two adapters independently written rather than one
// called twice.
type pending struct {
	article     gi.Article
	competition string
	day         string
}

// batchAdapter converts a whole feed in one pass.
type batchAdapter struct {
	source  string
	dropped []string
}

// resolve turns one pending record into a validated article.
func (p pending) resolve() (gi.Article, error) {
	if err := gi.ValidateArticle(p.article); err != nil {
		return gi.Article{}, fmt.Errorf("story %s: %w", p.article.ID, err)
	}
	return p.article, nil
}

// build converts the feed into the intermediate shape. It is deliberately a
// separate step from validation so the batch can be checked as a unit.
func (b *batchAdapter) build(stories []Story) ([]pending, error) {
	out := make([]pending, 0, len(stories))
	for _, s := range stories {
		competition, err := leagueCode(s.League)
		if err != nil {
			b.dropped = append(b.dropped, err.Error())
			continue
		}
		at, err := publishedTime(s)
		if err != nil {
			b.dropped = append(b.dropped, err.Error())
			continue
		}
		out = append(out, pending{
			competition: competition,
			day:         strings.TrimSpace(s.EventDay),
			article: gi.Article{
				ID:          s.GUID,
				Competition: gi.Competition(competition),
				Source:      b.source,
				Title:       strings.TrimSpace(s.Headline),
				Description: strings.TrimSpace(s.Standfirst),
				Content:     strings.TrimSpace(s.Body),
				PublishedAt: at,
				EventDate:   strings.TrimSpace(s.EventDay),
				Timezone:    strings.TrimSpace(s.Zone),
			},
		})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("the batch adapter refused every record (%d refused)", len(b.dropped))
	}
	return out, nil
}

// run converts the feed, validating the batch as a unit before returning it.
// Records are visited in id order rather than feed order, so a consumer whose
// feed is not sorted still produces a deterministic batch.
func (b *batchAdapter) run(stories []Story) ([]gi.Article, error) {
	pendingRecords, err := b.build(stories)
	if err != nil {
		return nil, err
	}
	sort.Slice(pendingRecords, func(i, j int) bool {
		return pendingRecords[i].article.ID < pendingRecords[j].article.ID
	})

	// Batch validation across every record at once: this is where a duplicate
	// id in the feed is caught, which per-record validation cannot see.
	ids := make([]gi.Article, 0, len(pendingRecords))
	for _, p := range pendingRecords {
		ids = append(ids, p.article)
	}
	if err := gi.ValidateArticles(ids); err != nil {
		return nil, fmt.Errorf("the batch adapter refused the batch: %w", err)
	}

	articles := make([]gi.Article, 0, len(pendingRecords))
	for _, p := range pendingRecords {
		article, err := p.resolve()
		if err != nil {
			b.dropped = append(b.dropped, err.Error())
			continue
		}
		articles = append(articles, article)
	}
	if len(articles) == 0 {
		return nil, fmt.Errorf("the batch adapter produced no articles (%d refused)", len(b.dropped))
	}
	return articles, nil
}
