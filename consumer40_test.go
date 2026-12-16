package gridironintelligence_test

// Consumer-side verification for ticket #40.
//
// The acceptance criterion is that an outside module can build against the
// facade without importing anything internal, and that what it builds against is
// the documented contract. Everything here runs outside the repository, in a
// throwaway module, with the network disabled: GOPROXY=off means a stray import
// of anything not already on disk fails instead of being fetched.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	gi "github.com/javiyt/gridiron-intelligence"
)

// t40ConsumerMain is a consumer program. It imports the facade and nothing
// else, and prints a deterministic summary of the values a consumer depends on.
// If any signature in the contract moved, this file stops compiling — which is
// exactly the failure a consumer would hit.
const t40ConsumerMain = `package main

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	gi "github.com/javiyt/gridiron-intelligence"
)

// report is what the consumer records about a run.
type report struct {
	ContractVersion string  ` + "`" + `json:"contract_version"` + "`" + `
	ConfigVersion   string  ` + "`" + `json:"config_version"` + "`" + `
	Codes           int     ` + "`" + `json:"codes"` + "`" + `
	MaxEvents       int     ` + "`" + `json:"max_events"` + "`" + `
	Action          string  ` + "`" + `json:"action"` + "`" + `
	Team            string  ` + "`" + `json:"team"` + "`" + `
	Person          string  ` + "`" + `json:"person"` + "`" + `
	EventDate       string  ` + "`" + `json:"event_date"` + "`" + `
	Clusters        int     ` + "`" + `json:"clusters"` + "`" + `
	Decision        string  ` + "`" + `json:"decision"` + "`" + `
	Candidates      int     ` + "`" + `json:"candidates"` + "`" + `
	Indexed         int     ` + "`" + `json:"indexed"` + "`" + `
	Merges          int     ` + "`" + `json:"merges"` + "`" + `
	Splits          int     ` + "`" + `json:"splits"` + "`" + `
	Fingerprint     string  ` + "`" + `json:"fingerprint"` + "`" + `
	FingerprintKey  string  ` + "`" + `json:"event_key"` + "`" + `
	Taxonomy        string  ` + "`" + `json:"taxonomy"` + "`" + `
	Fingerprints    string  ` + "`" + `json:"fingerprint_version"` + "`" + `
	ProvenanceVer   string  ` + "`" + `json:"provenance_version"` + "`" + `
	CatalogueOK     bool    ` + "`" + `json:"catalogue_ok"` + "`" + `
}

func main() {
	// The competition constants and the article shape are the consumer's entry
	// points; both are part of the contract.
	at := time.Date(2026, 12, 2, 1, 10, 0, 0, time.UTC)
	content := "The Miami Dolphins placed wide receiver Malik Washington on injured reserve."
	article := gi.Article{
		ID:          "a",
		Competition: gi.NFL,
		Source:      "The Phinsider",
		Title:       "Dolphins place Malik Washington on injured reserve",
		Content:     content,
		PublishedAt: at,
		// The event date is the consumer's hint. Without it the engine reports
		// the missing date as a diagnostic and the event has no stable
		// fingerprint, which is the documented behavior, not a defect.
		EventDate: "2026-12-02",
	}
	other := gi.Article{
		ID:          "b",
		Competition: gi.NFL,
		Title:       "Dolphins place Malik Washington on injured reserve",
		Content:     content,
		PublishedAt: at.Add(time.Hour),
		EventDate:   "2026-12-02",
	}

	if err := gi.ValidateArticles([]gi.Article{article, other}); err != nil {
		fmt.Fprintln(os.Stderr, "validate:", err)
		os.Exit(1)
	}

	cfg := gi.DefaultConfig()
	cfg.Limits = gi.DefaultLimits()
	engine, err := gi.New(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "new:", err)
		os.Exit(1)
	}

	features, err := engine.Extract(article)
	if err != nil {
		fmt.Fprintln(os.Stderr, "extract:", err)
		os.Exit(1)
	}
	second, err := engine.Extract(other)
	if err != nil {
		fmt.Fprintln(os.Stderr, "extract:", err)
		os.Exit(1)
	}

	out := report{
		ContractVersion: gi.SupportedConfigVersion,
		ConfigVersion:   engine.ConfigVersion(),
		Codes:           len(gi.DiagnosticCodes()),
		MaxEvents:       engine.Limits().MaxEvents,
		Clusters:        len(engine.Group([]gi.Features{features, second}).Clusters),
		Decision:        string(engine.Match(features, second).Decision),
		Taxonomy:        gi.EventTaxonomy().Version,
		Fingerprints:    gi.FingerprintVersion(),
		ProvenanceVer:   engine.Provenance().ConfigVersion,
	}

	if len(features.Events) == 0 {
		fmt.Fprintln(os.Stderr, "extract: the fixture produced no events")
		os.Exit(1)
	}
	ev := features.Events[0]
	out.Action = string(ev.Action)
	out.Team = string(ev.Team)
	out.Person = ev.Person.Name
	out.EventDate = ev.EventDate
	key, ok := gi.Fingerprint(ev)
	if !ok {
		fmt.Fprintln(os.Stderr, "fingerprint: the event is not stable")
		os.Exit(1)
	}
	out.Fingerprint = key
	out.FingerprintKey = gi.EventKey(ev)

	// A caller-owned, in-memory index. Naming its interface type from outside
	// the module is only possible because the facade re-exports it, and matching
	// its method set is only possible because the contract pins it.
	var index gi.CandidateIndex = gi.NewBoundedCandidateIndex(gi.CandidateIndexConfig{Capacity: 8, TopK: 3})
	index.Add(features)
	index.Add(second)
	out.Indexed = index.Len()
	// Retrieve excludes the querying article, so indexing both and querying with
	// one returns the other. That is the documented behavior: an index is a
	// review aid, never a source of automatic matches.
	out.Candidates = len(index.Retrieve(features, 2))

	// The story helpers take and return state the consumer stores.
	state, err := gi.StoryAdd(gi.StoryState{}, features, second)
	if err != nil {
		fmt.Fprintln(os.Stderr, "story:", err)
		os.Exit(1)
	}
	delta := gi.StoryReconcile(cfg, state, state)
	out.Merges = len(delta.Merges)
	out.Splits = len(delta.Splits)

	if _, err := gi.CatalogProvenance(); err == nil {
		out.CatalogueOK = true
	}

	body, err := json.Marshal(out)
	if err != nil {
		fmt.Fprintln(os.Stderr, "marshal:", err)
		os.Exit(1)
	}
	fmt.Println(string(body))
}
`

// t40ConsumerReport mirrors the consumer program's output. The test reads it
// field by field so a change points at the value that moved instead of at a long
// string that no longer matches.
type t40ConsumerReport struct {
	ContractVersion string `json:"contract_version"`
	ConfigVersion   string `json:"config_version"`
	Codes           int    `json:"codes"`
	MaxEvents       int    `json:"max_events"`
	Action          string `json:"action"`
	Team            string `json:"team"`
	Person          string `json:"person"`
	EventDate       string `json:"event_date"`
	Clusters        int    `json:"clusters"`
	Decision        string `json:"decision"`
	Candidates      int    `json:"candidates"`
	Indexed         int    `json:"indexed"`
	Merges          int    `json:"merges"`
	Splits          int    `json:"splits"`
	Fingerprint     string `json:"fingerprint"`
	FingerprintKey  string `json:"event_key"`
	Taxonomy        string `json:"taxonomy"`
	Fingerprints    string `json:"fingerprint_version"`
	ProvenanceVer   string `json:"provenance_version"`
	CatalogueOK     bool   `json:"catalogue_ok"`
}

// TestT40ExternalModuleBuildsAndRuns is the consumer acceptance test: a module
// outside this repository, importing only the facade, must build offline and
// produce the values the contract documents.
func TestT40ExternalModuleBuildsAndRuns(t *testing.T) {
	dir := t40ConsumerModule(t)

	// The criterion stated directly. The build proves it too, because Go refuses
	// an internal import from another module, but naming it here makes the
	// failure readable.
	body, err := os.ReadFile(filepath.Join(dir, "main.go")) // #nosec G304 -- test fixture
	if err != nil {
		t.Fatalf("reading the consumer program: %v", err)
	}
	if strings.Contains(string(body), "/internal/") {
		t.Fatal("the consumer program imports an internal package; it must not")
	}

	first := t40ConsumerRun(t, dir)
	// Determinism is a product invariant, and a consumer that stores results
	// depends on it: the same input must produce the same output.
	second := t40ConsumerRun(t, dir)
	if first != second {
		t.Fatalf("two runs of the same consumer differ, so results are not reproducible\n first: %s\nsecond: %s", first, second)
	}

	var got t40ConsumerReport
	if err := json.Unmarshal([]byte(first), &got); err != nil {
		t.Fatalf("the consumer did not print the report: %v", err)
	}

	// The versions the consumer must be able to record alongside its results.
	if got.ContractVersion != gi.SupportedConfigVersion {
		t.Errorf("contract_version = %q, want %q", got.ContractVersion, gi.SupportedConfigVersion)
	}
	if got.ConfigVersion != gi.SupportedConfigVersion {
		t.Errorf("config_version = %q, want %q", got.ConfigVersion, gi.SupportedConfigVersion)
	}
	if got.ProvenanceVer != gi.SupportedConfigVersion {
		t.Errorf("provenance_version = %q, want %q", got.ProvenanceVer, gi.SupportedConfigVersion)
	}
	if got.Fingerprints != gi.FingerprintVersion() {
		t.Errorf("fingerprint_version = %q, want %q", got.Fingerprints, gi.FingerprintVersion())
	}
	if got.Taxonomy != gi.EventTaxonomy().Version {
		t.Errorf("taxonomy = %q, want %q", got.Taxonomy, gi.EventTaxonomy().Version)
	}

	// The catalogued codes and the inherited limit.
	if got.Codes != len(gi.DiagnosticCodes()) {
		t.Errorf("codes = %d, want %d", got.Codes, len(gi.DiagnosticCodes()))
	}
	if got.MaxEvents != gi.DefaultLimits().MaxEvents {
		t.Errorf("max_events = %d, want the default %d", got.MaxEvents, gi.DefaultLimits().MaxEvents)
	}

	// The extraction the fixture is pinned to.
	if got.Action != "placed_on_ir" {
		t.Errorf("action = %q, want placed_on_ir", got.Action)
	}
	if got.Team != "nfl.miami_dolphins" {
		t.Errorf("team = %q, want nfl.miami_dolphins", got.Team)
	}
	if got.Person != "Malik Washington" {
		t.Errorf("person = %q, want Malik Washington", got.Person)
	}
	if got.EventDate != "2026-12-02" {
		t.Errorf("event_date = %q, want 2026-12-02", got.EventDate)
	}
	// A stable fingerprint is the whole point of the hint: same day precision,
	// verified, asserted and primary.
	if len(got.Fingerprint) != 64 {
		t.Errorf("fingerprint = %q, want a 64-character digest", got.Fingerprint)
	}
	if !strings.Contains(got.FingerprintKey, "placed_on_ir") {
		t.Errorf("event_key = %q, want it to name the action", got.FingerprintKey)
	}

	// Grouping, matching and the caller-owned index.
	// Two articles reporting the same transaction on the same day are
	// duplicates, which is the stronger of the matching outcomes.
	if got.Decision != "duplicate" {
		t.Errorf("decision = %q, want duplicate", got.Decision)
	}
	if got.Clusters != 1 {
		t.Errorf("clusters = %d, want 1: two articles about one transaction", got.Clusters)
	}
	if got.Indexed != 2 {
		t.Errorf("indexed = %d, want 2", got.Indexed)
	}
	if got.Candidates != 1 {
		t.Errorf("candidates = %d, want 1", got.Candidates)
	}
	if got.Merges != 0 || got.Splits != 0 {
		t.Errorf("reconciling a state with itself reported %d merges and %d splits, want none", got.Merges, got.Splits)
	}
	if !got.CatalogueOK {
		t.Error("CatalogProvenance failed; the catalogue is part of what ships")
	}
}

// TestT40ExternalModuleRejectsInternalImports proves the guard is real: the same
// module, changed to import an internal package, must fail to build. A check
// that cannot fail is indistinguishable from a check that never ran.
func TestT40ExternalModuleRejectsInternalImports(t *testing.T) {
	dir := t40ConsumerModule(t)
	body, err := os.ReadFile(filepath.Join(dir, "main.go")) // #nosec G304 -- test fixture
	if err != nil {
		t.Fatalf("reading the consumer program: %v", err)
	}
	leaky := strings.Replace(string(body),
		`	gi "github.com/javiyt/gridiron-intelligence"`,
		"	gi \"github.com/javiyt/gridiron-intelligence\"\n\t_ \"github.com/javiyt/gridiron-intelligence/internal/domain\"", 1)
	if leaky == string(body) {
		t.Fatal("the consumer program does not import the facade the way this test expects")
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(leaky), 0o644); err != nil {
		t.Fatalf("writing the leaky consumer: %v", err)
	}

	cmd := exec.Command("go", "build", "-o", os.DevNull, ".") // #nosec G204 -- fixed target
	cmd.Dir = dir
	cmd.Env = t40ConsumerEnv()
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatal("a consumer module built against an internal package; Go's internal rule should have refused it")
	}
	if !strings.Contains(string(out), "use of internal package") {
		t.Fatalf("the build failed for an unexpected reason: %v\n%s", err, out)
	}
}

// TestT40ExternalModuleCrossCompiles proves the facade is portable: the same
// consumer source builds for a non-native target with cgo disabled, which is
// what the supported-platform claim rests on.
func TestT40ExternalModuleCrossCompiles(t *testing.T) {
	dir := t40ConsumerModule(t)
	out := filepath.Join(t.TempDir(), "consumer")

	cmd := exec.Command("go", "build", "-o", out, ".") // #nosec G204 -- fixed target
	cmd.Dir = dir
	cmd.Env = append(t40ConsumerEnv(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH=amd64")
	if body, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cross-compiling the consumer for linux/amd64: %v\n%s", err, body)
	}
	if info, err := os.Stat(out); err != nil {
		t.Fatalf("the cross-compiled consumer is missing: %v", err)
	} else if info.Size() == 0 {
		t.Error("the cross-compiled consumer is empty")
	}
}

// t40ConsumerModule writes a throwaway module outside the repository that
// depends on the facade through a replace directive.
func t40ConsumerModule(t *testing.T) string {
	t.Helper()
	repo, err := os.Getwd()
	if err != nil {
		t.Fatalf("reading the working directory: %v", err)
	}
	dir := t.TempDir()
	gomod := "module consumer.example/offline\n\ngo 1.23\n\n" +
		"require github.com/javiyt/gridiron-intelligence v0.0.0\n\n" +
		"replace github.com/javiyt/gridiron-intelligence => " + repo + "\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0o644); err != nil {
		t.Fatalf("writing the consumer go.mod: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(t40ConsumerMain), 0o644); err != nil {
		t.Fatalf("writing the consumer program: %v", err)
	}
	return dir
}

// t40ConsumerEnv disables every network path. A build that needs to fetch
// something fails here rather than reaching out.
func t40ConsumerEnv() []string {
	return append(os.Environ(),
		"GOPROXY=off",
		"GOSUMDB=off",
		"GOFLAGS=-mod=mod",
		"GOWORK=off",
		"GOTOOLCHAIN=local",
	)
}

// t40ConsumerRun builds and runs the consumer module, returning its stdout.
// stderr is reported rather than merged: a consumer that writes diagnostics to
// stderr is following the documented contract, and one that writes data there is
// not.
func t40ConsumerRun(t *testing.T, dir string) string {
	t.Helper()
	cmd := exec.Command("go", "run", ".") // #nosec G204 -- fixed target
	cmd.Dir = dir
	cmd.Env = t40ConsumerEnv()
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("running the consumer module: %v\n%s", err, stderr.String())
	}
	return strings.TrimSpace(stdout.String())
}
