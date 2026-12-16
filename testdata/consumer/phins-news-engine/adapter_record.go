// Adapter A: the record-at-a-time path phins-news-engine uses for its live
// ingest. Each story is converted and validated on its own, as it arrives, so a
// single bad record can be dropped without stopping the stream.
package main

import (
	"fmt"
	"strings"

	gi "github.com/javiyt/gridiron-intelligence"
)

// classicAdapter converts one feed record into a public article. It is the
// streaming path: one record in, one article out, per-record validation.
type classicAdapter struct {
	// source is what the consumer records as the provenance of a record.
	source string
	// dropped counts records the adapter refused, and why. The consumer keeps
	// this; the library never sees it.
	dropped []string
}

// adapt converts one record. It fails rather than guesses: an unmappable league
// or an unparsable timestamp is a refusal the consumer records, never a default
// substituted into the article.
func (a *classicAdapter) adapt(s Story) (gi.Article, error) {
	competition, err := leagueCode(s.League)
	if err != nil {
		return gi.Article{}, err
	}
	at, err := publishedTime(s)
	if err != nil {
		return gi.Article{}, err
	}

	article := gi.Article{
		ID:          s.GUID,
		Competition: gi.Competition(competition),
		Source:      a.source,
		Title:       strings.TrimSpace(s.Headline),
		Description: strings.TrimSpace(s.Standfirst),
		Content:     strings.TrimSpace(s.Body),
		PublishedAt: at,
		EventDate:   strings.TrimSpace(s.EventDay),
		Timezone:    strings.TrimSpace(s.Zone),
	}
	// Per-record validation on the streaming path, so one refused record does
	// not stop the stream.
	if err := gi.ValidateArticle(article); err != nil {
		return gi.Article{}, fmt.Errorf("story %s: %w", s.GUID, err)
	}
	return article, nil
}

// run adapts a whole feed through the streaming path, recording refusals.
func (a *classicAdapter) run(stories []Story) ([]gi.Article, error) {
	articles := make([]gi.Article, 0, len(stories))
	for _, s := range stories {
		article, err := a.adapt(s)
		if err != nil {
			a.dropped = append(a.dropped, err.Error())
			continue
		}
		articles = append(articles, article)
	}
	if len(articles) == 0 {
		return nil, fmt.Errorf("the streaming adapter refused every record (%d refused)", len(a.dropped))
	}
	return articles, nil
}
