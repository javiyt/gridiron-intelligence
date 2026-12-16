// phins-news-engine's integration with this library, using nothing but the
// public facade.
//
// The program demonstrates, in one run:
//
//   - two independently written adapters over the same feed converging on the
//     same articles and the same structured output;
//   - configuration injected by the consumer rather than baked into the library;
//   - structured, coded diagnostics collected from extraction, matching and
//     clustering;
//   - persistence the consumer performs itself, into a directory it owns.
//
// It writes data to stdout and diagnostics to stderr, and it touches no network:
// the feed is a literal, the store is a local file the caller names.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"time"

	gi "github.com/javiyt/gridiron-intelligence"
)

// feed is phins-news-engine's wire document. It is a literal because this
// program must run with the network off: a fixture that needs the internet is
// not a fixture.
const feed = `[
  {
    "guid": "pne-2",
    "league": "NFL",
    "headline": "Miami places Washington on the injured list",
    "standfirst": "",
    "body": "The Miami Dolphins placed wide receiver Malik Washington on injured reserve.",
    "published": "2026-12-02T02:20:00Z",
    "indexed": "2026-12-02T02:25:00Z",
    "event_day": "2026-12-02",
    "zone": "America/New_York"
  },
  {
    "guid": "pne-4",
    "league": "nfl",
    "headline": "Dolphins place Malik Washington on injured reserve",
    "standfirst": "",
    "body": "The Miami Dolphins placed wide receiver Malik Washington on injured reserve.",
    "published": "2026-12-03T07:10:00Z",
    "indexed": "2026-12-03T07:14:00Z",
    "event_day": "",
    "zone": "UTC"
  },
  {
    "guid": "pne-1",
    "league": "nfl",
    "headline": "Dolphins place Malik Washington on injured reserve",
    "standfirst": "Miami confirmed the move on Wednesday.",
    "body": "The Miami Dolphins placed wide receiver Malik Washington on injured reserve.",
    "published": "2026-12-02T01:10:00Z",
    "indexed": "2026-12-02T01:12:00Z",
    "event_day": "2026-12-02",
    "zone": "UTC"
  },
  {
    "guid": "pne-3",
    "league": "college",
    "headline": "Michigan adds safety Jordan Ellsworth in the transfer portal",
    "standfirst": "",
    "body": "Michigan added safety Jordan Ellsworth through the transfer portal.",
    "published": "2026-12-01T18:05:00Z",
    "indexed": "2026-12-01T18:09:00Z",
    "event_day": "",
    "zone": "America/Detroit"
  }
]`

// evidence is the document the program prints. The integration test decodes it
// field by field so a change points at the value that moved.
type evidence struct {
	ContractVersion string         `json:"contract_version"`
	ConfigVersion   string         `json:"config_version"`
	FeedStories     int            `json:"feed_stories"`
	Adapters        adapterSummary `json:"adapters"`
	Equivalence     equivalence    `json:"equivalence"`
	Structured      structured     `json:"structured"`
	Diagnostics     diagSummary    `json:"diagnostics"`
	Matching        matchingView   `json:"matching"`
	Injection       injection      `json:"config_injection"`
	Store           storeSummary   `json:"store"`
}

type adapterSummary struct {
	Streaming streamSummary `json:"streaming"`
	Batch     streamSummary `json:"batch"`
}

type streamSummary struct {
	Articles int      `json:"articles"`
	Refused  int      `json:"refused"`
	Order    []string `json:"order"`
}

// equivalence is what the two adapters have to agree on. Article equality is
// the strongest form: if two independently written mappers produce the same
// articles, everything downstream is the same by construction.
type equivalence struct {
	// The two adapters do not even visit the feed in the same order, so their
	// agreement is evidence about the library rather than about the fixture.
	StreamOrder        []string `json:"stream_order"`
	BatchOrder         []string `json:"batch_order"`
	OrdersDiffer       bool     `json:"orders_differ"`
	ArticlesIdentical  bool     `json:"articles_identical"`
	EventsIdentical    bool     `json:"events_identical"`
	DecisionsIdentical bool     `json:"decisions_identical"`
	ClustersIdentical  bool     `json:"clusters_identical"`
	DiagnosticsEqual   bool     `json:"diagnostics_identical"`
	Verdict            string   `json:"verdict"`
	Difference         string   `json:"difference"`
}

type structured struct {
	Articles  []articleView  `json:"articles"`
	Decisions []decisionView `json:"decisions"`
	Clusters  [][]string     `json:"clusters"`
	Partials  []string       `json:"partials"`
}

type articleView struct {
	ID          string `json:"id"`
	Competition string `json:"competition"`
	Events      int    `json:"events"`
	Action      string `json:"action,omitempty"`
	Team        string `json:"team,omitempty"`
	Person      string `json:"person,omitempty"`
	EventDate   string `json:"event_date,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

type decisionView struct {
	Pair     []string `json:"pair"`
	Decision string   `json:"decision"`
}

// matchingView records a property of the public API a migrating consumer has to
// know before it can index pairs: matching takes an ordered pair, so a consumer
// that enumerates pairs must decide whether the answer depends on the order.
// Measured here rather than asserted in prose.
type matchingView struct {
	Symmetric    bool     `json:"symmetric"`
	Forward      string   `json:"forward_decision"`
	Reverse      string   `json:"reverse_decision"`
	ArticleIDs   []string `json:"article_ids"`
	ReasonsMatch bool     `json:"reasons_match"`
}

type diagSummary struct {
	Codes         []string `json:"codes"`
	Dropped       int      `json:"dropped"`
	AllKnown      bool     `json:"all_codes_known"`
	LeaksFeedText bool     `json:"leaks_feed_text"`
	Count         int      `json:"count"`
}

type injection struct {
	Default  defaultView  `json:"default"`
	Injected injectedView `json:"injected"`
	Limits   limitView    `json:"tightened_limit"`
	Window   windowView   `json:"narrowed_window"`
}

type defaultView struct {
	// ConfigFieldVersion is what the caller's Config struct holds;
	// ConfigVersion is what the engine reports after resolving it. They differ,
	// and a consumer that records the wrong one stores a blank version next to
	// its results. That is a real finding from building a second consumer against
	// this API, and it is recorded rather than smoothed over.
	ConfigFieldVersion string `json:"config_field_version"`
	ConfigVersion      string `json:"config_version"`
	MaxFieldBytes      int    `json:"max_field_bytes"`
	WindowHours        int    `json:"window_hours"`
	LimitsAreBound     bool   `json:"limits_are_bounded"`
}

type injectedView struct {
	ConfigVersion string `json:"config_version"`
	MaxFieldBytes int    `json:"max_field_bytes"`
	WindowHours   int    `json:"window_hours"`
}

type limitView struct {
	Refused       bool   `json:"refused"`
	Field         string `json:"field"`
	LimitExceeded bool   `json:"limit_exceeded"`
	Reason        string `json:"reason"`
}

type windowView struct {
	DefaultDecision  string `json:"default_decision"`
	InjectedDecision string `json:"injected_decision"`
	Changed          bool   `json:"changed"`
}

type storeSummary struct {
	Written      bool `json:"written"`
	Bytes        int  `json:"bytes"`
	Entries      int  `json:"entries"`
	RoundTripped bool `json:"round_tripped"`
}

func main() {
	stories, err := decodeFeed(feed)
	if err != nil {
		fail("feed", err)
	}

	// Two adapters, one feed, one consumer. Adapter A streams; adapter B batches
	// and visits records in id order, so the two do not even agree on ordering.
	streaming := &classicAdapter{source: "phins-news-engine"}
	batch := &batchAdapter{source: "phins-news-engine"}

	streamArticles, err := streaming.run(stories)
	if err != nil {
		fail("streaming adapter", err)
	}
	batchArticles, err := batch.run(stories)
	if err != nil {
		fail("batch adapter", err)
	}

	cfg := gi.DefaultConfig()
	cfg.Limits = gi.DefaultLimits()

	streamRun, err := analyse(cfg, streamArticles)
	if err != nil {
		fail("analysing the streaming adapter", err)
	}
	batchRun, err := analyse(cfg, batchArticles)
	if err != nil {
		fail("analysing the batch adapter", err)
	}
	out := evidence{
		ContractVersion: gi.SupportedConfigVersion,
		ConfigVersion:   streamRun.engine.ConfigVersion(),
		FeedStories:     len(stories),
		Adapters: adapterSummary{
			Streaming: streamingSummary(streaming.dropped, streamArticles),
			Batch:     streamingSummary(batch.dropped, batchArticles),
		},
		Equivalence: compare(streamRun, batchRun, streamingSummary(streaming.dropped, streamArticles), streamingSummary(batch.dropped, batchArticles)),
		Structured:  streamRun.structured(),
		Diagnostics: diagnose(streamRun),
		Matching:    matching(streamRun),
		Injection:   inject(),
	}

	// Persistence is the consumer's: it writes a document it owns into a
	// directory the caller named, and reads it back to prove the round trip.
	dir := os.Getenv("PHINS_STORE")
	if dir == "" {
		fail("store", fmt.Errorf("set PHINS_STORE to the directory this consumer owns"))
	}
	target, err := newStore(dir)
	if err != nil {
		fail("store", err)
	}
	doc, err := buildDocument(out.ConfigVersion, streamArticles, streamRun.features, clusterIDs(streamRun.group))
	if err != nil {
		fail("store", err)
	}
	size, err := target.save(doc)
	if err != nil {
		fail("store", err)
	}
	again, err := target.load()
	if err != nil {
		fail("store", err)
	}
	out.Store = storeSummary{
		Written:      true,
		Bytes:        size,
		Entries:      len(again.Entries),
		RoundTripped: reflect.DeepEqual(doc.Entries, again.Entries) && reflect.DeepEqual(doc.Clusters, again.Clusters),
	}

	emit(out)
}

// run is one adapter's articles plus everything the engine produced from them.
type run struct {
	engine    *gi.Engine
	articles  []gi.Article
	features  []gi.Features
	group     gi.StoryGroup
	decisions []decisionView
}

// analyse extracts, groups and matches one adapter's articles. Both adapters go
// through this same function, so any difference in the output is a difference
// caused by the adapters and not by the harness.
func analyse(cfg gi.Config, articles []gi.Article) (run, error) {
	engine, err := gi.New(cfg)
	if err != nil {
		return run{}, fmt.Errorf("building the engine: %w", err)
	}
	features := make([]gi.Features, 0, len(articles))
	for _, article := range articles {
		f, err := engine.Extract(article)
		if err != nil {
			return run{}, fmt.Errorf("extracting %s: %w", article.ID, err)
		}
		features = append(features, f)
	}

	r := run{engine: engine, articles: articles, features: features, group: engine.Group(features)}

	// Every unordered pair, so the equivalence check covers matching and not
	// only extraction and clustering. The pair is recorded with its ids sorted,
	// because matching is symmetric and the two adapters hand the engine the
	// same articles in different orders.
	for i := 0; i < len(features); i++ {
		for j := i + 1; j < len(features); j++ {
			pair := []string{features[i].Article.ID, features[j].Article.ID}
			sort.Strings(pair)
			r.decisions = append(r.decisions, decisionView{
				Pair:     pair,
				Decision: string(engine.Match(features[i], features[j]).Decision),
			})
		}
	}
	sort.Slice(r.decisions, func(i, j int) bool {
		return r.decisions[i].Pair[0]+r.decisions[i].Pair[1] < r.decisions[j].Pair[0]+r.decisions[j].Pair[1]
	})
	return r, nil
}

func (r run) structured() structured {
	out := structured{Articles: []articleView{}, Decisions: r.decisions, Clusters: [][]string{}, Partials: []string{}}
	byID := make(map[string]gi.Features, len(r.features))
	for _, f := range r.features {
		byID[f.Article.ID] = f
	}
	for _, article := range r.articles {
		view := articleView{ID: article.ID, Competition: string(article.Competition)}
		if f, ok := byID[article.ID]; ok {
			view.Events = len(f.Events)
			if len(f.Events) > 0 {
				event := f.Events[0]
				view.Action = string(event.Action)
				view.Team = string(event.Team)
				view.Person = event.Person.Name
				view.EventDate = event.EventDate
				if key, ok := gi.Fingerprint(event); ok {
					view.Fingerprint = key
				}
			}
		}
		out.Articles = append(out.Articles, view)
	}
	for _, cluster := range r.group.Clusters {
		out.Clusters = append(out.Clusters, memberIDs(cluster))
	}
	for _, partial := range r.group.Partials {
		out.Partials = append(out.Partials, fmt.Sprintf("%s|%s|%s", partial.A, partial.B, partial.Decision))
	}
	return out
}

// clusterIDs flattens a grouping into article ids per cluster, which is what the
// consumer stores. Note the shape mismatch this has to absorb: Engine.Group
// returns StoryCluster values with an id and per-member reasons, while
// Engine.Cluster returns bare [][]Features. Two names for one idea is an API gap
// a second consumer feels immediately; it is recorded rather than papered over.
func clusterIDs(g gi.StoryGroup) [][]string {
	out := make([][]string, 0, len(g.Clusters))
	for _, cluster := range g.Clusters {
		ids := make([]string, 0, len(cluster.Members))
		for _, member := range cluster.Members {
			ids = append(ids, member.ArticleID)
		}
		out = append(out, ids)
	}
	return out
}

// compare answers the ticket's edge case directly: same input events through two
// consumer adapters must yield equivalent structured output.
func compare(a, b run, sa, sb streamSummary) equivalence {
	e := equivalence{
		// Everything below is compared by identifier rather than by position,
		// because the adapters disagree about ordering by design and ordering is
		// the consumer's business, not the library's.
		ArticlesIdentical:  articlesEqual(a.articles, b.articles),
		EventsIdentical:    eventsEqual(indexByID(a.features), indexByID(b.features)),
		DecisionsIdentical: reflect.DeepEqual(decisionMap(a.decisions), decisionMap(b.decisions)),
		ClustersIdentical:  clustersEqual(clusterIDs(a.group), clusterIDs(b.group)),
		DiagnosticsEqual:   codesEqual(a, b),
		StreamOrder:        sa.Order,
		BatchOrder:         sb.Order,
		Verdict:            "divergent",
	}
	e.OrdersDiffer = !reflect.DeepEqual(sa.Order, sb.Order)
	switch {
	case e.ArticlesIdentical && e.EventsIdentical && e.DecisionsIdentical && e.ClustersIdentical && e.DiagnosticsEqual:
		e.Verdict = "equivalent"
	case !e.ArticlesIdentical:
		e.Difference = "the two adapters produced different articles"
	case !e.EventsIdentical:
		e.Difference = "the two adapters produced articles that extract differently"
	case !e.DecisionsIdentical:
		e.Difference = "the two adapters produced articles that match differently"
	case !e.ClustersIdentical:
		e.Difference = "the two adapters clustered differently"
	default:
		e.Difference = "the two adapters reported different diagnostics"
	}
	return e
}

// indexByID keys features by article id, so a comparison never depends on the
// order the adapter happened to produce them in.
func indexByID(features []gi.Features) map[string]gi.Features {
	out := make(map[string]gi.Features, len(features))
	for _, f := range features {
		out[f.Article.ID] = f
	}
	return out
}

// articlesEqual compares two adapters' articles by identifier. Position is not
// part of the contract: the library normalises order internally, and a consumer
// is free to feed it whatever order its pipeline produces.
func articlesEqual(a, b []gi.Article) bool {
	if len(a) != len(b) {
		return false
	}
	seen := make(map[string]gi.Article, len(b))
	for _, article := range b {
		seen[article.ID] = article
	}
	for _, article := range a {
		other, ok := seen[article.ID]
		if !ok || !reflect.DeepEqual(article, other) {
			return false
		}
	}
	return true
}

// decisionMap keys decisions by the article pair they describe.
func decisionMap(decisions []decisionView) map[string]string {
	out := make(map[string]string, len(decisions))
	for _, d := range decisions {
		out[d.Pair[0]+"|"+d.Pair[1]] = d.Decision
	}
	return out
}

// eventsEqual compares the extracted events by their observable fields rather
// than by struct equality, so two adapters that differ only in unexported
// bookkeeping still count as equivalent.
func eventsEqual(a, b map[string]gi.Features) bool {
	if len(a) != len(b) {
		return false
	}
	for id, left := range a {
		right, ok := b[id]
		if !ok || len(left.Events) != len(right.Events) {
			return false
		}
		for j := range left.Events {
			x, y := left.Events[j], right.Events[j]
			if x.Action != y.Action || x.Team != y.Team || x.Person.Name != y.Person.Name || x.EventDate != y.EventDate {
				return false
			}
		}
	}
	return true
}

func clustersEqual(a, b [][]string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !reflect.DeepEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

func codesEqual(a, b run) bool {
	return reflect.DeepEqual(codesOf(a), codesOf(b))
}

func codesOf(r run) []string {
	seen := map[string]bool{}
	codes := []string{}
	add := func(list []gi.DiagnosticCode) {
		for _, code := range list {
			if !seen[string(code)] {
				seen[string(code)] = true
				codes = append(codes, string(code))
			}
		}
	}
	for _, f := range r.features {
		for _, d := range f.Diagnostics {
			add([]gi.DiagnosticCode{d.Code})
		}
	}
	for _, d := range r.group.Diagnostics {
		add([]gi.DiagnosticCode{d.Code})
	}
	sort.Strings(codes)
	return codes
}

func memberIDs(cluster gi.StoryCluster) []string {
	ids := make([]string, 0, len(cluster.Members))
	for _, member := range cluster.Members {
		ids = append(ids, member.ArticleID)
	}
	return ids
}

// diagnose summarises the structured evidence one run produced.
func diagnose(r run) diagSummary {
	out := diagSummary{Codes: codesOf(r), AllKnown: true}
	known := make(map[string]bool, len(gi.DiagnosticCodes()))
	for _, code := range gi.DiagnosticCodes() {
		known[string(code)] = true
	}
	for _, code := range out.Codes {
		if !known[code] {
			out.AllKnown = false
		}
	}
	for _, f := range r.features {
		out.Dropped += f.DiagnosticsDropped
		out.Count += len(f.Diagnostics)
	}
	out.Count += len(r.group.Diagnostics)
	// A diagnostic is allowed to name an identifier, a position or a count. It
	// is never allowed to carry article text, so every body in the feed is
	// checked against every message.
	for _, story := range feedStories() {
		if len(story.Body) < 24 {
			continue
		}
		for _, f := range r.features {
			for _, d := range f.Diagnostics {
				if strings.Contains(d.Message, story.Body) || strings.Contains(d.Message, story.Headline) {
					out.LeaksFeedText = true
				}
			}
		}
	}
	for _, d := range r.group.Diagnostics {
		if strings.Contains(d.Message, "Malik") || strings.Contains(d.Message, "Washington") {
			out.LeaksFeedText = true
		}
	}
	return out
}

// matching measures whether Match(a, b) and Match(b, a) agree. A consumer that
// stores one decision per article pair cannot record an order-sensitive answer,
// so this is checked rather than assumed.
func matching(r run) matchingView {
	if len(r.features) < 2 {
		return matchingView{ArticleIDs: []string{}}
	}
	// The strongest pair in the batch, not the first one: symmetry between two
	// articles that are trivially separate proves nothing, so the pair that
	// actually agrees is the one worth measuring.
	a, b := r.features[0], r.features[1]
	for i := 0; i < len(r.features); i++ {
		for j := i + 1; j < len(r.features); j++ {
			if decisionStrength(r.engine.Match(r.features[i], r.features[j]).Decision) > decisionStrength(r.engine.Match(a, b).Decision) {
				a, b = r.features[i], r.features[j]
			}
		}
	}
	forward := r.engine.Match(a, b)
	reverse := r.engine.Match(b, a)
	return matchingView{
		Symmetric:    forward.Decision == reverse.Decision,
		Forward:      string(forward.Decision),
		Reverse:      string(reverse.Decision),
		ArticleIDs:   []string{a.Article.ID, b.Article.ID},
		ReasonsMatch: reflect.DeepEqual(forward.Reasons, reverse.Reasons),
	}
}

// decisionStrength orders the decisions so the strongest pair can be found. A
// decision the engine does not know scores below every decision it does.
func decisionStrength(d gi.Decision) int {
	switch d {
	case gi.Duplicate:
		return 5
	case gi.SameStory:
		return 4
	case gi.Related:
		return 3
	case gi.Candidate:
		return 2
	case gi.Separate:
		return 1
	default:
		return 0
	}
}

func feedStories() []Story {
	stories, err := decodeFeed(feed)
	if err != nil {
		return nil
	}
	return stories
}

// inject demonstrates configuration reaching the engine from the consumer: a
// tightened field limit is refused at the engine boundary rather than worked
// around, and a narrowed publication window changes a decision.
func inject() injection {
	base := gi.DefaultConfig()
	base.Limits = gi.DefaultLimits()
	defaultEngine, err := gi.New(base)
	if err != nil {
		fail("default configuration", err)
	}

	out := injection{
		Default: defaultView{
			ConfigFieldVersion: base.ConfigVersion,
			ConfigVersion:      defaultEngine.ConfigVersion(),
			MaxFieldBytes:      base.Limits.MaxFieldBytes,
			WindowHours:        base.WindowHours,
			LimitsAreBound:     base.Limits.MaxFieldBytes > 0 && base.Limits.MaxBatchArticles > 0 && base.Limits.MaxEvents > 0,
		},
	}

	// A tighter limit: the consumer asks the engine to refuse anything with a
	// field over 16 bytes. The engine refuses it, and says which limit fired.
	tight := base
	tight.Limits = gi.DefaultLimits()
	tight.Limits.MaxFieldBytes = 16
	tightEngine, err := gi.New(tight)
	if err != nil {
		fail("injected configuration", err)
	}
	out.Limits = limitView{}
	_, err = tightEngine.Extract(gi.Article{
		ID:          "pne-inject",
		Competition: gi.NFL,
		Title:       "Dolphins roster move",
		Content:     "The Miami Dolphins placed wide receiver Malik Washington on injured reserve.",
		PublishedAt: mustTime("2026-12-02T01:10:00Z"),
		EventDate:   "2026-12-02",
	})
	switch typed := err.(type) {
	case nil:
		out.Limits.Refused = false
		out.Limits.Reason = "the tightened limit was ignored"
	case *gi.ValidationError:
		out.Limits.Refused = true
		out.Limits.Field = typed.Field
		out.Limits.LimitExceeded = errors.Is(typed.Cause, gi.ErrLimitExceeded)
		out.Limits.Reason = typed.Error()
	default:
		out.Limits.Refused = true
		out.Limits.Reason = err.Error()
	}

	// A narrower publication window. The same two records that the default
	// window lets pair up are refused by a one-hour window, which is what
	// config injection has to mean: the consumer's configuration changes the
	// result, visibly, without the library being rebuilt.
	narrow := base
	narrow.WindowHours = 1
	out.Window = windowView{}
	pair := []gi.Article{
		{ID: "w1", Competition: gi.NFL, Title: "Dolphins place Malik Washington on injured reserve",
			Content:     "The Miami Dolphins placed wide receiver Malik Washington on injured reserve.",
			PublishedAt: mustTime("2026-12-02T01:10:00Z")},
		{ID: "w2", Competition: gi.NFL, Title: "Miami places Washington on the injured list",
			Content:     "The Miami Dolphins placed wide receiver Malik Washington on injured reserve.",
			PublishedAt: mustTime("2026-12-03T07:10:00Z")},
	}
	out.Window = windowView{}
	for _, spec := range []struct {
		cfg  gi.Config
		into *string
	}{{base, &out.Window.DefaultDecision}, {narrow, &out.Window.InjectedDecision}} {
		engine, err := gi.New(spec.cfg)
		if err != nil {
			fail("injected configuration", err)
		}
		features := make([]gi.Features, 0, len(pair))
		for _, article := range pair {
			f, err := engine.Extract(article)
			if err != nil {
				fail("injected configuration", err)
			}
			features = append(features, f)
		}
		*spec.into = string(engine.Match(features[0], features[1]).Decision)
	}
	out.Window.Changed = out.Window.DefaultDecision != out.Window.InjectedDecision

	out.Injected = injectedView{
		ConfigVersion: tight.ConfigVersion,
		MaxFieldBytes: tight.Limits.MaxFieldBytes,
		WindowHours:   narrow.WindowHours,
	}
	return out
}

func streamingSummary(refused []string, articles []gi.Article) streamSummary {
	order := make([]string, 0, len(articles))
	for _, article := range articles {
		order = append(order, article.ID)
	}
	return streamSummary{Articles: len(articles), Refused: len(refused), Order: order}
}

func mustTime(value string) time.Time {
	at, err := time.Parse(time.RFC3339, value)
	if err != nil {
		fail("time", err)
	}
	return at.UTC()
}

func emit(out evidence) {
	body, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		fail("marshal", err)
	}
	fmt.Println(string(body))
}

func fail(stage string, err error) {
	fmt.Fprintf(os.Stderr, "%s: %v\n", stage, err)
	os.Exit(1)
}
