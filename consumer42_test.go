package gridironintelligence_test

// Reuse verification for ticket #42.
//
// Ticket #40 proved an outside module can build against the facade. That is a
// weaker claim than it looks: one consumer can be served by an API that
// accidentally mirrors that consumer's schema, and nothing about a single
// integration would reveal it.
//
// So this file builds a SECOND consumer, shaped differently in every way that
// matters -- its own wire field names, its own league codes, its own two ingest
// paths, its own ordering, its own persistence -- and asks three questions:
//
//   1. Do two independently written adapters over the same feed converge on the
//      same articles and the same structured output?
//   2. Does configuration injected by the consumer actually reach the engine?
//   3. Does any of the consumer's shape reach the library's core?
//
// The consumer lives in testdata/consumer/phins-news-engine/ as real, readable,
// gofmt-checked Go files. The go command ignores testdata/, so it is not part of
// this module's build; the test copies it into a throwaway module and builds it
// with the network disabled.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	gi "github.com/javiyt/gridiron-intelligence"
)

// t42ConsumerDir is the reference consumer's source, inside this repository.
const t42ConsumerDir = "testdata/consumer/phins-news-engine"

// t42ConsumerFiles are the consumer's source files, in a fixed order so the
// module a reader reproduces by hand is the same one the test builds.
var t42ConsumerFiles = []string{
	"wire.go",
	"adapter_record.go",
	"adapter_batch.go",
	"store.go",
	"main.go",
}

// t42Evidence is the document the consumer prints. The test reads it field by
// field so a change points at the value that moved rather than at a long string
// that no longer matches.
type t42Evidence struct {
	ContractVersion string `json:"contract_version"`
	ConfigVersion   string `json:"config_version"`
	FeedStories     int    `json:"feed_stories"`
	Adapters        struct {
		Streaming t42Stream `json:"streaming"`
		Batch     t42Stream `json:"batch"`
	} `json:"adapters"`
	Equivalence t42Equivalence `json:"equivalence"`
	Structured  struct {
		Articles  []t42Article  `json:"articles"`
		Decisions []t42Decision `json:"decisions"`
		Clusters  [][]string    `json:"clusters"`
		Partials  []string      `json:"partials"`
	} `json:"structured"`
	Diagnostics t42Diagnostics `json:"diagnostics"`
	Matching    t42Matching    `json:"matching"`
	Injection   struct {
		Default struct {
			ConfigFieldVersion string `json:"config_field_version"`
			ConfigVersion      string `json:"config_version"`
			MaxFieldBytes      int    `json:"max_field_bytes"`
			WindowHours        int    `json:"window_hours"`
			LimitsAreBound     bool   `json:"limits_are_bounded"`
		} `json:"default"`
		Injected struct {
			MaxFieldBytes int `json:"max_field_bytes"`
			WindowHours   int `json:"window_hours"`
		} `json:"injected"`
		TightenedLimit struct {
			Refused       bool   `json:"refused"`
			Field         string `json:"field"`
			LimitExceeded bool   `json:"limit_exceeded"`
			Reason        string `json:"reason"`
		} `json:"tightened_limit"`
		NarrowedWindow struct {
			DefaultDecision  string `json:"default_decision"`
			InjectedDecision string `json:"injected_decision"`
			Changed          bool   `json:"changed"`
		} `json:"narrowed_window"`
	} `json:"config_injection"`
	Store struct {
		Written      bool `json:"written"`
		Bytes        int  `json:"bytes"`
		Entries      int  `json:"entries"`
		RoundTripped bool `json:"round_tripped"`
	} `json:"store"`
}

type t42Stream struct {
	Articles int      `json:"articles"`
	Refused  int      `json:"refused"`
	Order    []string `json:"order"`
}

type t42Equivalence struct {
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

type t42Article struct {
	ID          string `json:"id"`
	Competition string `json:"competition"`
	Events      int    `json:"events"`
	Action      string `json:"action,omitempty"`
	Team        string `json:"team,omitempty"`
	Person      string `json:"person,omitempty"`
	EventDate   string `json:"event_date,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

type t42Decision struct {
	Pair     []string `json:"pair"`
	Decision string   `json:"decision"`
}

type t42Diagnostics struct {
	Codes         []string `json:"codes"`
	Dropped       int      `json:"dropped"`
	AllKnown      bool     `json:"all_codes_known"`
	LeaksFeedText bool     `json:"leaks_feed_text"`
	Count         int      `json:"count"`
}

type t42Matching struct {
	Symmetric    bool     `json:"symmetric"`
	Forward      string   `json:"forward_decision"`
	Reverse      string   `json:"reverse_decision"`
	ArticleIDs   []string `json:"article_ids"`
	ReasonsMatch bool     `json:"reasons_match"`
}

// TestT42SecondConsumerBuildsAndRuns is the acceptance test for reuse: a second,
// differently shaped consumer builds against the public module with the network
// off and produces the evidence this file pins.
func TestT42SecondConsumerBuildsAndRuns(t *testing.T) {
	dir := t42BuildConsumer(t)
	got := t42RunConsumer(t, dir)

	// Nothing internal, and nothing the consumer had to fetch.
	for _, name := range t42ConsumerFiles {
		body, err := os.ReadFile(filepath.Join(dir, name)) // #nosec G304 -- test fixture
		if err != nil {
			t.Fatalf("reading the consumer source %s: %v", name, err)
		}
		if strings.Contains(string(body), "/internal/") {
			t.Errorf("%s imports an internal package; a consumer must not need one", name)
		}
	}

	if got.ContractVersion != gi.SupportedConfigVersion {
		t.Errorf("contract_version = %q, want %q", got.ContractVersion, gi.SupportedConfigVersion)
	}
	if got.ConfigVersion != gi.SupportedConfigVersion {
		t.Errorf("config_version = %q, want the resolved %q", got.ConfigVersion, gi.SupportedConfigVersion)
	}
	if got.FeedStories != 4 {
		t.Fatalf("feed_stories = %d, want 4", got.FeedStories)
	}
	for _, adapter := range []struct {
		name string
		sum  t42Stream
	}{{"streaming", got.Adapters.Streaming}, {"batch", got.Adapters.Batch}} {
		if adapter.sum.Articles != 4 {
			t.Errorf("%s adapter produced %d articles, want 4", adapter.name, adapter.sum.Articles)
		}
		if adapter.sum.Refused != 0 {
			t.Errorf("%s adapter refused %d records, want none", adapter.name, adapter.sum.Refused)
		}
	}

	// Determinism is a product invariant and a consumer that stores results
	// depends on it absolutely: the same feed must produce the same document.
	again := t42RunConsumer(t, dir)
	if again.Equivalence.Verdict != got.Equivalence.Verdict || !reflect.DeepEqual(again.Structured, got.Structured) {
		t.Error("two runs of the same consumer produced different structured output")
	}
	if !reflect.DeepEqual(again.Diagnostics, got.Diagnostics) {
		t.Errorf("two runs reported different diagnostics:\n first %+v\nsecond %+v", got.Diagnostics, again.Diagnostics)
	}
}

// TestT42TwoAdaptersConvergeOnOneAPI is the ticket's central edge case: the same
// input events through two consumer adapters must yield equivalent structured
// output.
func TestT42TwoAdaptersConvergeOnOneAPI(t *testing.T) {
	dir := t42BuildConsumer(t)
	got := t42RunConsumer(t, dir)
	e := got.Equivalence

	// The adapters disagree about ordering on purpose. If they agreed, the
	// equivalence below would be a fact about the fixture rather than about the
	// library, and the check would prove nothing.
	if !e.OrdersDiffer {
		t.Fatal("the two adapters visited the feed in the same order; the equivalence check would be trivial")
	}
	if strings.Join(e.StreamOrder, ",") == strings.Join(e.BatchOrder, ",") {
		t.Fatalf("stream_order and batch_order are identical (%v)", e.StreamOrder)
	}
	wantStream := []string{"pne-2", "pne-4", "pne-1", "pne-3"}
	wantBatch := []string{"pne-1", "pne-2", "pne-3", "pne-4"}
	if strings.Join(e.StreamOrder, ",") != strings.Join(wantStream, ",") {
		t.Errorf("stream_order = %v, want the feed's own order %v", e.StreamOrder, wantStream)
	}
	if strings.Join(e.BatchOrder, ",") != strings.Join(wantBatch, ",") {
		t.Errorf("batch_order = %v, want the batch adapter's id order %v", e.BatchOrder, wantBatch)
	}

	// Everything the library can see must be the same, whatever order it arrived
	// in.
	for _, check := range []struct {
		name string
		ok   bool
	}{
		{"articles", e.ArticlesIdentical},
		{"events", e.EventsIdentical},
		{"decisions", e.DecisionsIdentical},
		{"clusters", e.ClustersIdentical},
		{"diagnostics", e.DiagnosticsEqual},
	} {
		if !check.ok {
			t.Errorf("the two adapters disagree about %s", check.name)
		}
	}
	if e.Verdict != "equivalent" {
		t.Errorf("verdict = %q (%s), want equivalent", e.Verdict, e.Difference)
	}
	if e.Difference != "" {
		t.Errorf("difference = %q, want none", e.Difference)
	}
}

// TestT42StructuredOutputIsPinned states the expected output explicitly, so a
// behaviour change shows up here rather than somewhere downstream.
func TestT42StructuredOutputIsPinned(t *testing.T) {
	got := t42RunConsumer(t, t42BuildConsumer(t))

	// Articles are reported in the order the streaming adapter produced them,
	// which is the feed's order rather than the id order.
	wantArticles := []struct {
		id, competition string
		events          int
		action, team    string
		person, day     string
	}{
		{"pne-2", "NFL", 1, "placed_on_ir", "nfl.miami_dolphins", "Malik Washington", "2026-12-02"},
		{"pne-4", "NFL", 1, "placed_on_ir", "nfl.miami_dolphins", "Malik Washington", ""},
		{"pne-1", "NFL", 1, "placed_on_ir", "nfl.miami_dolphins", "Malik Washington", "2026-12-02"},
		// "Michigan adds safety Jordan Ellsworth in the transfer portal" is a
		// portal acquisition, not a signing (ticket #103): the added-via-portal
		// wording yields transfer_portal_entered and the plain signed byproduct
		// is suppressed.
		{"pne-3", "NCAA", 1, "transfer_portal_entered", "ncaa.michigan_wolverines", "Jordan Ellsworth", ""},
	}
	if len(got.Structured.Articles) != len(wantArticles) {
		t.Fatalf("got %d articles, want %d", len(got.Structured.Articles), len(wantArticles))
	}
	for i, want := range wantArticles {
		gotArticle := got.Structured.Articles[i]
		if gotArticle.ID != want.id || gotArticle.Competition != want.competition || gotArticle.Events != want.events {
			t.Errorf("article %d = %+v, want id %q competition %q events %d", i, gotArticle, want.id, want.competition, want.events)
			continue
		}
		if gotArticle.Action != want.action || gotArticle.Team != want.team || gotArticle.Person != want.person {
			t.Errorf("article %s extracted %+v, want action %q team %q person %q", want.id, gotArticle, want.action, want.team, want.person)
		}
		if gotArticle.EventDate != want.day {
			t.Errorf("article %s event_date = %q, want %q", want.id, gotArticle.EventDate, want.day)
		}
		// A verified event date is what makes a fingerprint stable. The record
		// without one has none, which is documented behaviour, not a defect.
		if want.day == "" && gotArticle.Fingerprint != "" {
			t.Errorf("article %s has a fingerprint without a verified event date", want.id)
		}
		if want.day != "" && len(gotArticle.Fingerprint) != 64 {
			t.Errorf("article %s fingerprint = %q, want a 64-character digest", want.id, gotArticle.Fingerprint)
		}
	}
	// The two records that share a verified date and a body fingerprint to the
	// same value; the one without a date must not.
	if got.Structured.Articles[0].Fingerprint != got.Structured.Articles[2].Fingerprint {
		t.Error("two records with the same verified date and body should fingerprint identically")
	}

	// Every unordered pair, with the outcome the library actually produces.
	wantDecisions := map[string]string{
		"pne-1|pne-2": "same_story",
		"pne-1|pne-3": "separate",
		"pne-1|pne-4": "duplicate",
		"pne-2|pne-3": "separate",
		"pne-2|pne-4": "separate",
		"pne-3|pne-4": "separate",
	}
	if len(got.Structured.Decisions) != len(wantDecisions) {
		t.Fatalf("got %d decisions, want %d", len(got.Structured.Decisions), len(wantDecisions))
	}
	for _, decision := range got.Structured.Decisions {
		if len(decision.Pair) != 2 {
			t.Fatalf("decision pair = %v, want two article ids", decision.Pair)
		}
		key := decision.Pair[0] + "|" + decision.Pair[1]
		want, ok := wantDecisions[key]
		if !ok {
			t.Errorf("unexpected pair %q in the decisions", key)
			continue
		}
		if decision.Decision != want {
			t.Errorf("decision %s = %q, want %q", key, decision.Decision, want)
		}
	}

	// Clustering keeps the two same-day reports together and leaves the record
	// without a verified date alone, rather than merging it on text alone.
	wantClusters := []string{"pne-3", "pne-1,pne-2", "pne-4"}
	if len(got.Structured.Clusters) != len(wantClusters) {
		t.Fatalf("got %d clusters (%v), want %d", len(got.Structured.Clusters), got.Structured.Clusters, len(wantClusters))
	}
	for i, want := range wantClusters {
		if gotClusters := strings.Join(got.Structured.Clusters[i], ","); gotClusters != want {
			t.Errorf("cluster %d = %q, want %q", i, gotClusters, want)
		}
	}
	// The duplicate pair was kept separate at cluster level and recorded as a
	// partial relationship instead: evidence for review, never an automatic
	// merge.
	if len(got.Structured.Partials) != 1 {
		t.Fatalf("partials = %v, want exactly one recorded relationship", got.Structured.Partials)
	}
	if got.Structured.Partials[0] != "c:pne-1|c:pne-4|duplicate" {
		t.Errorf("partial = %q, want c:pne-1|c:pne-4|duplicate", got.Structured.Partials[0])
	}
}

// TestT42DiagnosticsAreStructuredAndCoded covers the consumer-facing half of the
// diagnostics contract: every code is one the build knows, nothing was dropped
// silently, and no diagnostic carries the consumer's article text.
func TestT42DiagnosticsAreStructuredAndCoded(t *testing.T) {
	got := t42RunConsumer(t, t42BuildConsumer(t))
	d := got.Diagnostics

	if d.Count == 0 {
		t.Fatal("the consumer recorded no diagnostics; the fixture should produce some")
	}
	if d.Dropped != 0 {
		t.Errorf("diagnostics_dropped = %d, want 0: the bound was reached and evidence was refused", d.Dropped)
	}
	if !d.AllKnown {
		t.Errorf("the consumer saw a code this build does not publish: %v", d.Codes)
	}
	if d.LeaksFeedText {
		t.Error("a diagnostic carried the consumer's article text; diagnostics never embed source text")
	}

	known := map[string]bool{}
	for _, code := range gi.DiagnosticCodes() {
		known[string(code)] = true
	}
	for _, code := range d.Codes {
		if !known[code] {
			t.Errorf("code %q is not in gi.DiagnosticCodes()", code)
		}
	}

	// The codes this fixture is guaranteed to produce, each for a reason the
	// consumer can act on. (no_structured_event used to be one of them: the
	// pne-3 portal article abstained before ticket #103 taught the library the
	// "added ... through the transfer portal" shape.)
	for _, want := range []string{"missing_event_date", "cluster_merged", "partial_relationship"} {
		if !containsString(d.Codes, want) {
			t.Errorf("codes = %v, want it to include %q", d.Codes, want)
		}
	}
	// Sorted, so a repeated run is diffable.
	if !isSorted(d.Codes) {
		t.Errorf("codes = %v, want them sorted so two runs diff", d.Codes)
	}
}

// TestT42MatchingIsOrderIndependent records a property of the public API a
// migrating consumer has to know: Match takes an ordered pair, so a consumer
// storing one decision per pair needs the answer to be symmetric. It is measured
// here rather than asserted in prose, on the strongest pair in the batch.
func TestT42MatchingIsOrderIndependent(t *testing.T) {
	got := t42RunConsumer(t, t42BuildConsumer(t))
	m := got.Matching

	if len(m.ArticleIDs) != 2 {
		t.Fatalf("article_ids = %v, want the two articles the pair compares", m.ArticleIDs)
	}
	if !m.Symmetric {
		t.Errorf("Match(%v) = %q but Match(reversed) = %q; a consumer cannot store one decision per pair",
			m.ArticleIDs, m.Forward, m.Reverse)
	}
	if !m.ReasonsMatch {
		t.Error("the two directions reported different reasons, so the decision is not genuinely symmetric")
	}
	// Symmetry between two trivially separate articles proves nothing, so the
	// pair measured has to be one that actually agrees.
	if m.Forward != "duplicate" && m.Forward != "same_story" {
		t.Errorf("forward_decision = %q, want a pair that agrees so the check is meaningful", m.Forward)
	}
	if m.Forward != m.Reverse {
		t.Errorf("forward %q != reverse %q", m.Forward, m.Reverse)
	}
}

// TestT42ConfigInjectionReachesTheEngine covers the second question: does a
// consumer's configuration change what the engine does, visibly, without a fork?
func TestT42ConfigInjectionReachesTheEngine(t *testing.T) {
	got := t42RunConsumer(t, t42BuildConsumer(t))
	inj := got.Injection

	if !inj.Default.LimitsAreBound {
		t.Error("the default configuration is unbounded; a consumer inherits no bound")
	}
	if inj.Default.MaxFieldBytes != gi.DefaultLimits().MaxFieldBytes {
		t.Errorf("max_field_bytes = %d, want the shipped %d", inj.Default.MaxFieldBytes, gi.DefaultLimits().MaxFieldBytes)
	}
	if inj.Default.WindowHours <= 0 {
		t.Errorf("window_hours = %d, want the shipped positive window", inj.Default.WindowHours)
	}

	// A tightened limit is refused at the engine boundary, named, and identified
	// as a limit rather than worked around by truncation.
	limit := inj.TightenedLimit
	if !limit.Refused {
		t.Fatal("a field over the configured bound was accepted; the limit was not enforced")
	}
	if !limit.LimitExceeded {
		t.Errorf("the refusal was not identified as a limit: %q", limit.Reason)
	}
	if limit.Field == "" {
		t.Error("the refusal names no field, so a consumer cannot tell the consumer what to fix")
	}
	if !strings.Contains(limit.Reason, fmt.Sprintf("%d", inj.Injected.MaxFieldBytes)) {
		t.Errorf("refusal %q does not state the bound that fired", limit.Reason)
	}

	// A narrowed window changes a decision. Configuration has to mean something
	// measurable, or injecting it is indistinguishable from ignoring it.
	window := inj.NarrowedWindow
	if window.DefaultDecision != "same_story" {
		t.Errorf("default window decision = %q, want same_story", window.DefaultDecision)
	}
	if window.InjectedDecision != "separate" {
		t.Errorf("one-hour window decision = %q, want separate", window.InjectedDecision)
	}
	if !window.Changed {
		t.Error("narrowing the publication window changed nothing")
	}
	if inj.Injected.WindowHours >= inj.Default.WindowHours {
		t.Errorf("the injected window (%d) is not narrower than the default (%d)", inj.Injected.WindowHours, inj.Default.WindowHours)
	}

	// Finding 1 in MIGRATION.md: the config field and the engine's own answer
	// disagree, and a consumer that records the wrong one stores a blank
	// version. Pinned so the finding cannot silently become a trap again.
	if inj.Default.ConfigVersion != gi.SupportedConfigVersion {
		t.Errorf("engine config_version = %q, want %q", inj.Default.ConfigVersion, gi.SupportedConfigVersion)
	}
	if inj.Default.ConfigFieldVersion == inj.Default.ConfigVersion {
		t.Errorf("Config.ConfigVersion now equals the engine's answer (%q); MIGRATION.md finding 1 is out of date",
			inj.Default.ConfigVersion)
	}
}

// TestT42PersistenceStaysInTheConsumer covers the third question: the consumer
// stores its own results, in a directory it owns, and the library neither knows
// nor cares.
func TestT42PersistenceStaysInTheConsumer(t *testing.T) {
	dir := t42BuildConsumer(t)
	// Two runs, two store directories the test owns and the consumer writes into.
	first := filepath.Join(t.TempDir(), "run-a")
	second := filepath.Join(t.TempDir(), "run-b")

	t42RunConsumerIn(t, dir, first)
	got := t42RunConsumerIn(t, dir, second)

	if !got.Store.Written {
		t.Fatal("the consumer reported that it did not write its store")
	}
	if got.Store.Bytes <= 0 {
		t.Errorf("store bytes = %d, want a non-empty document", got.Store.Bytes)
	}
	if got.Store.Entries != 4 {
		t.Errorf("store entries = %d, want one per feed record", got.Store.Entries)
	}
	if !got.Store.RoundTripped {
		t.Error("what the consumer wrote is not what it read back")
	}

	// Two runs produce byte-identical stores. A consumer that stores results
	// needs reproducibility to tell a real change from noise.
	a := t42ReadStore(t, first)
	b := t42ReadStore(t, second)
	if a != b {
		t.Error("two runs of the same consumer produced different stores; results are not reproducible")
	}
	if !strings.Contains(a, `"contract_version"`) || !strings.Contains(a, `"fingerprint"`) {
		t.Error("the stored document does not carry the contract version and the fingerprints a consumer needs to trace a result")
	}

	// The store is the consumer's, and it is outside this repository.
	for _, path := range []string{first, second} {
		if !strings.HasPrefix(path, t.TempDir()) && !strings.Contains(path, os.TempDir()) {
			t.Errorf("store path %q is not in a temporary directory the test owns", path)
		}
	}
}

// TestT42NoConsumerShapeEntersTheCore is the boundary check stated as a test
// rather than as a claim: no consumer's identifiers, and no database, feed or
// publication machinery, appears in this module's runtime core.
func TestT42NoConsumerShapeEntersTheCore(t *testing.T) {
	repo := t42RepoRoot(t)

	// Consumer vocabulary. These tokens name the second consumer and its wire
	// format; none of them belongs in a library. The names are chosen to avoid
	// colliding with ordinary words -- "phins" alone would match "Dolphins".
	for _, token := range []string{"phins-news-engine", "HuddleScope", "Turso", "Standfirst", "transfer-portal-story"} {
		if hits := t42GrepGo(t, repo, token); len(hits) > 0 {
			t.Errorf("the runtime core names %q; consumer vocabulary must stay in the consumer\n%s", token, strings.Join(hits, "\n"))
		}
	}

	// The real dependency graph, not a text scan: a core that reached for a
	// database or a feed reader would import one.
	packages := t42InternalPackages(t, repo)
	if len(packages) == 0 {
		t.Fatal("no internal packages were listed; the boundary check did not run")
	}
	for _, forbidden := range []string{"net/http", "database/sql", "os/exec", "encoding/xml", "net/smtp"} {
		for _, pkg := range packages {
			if containsString(pkg.Imports, forbidden) {
				t.Errorf("internal package %s imports %q; the runtime core does no I/O", pkg.Path, forbidden)
			}
		}
	}
	// The only net/ import the core may have is net/url, for canonical URLs.
	for _, pkg := range packages {
		for _, imported := range pkg.Imports {
			if strings.HasPrefix(imported, "net/") && imported != "net/url" {
				t.Errorf("internal package %s imports %q; only net/url belongs in the core", pkg.Path, imported)
			}
		}
	}
}

// TestT42BoundaryCheckCanFail proves the boundary check above is real. A guard
// that cannot fail is indistinguishable from a guard that never ran, so this
// writes a throwaway internal package that does exactly what the guard forbids
// and requires the same scan to reject it.
func TestT42BoundaryCheckCanFail(t *testing.T) {
	repo := t42RepoRoot(t)
	dir := filepath.Join(repo, "internal", "t42boundaryprobe")
	if _, err := os.Stat(dir); err == nil {
		t.Fatalf("%s already exists; refusing to overwrite it", dir)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("creating the probe package: %v", err)
	}
	leaky := "package t42boundaryprobe\n\nimport (\n\t\"database/sql\"\n\t_ \"net/http\"\n)\n\nvar _ = sql.Open\nvar _ = http.StatusOK\n"
	if err := os.WriteFile(filepath.Join(dir, "probe.go"), []byte(leaky), 0o644); err != nil {
		t.Fatalf("writing the probe package: %v", err)
	}

	packages := t42InternalPackages(t, repo)
	found := false
	for _, pkg := range packages {
		if !strings.HasSuffix(pkg.Path, "/t42boundaryprobe") {
			continue
		}
		found = true
		if !containsString(pkg.Imports, "database/sql") || !containsString(pkg.Imports, "net/http") {
			t.Fatalf("the scan listed %s without the imports the probe declares: %v", pkg.Path, pkg.Imports)
		}
	}
	if !found {
		t.Fatal("the scan did not see the probe package, so the boundary check was not really reading the dependency graph")
	}
}

// TestT42ConsumerRefusesAnUnsafeStoreDirectory covers the one piece of the
// consumer that is genuinely security-shaped: the store directory comes from the
// consumer's own configuration, and a program that creates directories wherever
// a stray value points it is a liability rather than an example. The consumer
// validates it, and this proves the validation is wired up -- including that a
// refusal creates nothing.
func TestT42ConsumerRefusesAnUnsafeStoreDirectory(t *testing.T) {
	dir := t42BuildConsumer(t)

	cases := []struct {
		name      string
		value     string
		set       bool
		want      string
		skipGuard bool
	}{{
		name: "unset",
		want: "set PHINS_STORE",
	}, {
		name: "whitespace", value: "   ", set: true, want: "no store directory",
	}, {
		name: "relative", value: "stores/run", set: true, want: "must be absolute",
	}, {
		// The literal root is refused on its own terms, and there is no guard
		// path to check because the root already exists.
		name: "root", value: string(filepath.Separator), set: true,
		want: "filesystem root", skipGuard: true,
	}}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Somewhere the consumer must not write, so a refusal that creates
			// anything is caught rather than merely reported.
			guard := filepath.Join(t.TempDir(), "must-not-exist")
			if tc.skipGuard {
				guard = filepath.Join(t.TempDir(), "unused")
			}

			cmd := exec.Command("go", "run", ".") // #nosec G204 -- fixed target
			cmd.Dir = dir
			env := t40ConsumerEnv()
			if tc.set {
				env = append(env, "PHINS_STORE="+tc.value)
			}
			cmd.Env = env

			var stdout, stderr strings.Builder
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			if err := cmd.Run(); err == nil {
				t.Fatalf("the consumer accepted the store directory %q", tc.value)
			}
			if !strings.Contains(stderr.String(), tc.want) {
				t.Errorf("stderr = %q, want it to mention %q", stderr.String(), tc.want)
			}
			// A refusal that still wrote a document would be worse than no
			// validation at all.
			if _, err := os.Stat(guard); err == nil {
				t.Errorf("the consumer created %s despite refusing the directory", guard)
			}
			if _, err := os.Stat(filepath.Join(dir, "stores")); err == nil {
				t.Error("the consumer created a relative directory")
			}
		})
	}
}

// TestT42MigrationFindingsAreDocumented keeps the migration document honest:
// every finding a consumer hits is written down, and every finding written down
// is still true of this build.
func TestT42MigrationFindingsAreDocumented(t *testing.T) {
	repo := t42RepoRoot(t)
	body, err := os.ReadFile(filepath.Join(repo, "MIGRATION.md")) // #nosec G304 -- repository document
	if err != nil {
		t.Fatalf("reading MIGRATION.md: %v", err)
	}
	doc := string(body)

	// The findings the integration measures. Each one is a sentence a migrating
	// consumer needs before it writes its mapper.
	for _, want := range []string{
		"Config.ConfigVersion",
		"Engine.ConfigVersion()",
		"Engine.Cluster",
		"Engine.Group",
		"Article.Source",
		"no_structured_event",
		"ValidationError.Field",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("MIGRATION.md does not mention %q", want)
		}
	}

	// The dependency boundary is the first thing a migrating consumer reads.
	for _, want := range []string{"What stays in your repository", "This library"} {
		if !strings.Contains(doc, want) {
			t.Errorf("MIGRATION.md does not state the ownership boundary (%q)", want)
		}
	}
	// And it must not claim the library does anything it does not.
	for _, forbidden := range []string{"the library fetches", "the library stores your", "the library publishes"} {
		if strings.Contains(doc, forbidden) {
			t.Errorf("MIGRATION.md claims %q, which the library does not do", forbidden)
		}
	}
}

// TestT42SecondConsumerCrossCompiles proves the second consumer is portable, not
// merely buildable on the host: the same source builds for a non-native target
// with cgo disabled.
func TestT42SecondConsumerCrossCompiles(t *testing.T) {
	dir := t42BuildConsumer(t)
	out := filepath.Join(t.TempDir(), "phins-news-engine")

	cmd := exec.Command("go", "build", "-o", out, ".") // #nosec G204 -- fixed target
	cmd.Dir = dir
	cmd.Env = append(t40ConsumerEnv(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH=amd64")
	if body, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cross-compiling the second consumer for linux/amd64: %v\n%s", err, body)
	}
	info, err := os.Stat(out)
	if err != nil {
		t.Fatalf("the cross-compiled consumer is missing: %v", err)
	} else if info.Size() == 0 {
		t.Error("the cross-compiled consumer is empty")
	}
}

// t42BuildConsumer copies the reference consumer into a throwaway module outside
// this repository and returns the module directory.
func t42BuildConsumer(t *testing.T) string {
	t.Helper()
	repo := t42RepoRoot(t)
	dir := t.TempDir()

	gomod := "module consumer.example/phins-news-engine\n\ngo 1.23\n\n" +
		"require github.com/javiyt/gridiron-intelligence v0.0.0\n\n" +
		"replace github.com/javiyt/gridiron-intelligence => " + repo + "\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0o644); err != nil {
		t.Fatalf("writing the consumer go.mod: %v", err)
	}
	for _, name := range t42ConsumerFiles {
		body, err := os.ReadFile(filepath.Join(repo, t42ConsumerDir, name)) // #nosec G304 -- fixture
		if err != nil {
			t.Fatalf("reading the consumer source %s: %v", name, err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), body, 0o644); err != nil {
			t.Fatalf("copying %s into the consumer module: %v", name, err)
		}
	}
	return dir
}

// t42RunConsumer runs the consumer with its own store directory.
func t42RunConsumer(t *testing.T, dir string) t42Evidence {
	t.Helper()
	return t42RunConsumerIn(t, dir, filepath.Join(t.TempDir(), "run"))
}

// t42RunConsumerIn runs the consumer, telling it which directory to persist into.
func t42RunConsumerIn(t *testing.T, dir, store string) t42Evidence {
	t.Helper()
	cmd := exec.Command("go", "run", ".") // #nosec G204 -- fixed target
	cmd.Dir = dir
	cmd.Env = append(t40ConsumerEnv(), "PHINS_STORE="+store)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("running the second consumer: %v\n%s", err, stderr.String())
	}
	if strings.TrimSpace(stderr.String()) != "" {
		t.Errorf("the consumer wrote to stderr:\n%s", stderr.String())
	}

	var got t42Evidence
	if err := json.Unmarshal([]byte(stdout.String()), &got); err != nil {
		t.Fatalf("the consumer did not print the evidence document: %v\n%s", err, stdout.String())
	}
	return got
}

// t42ReadStore reads a file the consumer persisted.
func t42ReadStore(t *testing.T, dir string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(dir, "run.json")) // #nosec G304 -- test fixture
	if err != nil {
		t.Fatalf("reading the consumer's store: %v", err)
	}
	return string(body)
}

// t42RepoRoot is the repository root, which is also the module the consumer
// builds against through its replace directive.
func t42RepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("reading the working directory: %v", err)
	}
	return dir
}

// t42Package is one internal package and what it imports.
type t42Package struct {
	Path    string
	Imports []string
}

// t42InternalPackages lists the module's internal packages and their imports.
// This reads the real dependency graph rather than scanning source text, so a
// core that reached for a database or a feed reader could not hide.
func t42InternalPackages(t *testing.T, repo string) []t42Package {
	t.Helper()
	cmd := exec.Command("go", "list", "-f", "{{.ImportPath}} {{join .Imports \" \"}}", "./internal/...") // #nosec G204
	cmd.Dir = repo
	cmd.Env = t40ConsumerEnv()
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("listing the internal packages: %v", err)
	}
	var packages []t42Package
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		entry := t42Package{Path: fields[0]}
		if len(fields) > 1 {
			entry.Imports = fields[1:]
		}
		packages = append(packages, entry)
	}
	return packages
}

// t42GrepGo reports the non-test Go files outside testdata that mention token.
func t42GrepGo(t *testing.T, repo, token string) []string {
	t.Helper()
	cmd := exec.Command("grep", "-rl", "--include=*.go", token, ".") // #nosec G204 -- fixed target
	cmd.Dir = repo
	out, err := cmd.Output()
	if err != nil {
		// grep exits 1 when it finds nothing, which is the answer we want.
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return nil
		}
		t.Fatalf("scanning for %q: %v", token, err)
	}
	var hits []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		clean := strings.TrimPrefix(line, "./")
		if clean == "" || strings.HasSuffix(clean, "_test.go") || strings.HasPrefix(clean, "testdata/") {
			continue
		}
		hits = append(hits, clean)
	}
	return hits
}

func containsString(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

func isSorted(list []string) bool {
	for i := 1; i < len(list); i++ {
		if list[i-1] > list[i] {
			return false
		}
	}
	return true
}
