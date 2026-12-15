package gridironintelligence_test

// Runnable integration examples for ticket #38. These live in the external test
// package so they read exactly like consumer code, and `go test` compiles and
// runs them, which is what keeps INTEGRATION.md honest: a snippet that stops
// compiling or stops producing the documented shape fails here.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	gi "github.com/javiyt/gridiron-intelligence"
)

// t38Article is the fixture every example below uses.
func t38Article(id string, league gi.Competition, title, content string, at time.Time) gi.Article {
	return gi.Article{ID: id, Competition: league, Title: title, Content: content, PublishedAt: at}
}

var t38Day = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

// Example shows the smallest useful pure-Go integration.
func Example() {
	e, err := gi.New(gi.DefaultConfig())
	if err != nil {
		panic(err)
	}
	f, err := e.Extract(t38Article("a", gi.NFL,
		"Dolphins place Malik Washington on injured reserve",
		"The Miami Dolphins placed wide receiver Malik Washington on injured reserve.", t38Day))
	if err != nil {
		panic(err)
	}
	for _, ev := range f.Events {
		fmt.Printf("%s %s %s\n", ev.Action, ev.Team, ev.Person.Name)
	}
	// Output:
	// placed_on_ir nfl.miami_dolphins Malik Washington
}

// ExampleEngine_Group shows a batch workflow: validate everything first, then
// extract, then group. Nothing is processed unless the whole batch is valid.
func ExampleEngine_Group() {
	e, _ := gi.New(gi.DefaultConfig())
	articles := []gi.Article{
		t38Article("a", gi.NFL, "Dolphins place Malik Washington on injured reserve",
			"The Miami Dolphins placed wide receiver Malik Washington on injured reserve.", t38Day),
		t38Article("b", gi.NFL, "Malik Washington to injured reserve for Miami",
			"Miami Dolphins wide receiver Malik Washington was placed on injured reserve.", t38Day),
		t38Article("c", gi.NCAA, "Michigan QB John Smith enters the transfer portal",
			"Michigan quarterback John Smith entered the transfer portal.", t38Day),
	}
	if err := gi.ValidateArticles(articles); err != nil {
		fmt.Println("batch rejected:", err)
		return
	}
	feats := make([]gi.Features, 0, len(articles))
	for _, a := range articles {
		f, err := e.Extract(a)
		if err != nil {
			fmt.Println("extract:", err)
			return
		}
		feats = append(feats, f)
	}
	g, err := e.GroupContext(context.Background(), feats)
	if err != nil {
		fmt.Println("group:", err)
		return
	}
	for _, c := range g.Clusters {
		ids := make([]string, 0, len(c.Members))
		for _, m := range c.Members {
			ids = append(ids, m.ArticleID)
		}
		sort.Strings(ids)
		fmt.Printf("%v\n", ids)
	}
	// Output:
	// [a b]
	// [c]
}

// ExampleEngine_Match shows a pairwise decision and the reasons behind it.
func ExampleEngine_Match() {
	e, _ := gi.New(gi.DefaultConfig())
	a, _ := e.Extract(t38Article("a", gi.NFL, "Dolphins place Malik Washington on injured reserve",
		"The Miami Dolphins placed wide receiver Malik Washington on injured reserve.", t38Day))
	b, _ := e.Extract(t38Article("b", gi.NFL, "Malik Washington to injured reserve for Miami",
		"Miami Dolphins wide receiver Malik Washington was placed on injured reserve.", t38Day))
	m := e.Match(a, b)
	fmt.Println(m.Decision, len(m.Pairs), m.Jaccard == 1)
	// Output:
	// same_story 1 true
}

// ExampleValidateArticles shows that a rejected batch is rejected whole.
func ExampleValidateArticles() {
	err := gi.ValidateArticles([]gi.Article{
		{ID: "a", Competition: "XFL", Title: "t", Content: "c", PublishedAt: t38Day},
	})
	var ve *gi.ValidationError
	if errors.As(err, &ve) {
		fmt.Println("field:", ve.Field)
	}
	fmt.Println("rejected:", err != nil)
	// Output:
	// field: competition
	// rejected: true
}

// ExampleEngine_ExtractContext shows a limit acting as a rejection rather than
// a truncation.
func ExampleEngine_ExtractContext() {
	cfg := gi.DefaultConfig()
	cfg.Limits.MaxArticleBytes = 32
	e, err := gi.New(cfg)
	if err != nil {
		panic(err)
	}
	_, err = e.ExtractContext(context.Background(), t38Article("a", gi.NFL,
		"Dolphins place Malik Washington on injured reserve",
		"The Miami Dolphins placed wide receiver Malik Washington on injured reserve.", t38Day))
	fmt.Println("limit exceeded:", errors.Is(err, gi.ErrLimitExceeded))
	// Output:
	// limit exceeded: true
}

// ExampleStoryReconcile shows an incremental workflow: story state is
// caller-owned, and reconciliation reports what changed between two states.
func ExampleStoryReconcile() {
	cfg := gi.DefaultConfig()
	e, _ := gi.New(cfg)
	f, _ := e.Extract(t38Article("a", gi.NFL, "Dolphins place Malik Washington on injured reserve",
		"The Miami Dolphins placed wide receiver Malik Washington on injured reserve.", t38Day))

	prev := gi.StoryState{}
	next, err := gi.StoryAdd(prev, f)
	if err != nil {
		panic(err)
	}
	delta := gi.StoryReconcile(cfg, prev, next)
	fmt.Println("merges:", len(delta.Merges), "splits:", len(delta.Splits))
	fmt.Println("clusters:", len(gi.StoryClusters(cfg, next).Clusters))
	// Output:
	// merges: 0 splits: 0
	// clusters: 1
}

// ExampleEngine_Group_crossLeague shows the cross-league policy: articles that
// resolve to teams in different competitions never merge, and the conflict is
// reported rather than silently absorbed.
func ExampleEngine_Group_crossLeague() {
	e, _ := gi.New(gi.DefaultConfig())
	nfl, _ := e.Extract(t38Article("nfl", gi.NFL, "Dolphins sign a receiver",
		"The Miami Dolphins signed wide receiver John Smith.", t38Day))
	ncaa, _ := e.Extract(t38Article("ncaa", gi.NCAA, "Hurricanes sign a receiver",
		"The Miami Hurricanes signed wide receiver John Smith.", t38Day))
	m := e.Match(nfl, ncaa)
	fmt.Println("decision:", m.Decision)
	tags := make([]string, 0, len(m.Diagnostics))
	for _, d := range m.Diagnostics {
		tags = append(tags, string(d.Code)+":"+d.Tag)
	}
	sort.Strings(tags)
	fmt.Println(tags)
	g := e.Group([]gi.Features{nfl, ncaa})
	fmt.Println("clusters:", len(g.Clusters))
	// Output:
	// decision: separate
	// [event_conflict:competition event_conflict:competition event_conflict:team event_conflict:team]
	// clusters: 2
}

// ExampleEngine_Provenance shows how a consumer pins the exact configuration
// and catalogues behind an answer.
func ExampleEngine_Provenance() {
	e, _ := gi.New(gi.DefaultConfig())
	p := e.Provenance()
	fmt.Println("config version:", p.ConfigVersion)
	fmt.Println("rules:", p.Rules, "teams:", p.Teams)
	fmt.Println("digest is 64 hex chars:", len(p.ConfigSHA256) == 64)
	// Output:
	// config version: 1
	// rules: 41 teams: 314
	// digest is 64 hex chars: true
}

// ExampleEngine_Diagnostics shows reading the evidence for a declined
// interpretation without ever receiving article text.
func ExampleEngine_Extract_diagnostics() {
	e, _ := gi.New(gi.DefaultConfig())
	f, _ := e.Extract(t38Article("a", gi.NCAA, "College football note",
		"The Lions signed quarterback John Smith.", t38Day))
	codes := make([]string, 0, len(f.Diagnostics))
	for _, d := range f.Diagnostics {
		codes = append(codes, string(d.Code))
	}
	sort.Strings(codes)
	fmt.Println(codes)
	fmt.Println("dropped:", f.DiagnosticsDropped)
	// Output:
	// [ambiguous_team_alias no_structured_event unresolved_team_reference]
	// dropped: 0
}
