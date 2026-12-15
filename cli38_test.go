package gridironintelligence

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/taxonomy"
)

// This file is the CLI integration suite for ticket #38. It builds the real
// command binary once for the whole package and exercises it as a process, so
// the assertions cover the whole adapter: argument parsing, stdin/file input,
// the versioned JSON contracts, the stdout/stderr split and the documented exit
// codes. Nothing here touches the network — the build runs with GOPROXY=off and
// the command itself opens no socket.
//
// The contract values below are deliberately restated rather than imported:
// the command lives in package main, and a contract test that reads the
// implementation's own constants cannot detect a silent change to them.

const (
	t38Schema = "1"
	t38Usage  = 1
	t38Input  = 2
	t38Config = 3
	t38Corpus = 4
	t38Output = 5
)

// t38Commands lists the subcommands help must document.
var t38Commands = []string{"extract", "match", "cluster", "evaluate", "version", "help"}

// t38OneArticle is a minimal valid article.
const t38OneArticle = `[{"id":"a","competition":"NFL","title":"Dolphins place Malik Washington on injured reserve","content":"The Miami Dolphins placed wide receiver Malik Washington on injured reserve.","published_at":"2026-12-01T12:00:00Z"}]`

// cliResult is one run of the command.
type cliResult struct {
	code   int
	stdout string
	stderr string
}

// ok asserts the run succeeded and returns its stdout.
func (r cliResult) ok(t *testing.T) string {
	t.Helper()
	if r.code != 0 {
		t.Fatalf("expected exit 0, got %d; stderr: %s", r.code, r.stderr)
	}
	if r.stderr != "" {
		t.Fatalf("expected empty stderr on success, got %q", r.stderr)
	}
	return r.stdout
}

// failed asserts the run failed with the given exit code and produced no data
// on stdout: a failing run must never emit a partial result.
func (r cliResult) failed(t *testing.T, want int) {
	t.Helper()
	if r.code != want {
		t.Fatalf("expected exit %d, got %d; stderr: %s", want, r.code, r.stderr)
	}
	if r.stdout != "" {
		t.Fatalf("expected no stdout on failure, got %d bytes: %s", len(r.stdout), r.stdout)
	}
	if !strings.Contains(r.stderr, `"ok":false`) {
		t.Fatalf("expected a structured error on stderr, got %q", r.stderr)
	}
}

var t38Bin string

// TestMain builds the command once for the whole package run.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "gi-cli")
	if err != nil {
		panic(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	bin := filepath.Join(dir, "gridiron-intelligence")
	build := exec.Command("go", "build", "-o", bin, "./cmd/gridiron-intelligence") // #nosec G204 -- fixed target
	build.Env = append(os.Environ(), "GOPROXY=off", "GOFLAGS=-mod=mod")
	if out, err := build.CombinedOutput(); err != nil {
		panic("building the CLI failed: " + err.Error() + "\n" + string(out))
	}
	t38Bin = bin
	code := m.Run()
	_ = os.Remove(bin)
	os.Exit(code)
}

// t38Run runs the command with the given arguments and stdin.
func t38Run(t *testing.T, stdin string, args ...string) cliResult {
	t.Helper()
	cmd := exec.Command(t38Bin, args...) // #nosec G204 -- fixed test binary and fixed arguments
	cmd.Env = append(os.Environ(), "GOPROXY=off")
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("running the CLI: %v", err)
		}
		code = ee.ExitCode()
	}
	return cliResult{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

// t38Stdin runs the command feeding the named testdata file on stdin.
func t38Stdin(t *testing.T, name string, args ...string) cliResult {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name)) // #nosec G304 -- fixed testdata name
	if err != nil {
		t.Fatalf("reading testdata: %v", err)
	}
	return t38Run(t, string(b), args...)
}

// t38BreakSecond returns the batch fixture with an impossible competition on
// the second article, so the run must fail on the batch rather than on part of
// it.
func t38BreakSecond(t *testing.T) string {
	t.Helper()
	var arts []map[string]any
	if err := json.Unmarshal([]byte(t38Batch(t)), &arts); err != nil {
		t.Fatalf("decoding batch: %v", err)
	}
	if len(arts) < 2 {
		t.Fatal("the batch fixture needs at least two articles")
	}
	arts[1]["competition"] = "XFL"
	b, err := json.Marshal(arts)
	if err != nil {
		t.Fatalf("marshalling batch: %v", err)
	}
	return string(b)
}

// t38Batch returns the batch fixture as text.
func t38Batch(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "batch.json"))
	if err != nil {
		t.Fatalf("reading batch: %v", err)
	}
	return string(b)
}

// t38Envelope is the shape every successful command writes to stdout.
type t38Envelope struct {
	SchemaVersion string          `json:"schema_version"`
	Mode          string          `json:"mode"`
	CLIVersion    string          `json:"cli_version"`
	Provenance    json.RawMessage `json:"provenance"`
	Result        json.RawMessage `json:"result"`
}

// t38Limits reads the resolved work bounds out of an envelope's provenance.
func t38Limits(t *testing.T, doc string) Limits {
	t.Helper()
	var env t38Envelope
	if err := json.Unmarshal([]byte(doc), &env); err != nil {
		t.Fatalf("decoding envelope: %v", err)
	}
	var prov struct {
		Limits Limits `json:"limits"`
	}
	if err := json.Unmarshal(env.Provenance, &prov); err != nil {
		t.Fatalf("decoding provenance limits: %v", err)
	}
	return prov.Limits
}

// t38SHA extracts config_sha256 from an envelope document.
func t38SHA(t *testing.T, doc string) string {
	t.Helper()
	var env t38Envelope
	if err := json.Unmarshal([]byte(doc), &env); err != nil {
		t.Fatalf("decoding envelope: %v", err)
	}
	var prov struct {
		ConfigSHA256 string `json:"config_sha256"`
	}
	if err := json.Unmarshal(env.Provenance, &prov); err != nil {
		t.Fatalf("decoding provenance: %v", err)
	}
	return prov.ConfigSHA256
}

func TestT38EveryModeProducesTheVersionedEnvelope(t *testing.T) {
	for _, tc := range []struct{ mode, file string }{
		{"extract", "dolphins-ir.json"},
		{"match", "dolphins-ir.json"},
		{"cluster", "batch.json"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			doc := t38Stdin(t, tc.file, tc.mode).ok(t)
			var env t38Envelope
			if err := json.Unmarshal([]byte(doc), &env); err != nil {
				t.Fatalf("output is not the versioned envelope: %v", err)
			}
			if env.SchemaVersion != t38Schema {
				t.Errorf("schema_version = %q, want %q", env.SchemaVersion, t38Schema)
			}
			if env.Mode != tc.mode {
				t.Errorf("mode = %q, want %q", env.Mode, tc.mode)
			}
			if env.CLIVersion == "" {
				t.Error("cli_version is empty")
			}
			if len(env.Result) == 0 {
				t.Error("result is empty")
			}
			// The provenance record must name the exact bytes that produced the
			// result, so a consumer can reproduce or dispute the answer.
			var prov struct {
				ConfigSHA256    string `json:"config_sha256"`
				CatalogueSHA256 string `json:"catalogue_sha256"`
				RulesSHA256     string `json:"rules_sha256"`
				ConfigVersion   string `json:"config_version"`
				TaxonomyVersion string `json:"taxonomy_version"`
				FingerprintVer  string `json:"fingerprint_version"`
				Rules           int    `json:"rules"`
				Limits          struct {
					MaxBatchArticles int `json:"max_batch_articles"`
					MaxDiagnostics   int `json:"max_diagnostics"`
				} `json:"limits"`
			}
			if err := json.Unmarshal(env.Provenance, &prov); err != nil {
				t.Fatalf("decoding provenance: %v", err)
			}
			for name, sum := range map[string]string{
				"config":    prov.ConfigSHA256,
				"catalogue": prov.CatalogueSHA256,
				"rules":     prov.RulesSHA256,
			} {
				if len(sum) != 64 {
					t.Errorf("%s digest is not a SHA-256: %q", name, sum)
				}
			}
			if prov.ConfigVersion != SupportedConfigVersion {
				t.Errorf("config_version = %q, want %q", prov.ConfigVersion, SupportedConfigVersion)
			}
			if prov.TaxonomyVersion != taxonomy.Version {
				t.Errorf("taxonomy_version = %q, want %q", prov.TaxonomyVersion, taxonomy.Version)
			}
			if prov.FingerprintVer != FingerprintVersion() {
				t.Errorf("fingerprint_version = %q, want %q", prov.FingerprintVer, FingerprintVersion())
			}
			if prov.Rules == 0 || prov.Limits.MaxBatchArticles == 0 || prov.Limits.MaxDiagnostics == 0 {
				t.Errorf("provenance is incomplete: %+v", prov)
			}
		})
	}
}

func TestT38ExtractReportsEventsForEveryArticle(t *testing.T) {
	doc := t38Stdin(t, "dolphins-ir.json", "extract", "-raw").ok(t)
	var feats []Features
	if err := json.Unmarshal([]byte(doc), &feats); err != nil {
		t.Fatalf("decoding features: %v", err)
	}
	if len(feats) != 2 {
		t.Fatalf("expected 2 feature sets, got %d", len(feats))
	}
	total := 0
	for _, f := range feats {
		total += len(f.Events)
		// Competition context is mandatory and travels with every event.
		for _, ev := range f.Events {
			if ev.Competition == "" {
				t.Errorf("event %q carries no competition", ev.Action)
			}
			if ev.ArticleCompetition != f.Article.Competition {
				t.Errorf("event %q competition %q does not match the article's %q",
					ev.Action, ev.ArticleCompetition, f.Article.Competition)
			}
		}
	}
	if total == 0 {
		t.Fatal("extraction produced no events")
	}
}

func TestT38MatchDecidesAPair(t *testing.T) {
	doc := t38Stdin(t, "dolphins-ir.json", "match").ok(t)
	var env t38Envelope
	if err := json.Unmarshal([]byte(doc), &env); err != nil {
		t.Fatalf("decoding envelope: %v", err)
	}
	var m struct {
		Decision Decision    `json:"decision"`
		Pairs    []EventPair `json:"pairs"`
		Reasons  []string    `json:"reasons"`
	}
	if err := json.Unmarshal(env.Result, &m); err != nil {
		t.Fatalf("decoding match: %v", err)
	}
	if m.Decision != SameStory {
		t.Errorf("decision = %q, want %q", m.Decision, SameStory)
	}
	if len(m.Pairs) == 0 {
		t.Error("no paired events")
	}
	if len(m.Reasons) == 0 {
		t.Error("the decision carries no reasons")
	}
}

func TestT38ClusterGroupsAndKeepsPartials(t *testing.T) {
	doc := t38Stdin(t, "batch.json", "cluster").ok(t)
	var env t38Envelope
	if err := json.Unmarshal([]byte(doc), &env); err != nil {
		t.Fatalf("decoding envelope: %v", err)
	}
	var g struct {
		Clusters    []StoryCluster `json:"clusters"`
		Partials    []StoryPartial `json:"partials"`
		Diagnostics []Diagnostic   `json:"diagnostics"`
	}
	if err := json.Unmarshal(env.Result, &g); err != nil {
		t.Fatalf("decoding group: %v", err)
	}
	if len(g.Clusters) == 0 {
		t.Fatal("clustering produced no clusters")
	}
	// The batch holds a related pair that must never be merged automatically.
	if len(g.Partials) == 0 {
		t.Error("the related pair was not reported as a partial relationship")
	}
	for _, c := range g.Clusters {
		if c.ID == "" {
			t.Error("a cluster has no id")
		}
		seen := map[string]bool{}
		for _, mem := range c.Members {
			if mem.ArticleID == "" {
				t.Error("a cluster member has no article id")
			}
			if seen[mem.ArticleID] {
				t.Errorf("cluster %s lists %s twice", c.ID, mem.ArticleID)
			}
			seen[mem.ArticleID] = true
			if mem.Reason == "" {
				t.Errorf("cluster %s member %s carries no reason", c.ID, mem.ArticleID)
			}
		}
	}
	// A merge must say why: that is the #37 contract carried through the CLI.
	merged := false
	for _, d := range g.Diagnostics {
		if d.Code != CodeClusterMerged {
			continue
		}
		merged = true
		if len(d.MemberIDs) < 2 {
			t.Errorf("cluster_merged names %d members", len(d.MemberIDs))
		}
		if d.Tag == "" {
			t.Error("cluster_merged carries no agreement tag")
		}
	}
	if !merged {
		t.Error("a merged cluster produced no cluster_merged diagnostic")
	}
	// Diagnostics never carry source text.
	for _, d := range g.Diagnostics {
		if strings.Contains(d.Message, "Dolphins") {
			t.Errorf("diagnostic leaks article text: %q", d.Message)
		}
	}
}

func TestT38ReadsFromStdinFileAndDash(t *testing.T) {
	fixture := t38Stdin(t, "dolphins-ir.json", "extract", "-raw").ok(t)
	path := filepath.Join("testdata", "dolphins-ir.json")
	fromFile := t38Run(t, "", "extract", "-input", path, "-raw").ok(t)
	if fixture != fromFile {
		t.Error("stdin and -input produced different output")
	}
	dash := t38Run(t, t38Batch(t), "extract", "-input", "-", "-raw").ok(t)
	file := t38Run(t, "", "extract", "-input", filepath.Join("testdata", "batch.json"), "-raw").ok(t)
	if dash != file {
		t.Error(`-input "-" did not read stdin`)
	}
}

func TestT38AcceptsAnArticleEnvelope(t *testing.T) {
	env := `{"schema_version":"1","articles":[` + strings.TrimSuffix(strings.TrimPrefix(t38OneArticle, "["), "]") + `]}`
	doc := t38Run(t, env, "extract", "-raw").ok(t)
	var feats []Features
	if err := json.Unmarshal([]byte(doc), &feats); err != nil {
		t.Fatalf("decoding features: %v", err)
	}
	if len(feats) != 1 {
		t.Fatalf("expected 1 feature set, got %d", len(feats))
	}
}

func TestT38ConfigurationOverridesReachTheEngine(t *testing.T) {
	base := t38Stdin(t, "dolphins-ir.json", "extract").ok(t)
	baseSHA := t38SHA(t, base)

	// The fingerprints of the whole configuration must move with every override:
	// a value that never reached the configuration could not change the hash.
	for _, tc := range []struct {
		flag  string
		value string
	}{
		{"-window-hours", "96"},
		{"-text-threshold", "0.9"},
		{"-max-articles", "900"},
		{"-max-diagnostics", "1"},
	} {
		doc := t38Stdin(t, "dolphins-ir.json", "extract", tc.flag, tc.value).ok(t)
		if got := t38SHA(t, doc); got == baseSHA {
			t.Errorf("%s %s did not change config_sha256", tc.flag, tc.value)
		}
	}

	// The work bounds are echoed in the provenance record, so an operator can
	// read the effective policy back out of the output.
	if got := t38Limits(t, t38Stdin(t, "dolphins-ir.json", "extract", "-max-diagnostics", "3").ok(t)); got.MaxDiagnostics != 3 {
		t.Errorf("max_diagnostics = %d, want 3", got.MaxDiagnostics)
	}
	if got := t38Limits(t, t38Stdin(t, "batch.json", "extract", "-max-articles", "900").ok(t)); got.MaxBatchArticles != 900 {
		t.Errorf("max_batch_articles = %d, want 900", got.MaxBatchArticles)
	}
	if got := t38Limits(t, base); got.MaxDiagnostics != DefaultLimits().MaxDiagnostics ||
		got.MaxBatchArticles != DefaultLimits().MaxBatchArticles {
		t.Errorf("the default run does not report the shipped bounds: %+v", got)
	}

	// A zero value is the documented "no override" sentinel: the default stands.
	if got := t38Stdin(t, "dolphins-ir.json", "extract", "-window-hours", "0").ok(t); got != base {
		t.Error("-window-hours 0 changed the output; it should mean \"no override\"")
	}
}

// t38WindowPair is a two-article batch describing one event ten days apart.
const t38WindowPair = `[
 {"id":"early","competition":"NFL","title":"Dolphins place Malik Washington on injured reserve","content":"The Miami Dolphins placed wide receiver Malik Washington on injured reserve.","published_at":"2026-12-01T12:00:00Z"},
 {"id":"late","competition":"NFL","title":"Malik Washington to injured reserve for Miami","content":"Miami Dolphins wide receiver Malik Washington was placed on injured reserve.","published_at":"2026-12-11T12:00:00Z"}
]`

// TestT38WindowOverrideChangesADecision proves an override is not merely
// recorded but actually changes engine behavior.
func TestT38WindowOverrideChangesADecision(t *testing.T) {
	wide := t38Run(t, t38WindowPair, "match", "-window-hours", "240").ok(t)
	if strings.Contains(wide, string(CodeCandidateWindowRejected)) {
		t.Fatalf("a 240-hour window rejected a 10-day-apart pair:\n%s", wide)
	}
	narrow := t38Run(t, t38WindowPair, "match", "-window-hours", "1").ok(t)
	if !strings.Contains(narrow, `"candidate_window_rejected"`) {
		t.Errorf("a 1-hour window produced no candidate_window_rejected diagnostic:\n%s", narrow)
	}
	if t38SHA(t, wide) == t38SHA(t, narrow) {
		t.Error("the two windows produced the same configuration fingerprint")
	}
}

func TestT38ConfigFileIsLoadedAndNarrowedByOverrides(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg := DefaultConfig()
	cfg.WindowHours = 72
	b, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshalling config: %v", err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatalf("writing config: %v", err)
	}
	// A file-narrowed window of 72 hours rejects the pair ten days apart, while
	// a 240-hour override of the same file accepts it. Both observations prove
	// the file reached the engine and that the override wins over it.
	fileRun := t38Run(t, t38WindowPair, "match", "-config", path).ok(t)
	if !strings.Contains(fileRun, "candidate_window_rejected") {
		t.Error("-config did not reach the engine: a 72-hour window should reject the pair")
	}
	wide := t38Run(t, t38WindowPair, "match", "-window-hours", "240").ok(t)
	if strings.Contains(wide, "candidate_window_rejected") {
		t.Error("a 240-hour window should have accepted the pair")
	}
	over := t38Run(t, t38WindowPair, "match", "-config", path, "-window-hours", "240").ok(t)
	if strings.Contains(over, "candidate_window_rejected") {
		t.Error("-window-hours did not override -config")
	}
	if t38SHA(t, over) == t38SHA(t, fileRun) {
		t.Error("the fingerprint did not change when the override narrowed the file")
	}
}

func TestT38VersionReporting(t *testing.T) {
	res := t38Run(t, "", "version").ok(t)
	for _, want := range []string{t38Schema, taxonomy.Version, FingerprintVersion(), SupportedConfigVersion} {
		if !strings.Contains(res, want) {
			t.Errorf("version output is missing %q:\n%s", want, res)
		}
	}
	var doc struct {
		SchemaVersion      string `json:"schema_version"`
		CLIVersion         string `json:"cli_version"`
		TaxonomyVersion    string `json:"taxonomy_version"`
		FingerprintVersion string `json:"fingerprint_version"`
		ConfigVersion      string `json:"config_version"`
		Catalogue          struct {
			VerifiedOn string            `json:"verified_on"`
			Seasons    map[string]string `json:"seasons"`
		} `json:"catalogue_provenance"`
	}
	if err := json.Unmarshal([]byte(t38Run(t, "", "version", "-json").ok(t)), &doc); err != nil {
		t.Fatalf("decoding the version document: %v", err)
	}
	if doc.CLIVersion == "" {
		t.Error("cli_version is empty")
	}
	if doc.SchemaVersion != t38Schema {
		t.Errorf("schema_version = %q, want %q", doc.SchemaVersion, t38Schema)
	}
	if doc.TaxonomyVersion != taxonomy.Version {
		t.Errorf("taxonomy_version = %q, want %q", doc.TaxonomyVersion, taxonomy.Version)
	}
	if doc.FingerprintVersion != FingerprintVersion() {
		t.Errorf("fingerprint_version = %q, want %q", doc.FingerprintVersion, FingerprintVersion())
	}
	if doc.ConfigVersion != SupportedConfigVersion {
		t.Errorf("config_version = %q, want %q", doc.ConfigVersion, SupportedConfigVersion)
	}
	if doc.Catalogue.VerifiedOn == "" {
		t.Error("catalogue_provenance carries no verification date")
	}
	if len(doc.Catalogue.Seasons) == 0 {
		t.Error("catalogue_provenance carries no seasons")
	}
	// The reported CLI version must be the one recorded in every envelope.
	var env t38Envelope
	if err := json.Unmarshal([]byte(t38Stdin(t, "dolphins-ir.json", "extract").ok(t)), &env); err != nil {
		t.Fatalf("decoding envelope: %v", err)
	}
	if env.CLIVersion != doc.CLIVersion {
		t.Errorf("envelope cli_version %q disagrees with the version command's %q", env.CLIVersion, doc.CLIVersion)
	}
}

func TestT38EvaluateRunsTheCorpusOffline(t *testing.T) {
	corpus := filepath.Join("testdata", "corpus", "corpus.json")
	doc := t38Run(t, "", "evaluate", "-corpus", corpus, "-split", "all").ok(t)
	var env t38Envelope
	if err := json.Unmarshal([]byte(doc), &env); err != nil {
		t.Fatalf("decoding envelope: %v", err)
	}
	if env.Mode != "evaluate" {
		t.Errorf("mode = %q, want evaluate", env.Mode)
	}
	var rep struct {
		Meta struct {
			Split              string `json:"split"`
			ConfigSHA256       string `json:"config_sha256"`
			TaxonomyVersion    string `json:"taxonomy_version"`
			FingerprintVersion string `json:"fingerprint_version"`
			CorpusVersion      string `json:"corpus_version"`
		} `json:"meta"`
		Extraction json.RawMessage `json:"extraction"`
		Pairwise   json.RawMessage `json:"pairwise"`
		Cluster    json.RawMessage `json:"cluster"`
	}
	if err := json.Unmarshal(env.Result, &rep); err != nil {
		t.Fatalf("decoding report: %v", err)
	}
	if rep.Meta.Split != "all" {
		t.Errorf("split = %q, want all", rep.Meta.Split)
	}
	if rep.Meta.ConfigSHA256 == "" || rep.Meta.TaxonomyVersion == "" || rep.Meta.CorpusVersion == "" {
		t.Errorf("report meta is incomplete: %+v", rep.Meta)
	}
	if len(rep.Extraction) == 0 || len(rep.Pairwise) == 0 || len(rep.Cluster) == 0 {
		t.Error("the report is missing a metric section")
	}
	// No release thresholds: a report carries metrics only, and the envelope's
	// provenance must agree with the report's own configuration fingerprint.
	if strings.Contains(string(env.Result), "threshold") {
		t.Error("the report contains a threshold, which the library does not own")
	}
	if got := t38SHA(t, doc); got != rep.Meta.ConfigSHA256 {
		t.Errorf("envelope config_sha256 %q disagrees with the report's %q", got, rep.Meta.ConfigSHA256)
	}
}

func TestT38EvaluateSplitsAreHonoured(t *testing.T) {
	corpus := filepath.Join("testdata", "corpus", "corpus.json")
	for _, split := range []string{"train", "dev", "test"} {
		doc := t38Run(t, "", "evaluate", "-corpus", corpus, "-split", split).ok(t)
		if !strings.Contains(doc, `"split":"`+split+`"`) && !strings.Contains(doc, `"split": "`+split+`"`) {
			t.Errorf("split %q is not recorded in the report", split)
		}
	}
}

func TestT38InvalidInputNeverProducesPartialOutput(t *testing.T) {
	batch := t38Batch(t)
	for _, tc := range []struct {
		name   string
		stdin  string
		args   []string
		want   int
		expect string
	}{
		{"malformed json", `{not json`, []string{"extract"}, t38Input, "articles"},
		{"missing competition", `[{"id":"a","title":"t","content":"c","published_at":"2026-12-01T12:00:00Z"}]`, []string{"extract"}, t38Input, "competition"},
		{"missing published_at", `[{"id":"a","competition":"NFL","title":"t","content":"c"}]`, []string{"extract"}, t38Input, "published_at"},
		{"unknown competition", `[{"id":"a","competition":"XFL","title":"t","content":"c","published_at":"2026-12-01T12:00:00Z"}]`, []string{"extract"}, t38Input, "competition"},
		{"empty stdin", "", []string{"extract"}, t38Input, "empty"},
		{"object without articles", `{"schema_version":"1"}`, []string{"extract"}, t38Input, "articles"},
		{"second article invalid", t38BreakSecond(t), []string{"extract"}, t38Input, "competition"},
		{"match needs two", t38OneArticle, []string{"match"}, t38Input, "exactly two articles"},
		{"match with a batch", batch, []string{"match"}, t38Input, "exactly two articles"},
		{"batch over the limit", batch, []string{"cluster", "-max-articles", "1"}, t38Input, "max_batch_articles"},
		{"missing input file", "", []string{"extract", "-input", "testdata/absent.json"}, t38Input, "reading"},
		{"unknown command", "", []string{"bogus"}, t38Usage, "unknown command"},
		{"no command", "", nil, t38Usage, "no command given"},
		{"unknown flag", "", []string{"extract", "-nope"}, t38Usage, "flag provided but not defined"},
		{"positional argument", "", []string{"extract", "extra"}, t38Usage, "positional arguments"},
		{"missing corpus", "", []string{"evaluate"}, t38Usage, "-corpus is required"},
		{"unknown split", "", []string{"evaluate", "-corpus", "testdata/corpus/corpus.json", "-split", "nope"}, t38Input, "unknown split"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := t38Run(t, tc.stdin, tc.args...)
			res.failed(t, tc.want)
			if tc.expect != "" && !strings.Contains(res.stderr, tc.expect) {
				t.Errorf("error %q does not mention %q", res.stderr, tc.expect)
			}
		})
	}
}

func TestT38EmptyBatchIsAValidEmptyResult(t *testing.T) {
	// An empty batch is honest empty output, not an error: the caller asked for
	// nothing and gets nothing.
	res := t38Run(t, `[]`, "extract").ok(t)
	var env t38Envelope
	if err := json.Unmarshal([]byte(res), &env); err != nil {
		t.Fatalf("decoding envelope: %v", err)
	}
	if strings.TrimSpace(string(env.Result)) != "[]" {
		t.Errorf("result = %s, want []", env.Result)
	}
}

func TestT38ConfigurationAndCorpusErrorsAreDistinct(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "absent.json")
	malformed := filepath.Join(dir, "malformed.json")
	if err := os.WriteFile(malformed, []byte("{"), 0o600); err != nil {
		t.Fatalf("writing config: %v", err)
	}
	unsupported := filepath.Join(dir, "unsupported.json")
	cfg := DefaultConfig()
	cfg.ConfigVersion = "99"
	b, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshalling config: %v", err)
	}
	if err := os.WriteFile(unsupported, b, 0o600); err != nil {
		t.Fatalf("writing config: %v", err)
	}
	for _, tc := range []struct {
		name string
		args []string
		want int
	}{
		{"missing config", []string{"extract", "-config", missing}, t38Config},
		{"malformed config", []string{"extract", "-config", malformed}, t38Config},
		{"unsupported config version", []string{"extract", "-config", unsupported}, t38Config},
		{"negative window", []string{"extract", "-window-hours", "-1"}, t38Config},
		{"threshold above one", []string{"extract", "-text-threshold", "5"}, t38Config},
		{"threshold below zero", []string{"extract", "-text-threshold", "-1"}, t38Config},
		{"negative batch bound", []string{"extract", "-max-articles", "-1"}, t38Config},
		{"negative diagnostic bound", []string{"extract", "-max-diagnostics", "-1"}, t38Config},
		{"missing corpus file", []string{"evaluate", "-corpus", missing}, t38Corpus},
		{"malformed corpus", []string{"evaluate", "-corpus", malformed}, t38Corpus},
		{"invalid corpus", []string{"evaluate", "-corpus", "testdata/dolphins-ir.json"}, t38Corpus},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t38Run(t, t38OneArticle, tc.args...).failed(t, tc.want)
		})
	}
}

func TestT38OutputFileIsWrittenInsteadOfStdout(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "result.json")
	res := t38Run(t, t38OneArticle, "extract", "-out", out).ok(t)
	if res != "" {
		t.Errorf("expected empty stdout with -out, got %d bytes", len(res))
	}
	b, err := os.ReadFile(out) // #nosec G304 -- path built by the test
	if err != nil {
		t.Fatalf("reading the output file: %v", err)
	}
	if !strings.Contains(string(b), `"mode"`) || !strings.Contains(string(b), `"extract"`) {
		t.Errorf("the output file is not the extract envelope:\n%s", b)
	}
	// An unwritable destination is an output error, not a silent success.
	got := t38Run(t, t38OneArticle, "extract", "-out", dir)
	got.failed(t, t38Output)
	if !strings.Contains(got.stderr, "writing") {
		t.Errorf("expected a write error, got %q", got.stderr)
	}
}

func TestT38DeprecatedModeFlagStillWorks(t *testing.T) {
	modern := t38Stdin(t, "dolphins-ir.json", "extract", "-raw").ok(t)
	for _, form := range [][]string{
		{"-mode", "extract"},
		{"-mode=extract"},
		{"--mode", "extract"},
		{"-input", "testdata/dolphins-ir.json", "-mode", "extract"},
	} {
		args := append(append([]string{}, form...), "-raw")
		got := t38Stdin(t, "dolphins-ir.json", args...).ok(t)
		if got != modern {
			t.Errorf("%v produced different output than the subcommand form", form)
		}
	}
	// An unknown mode is a usage error; evaluate has no legacy form because it
	// needs a corpus path rather than an article batch.
	t38Run(t, t38OneArticle, "-mode", "bogus").failed(t, t38Usage)
	t38Run(t, t38OneArticle, "-mode", "evaluate").failed(t, t38Usage)
	t38Run(t, t38OneArticle, "-mode").failed(t, t38Usage)
}

func TestT38OutputIsDeterministic(t *testing.T) {
	first := t38Stdin(t, "batch.json", "cluster").ok(t)
	for i := 0; i < 3; i++ {
		if got := t38Stdin(t, "batch.json", "cluster").ok(t); got != first {
			t.Fatalf("run %d produced different output", i)
		}
	}
}

func TestT38HelpDocumentsEveryCommandAndExitCode(t *testing.T) {
	res := t38Run(t, "", "help").ok(t)
	for _, cmd := range t38Commands {
		if !strings.Contains(res, cmd) {
			t.Errorf("help does not mention %q", cmd)
		}
	}
	for _, code := range []int{t38Usage, t38Input, t38Config, t38Corpus, t38Output} {
		if !strings.Contains(res, strconv.Itoa(code)) {
			t.Errorf("help does not document exit code %d", code)
		}
	}
	// A no-argument run points at the same command list rather than panicking.
	got := t38Run(t, "")
	got.failed(t, t38Usage)
	for _, cmd := range t38Commands {
		if !strings.Contains(got.stderr, cmd) {
			t.Errorf("the no-argument error does not name %q", cmd)
		}
	}
}

func TestT38ErrorDocumentIsMachineReadable(t *testing.T) {
	// A single article is a valid input that the match mode refuses, so the
	// failure is unambiguous and cannot be confused with a parse error.
	bad := t38Run(t, t38OneArticle, "match")
	bad.failed(t, t38Input)
	var doc struct {
		SchemaVersion string `json:"schema_version"`
		OK            bool   `json:"ok"`
		ExitCode      int    `json:"exit_code"`
		Error         string `json:"error"`
	}
	if err := json.Unmarshal([]byte(bad.stderr), &doc); err != nil {
		t.Fatalf("stderr is not a JSON error document: %v", err)
	}
	if doc.SchemaVersion != t38Schema {
		t.Errorf("error schema_version = %q, want %q", doc.SchemaVersion, t38Schema)
	}
	if doc.OK {
		t.Error("ok is true on a failed run")
	}
	if doc.ExitCode != t38Input {
		t.Errorf("error exit_code = %d, want %d", doc.ExitCode, t38Input)
	}
	if doc.Error == "" {
		t.Error("the error document carries no message")
	}
	// Exactly one document, newline terminated, so a pipeline can read one line.
	if strings.Count(strings.TrimRight(bad.stderr, "\n"), "\n") != 0 {
		t.Errorf("stderr holds %d lines, want 1", strings.Count(bad.stderr, "\n"))
	}
}
