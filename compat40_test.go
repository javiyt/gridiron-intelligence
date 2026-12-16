package gridironintelligence

// Compatibility tests for ticket #40: the JSON wire format and the config
// document are part of the public API even though no Go signature covers them.
//
// A consumer stores these documents, diffs them in review, and compares them
// across releases. A renamed field is a breaking change that no compiler in
// their build will report — the decode simply yields a zero value and the
// pipeline quietly produces nothing. These tests pin the field names and the
// config migration rules so that change fails here instead.
//
// The fixture is testdata/compat/v1.json. Regenerate it only when the change is
// intended:
//
//	go test . -run TestT40UpdateWireFixture -update

import (
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/apicontract"
)

// updateWire regenerates the committed wire-format fixture.
var updateWire = flag.Bool("update", false, "rewrite the committed JSON wire-format fixture")

// t40CompatPath is the committed wire-format fixture.
const t40CompatPath = "testdata/compat/v1.json"

// t40WireTypes are the types whose JSON field names a consumer depends on. The
// list is the contract: a type added here cannot have a field renamed without
// the fixture changing.
//
// The untagged types (CandidateIndexConfig, ObservedPersonConfig, StoryState,
// ValidationError) are included deliberately. They marshal with Go field names
// today, and a consumer who persists one of them is already depending on those
// names; adding a tag later is a wire change and must be a decision, not a
// side effect.
func t40WireTypes() map[string]any {
	return map[string]any{
		"Article":                 Article{},
		"Event":                   Event{},
		"Features":                Features{},
		"Match":                   Match{},
		"Config":                  Config{},
		"Limits":                  Limits{},
		"Diagnostic":              Diagnostic{},
		"Provenance":              Provenance{},
		"ConfigProvenance":        ConfigProvenance{},
		"StoryDelta":              StoryDelta{},
		"StoryGroup":              StoryGroup{},
		"StoryState":              StoryState{},
		"Team":                    Team{},
		"Observation":             Observation{},
		"AliasConflict":           AliasConflict{},
		"ValidationError":         ValidationError{},
		"RetrievalCorpusDocument": RetrievalCorpusDocument{},
		"CandidateIndexConfig":    CandidateIndexConfig{},
		"ObservedPersonConfig":    ObservedPersonConfig{},
	}
}

// t40WireFixture is the committed fixture's shape.
type t40WireFixture struct {
	// ContractVersion is the API contract the fixture belongs to.
	ContractVersion string `json:"contract_version"`
	// SchemaVersion names the fixture schema, so the fixture can change shape
	// without being mistaken for a wire change.
	SchemaVersion string `json:"schema_version"`
	// Types maps a type name to its sorted JSON field names.
	Types map[string][]string `json:"types"`
}

// t40WireNames returns the JSON field names of one type, in sorted order,
// exactly as they appear on the wire.
func t40WireNames(t *testing.T, v any) []string {
	t.Helper()
	typ := reflect.TypeOf(v)
	names := make([]string, 0, typ.NumField())
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		tag, tagged := field.Tag.Lookup("json")
		if tagged {
			name, _, _ := strings.Cut(tag, ",")
			if name == "-" {
				continue // never serialized
			}
			if name == "" {
				name = field.Name // an empty tag name falls back to the field
			}
			names = append(names, name)
			continue
		}
		if field.PkgPath != "" {
			continue // unexported: not part of the wire format
		}
		names = append(names, field.Name)
	}
	sort.Strings(names)
	return names
}

// t40WireFixtureBuild builds the fixture from the current types.
func t40WireFixtureBuild(t *testing.T) t40WireFixture {
	t.Helper()
	samples := t40WireTypes()
	f := t40WireFixture{
		ContractVersion: t40ContractVersion(t),
		SchemaVersion:   "1",
		Types:           map[string][]string{},
	}
	for name, v := range samples {
		f.Types[name] = t40WireNames(t, v)
	}
	return f
}

// TestT40UpdateWireFixture rewrites the committed wire-format fixture.
func TestT40UpdateWireFixture(t *testing.T) {
	if !*updateWire {
		t.Skip("pass -update to rewrite the committed wire-format fixture")
	}
	f := t40WireFixtureBuild(t)
	body, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		t.Fatalf("encoding the fixture: %v", err)
	}
	body = append(body, '\n')
	if err := os.MkdirAll(filepath.Dir(t40CompatPath), 0o755); err != nil {
		t.Fatalf("creating testdata/compat: %v", err)
	}
	if err := os.WriteFile(t40CompatPath, body, 0o644); err != nil {
		t.Fatalf("writing the fixture: %v", err)
	}
	t.Logf("rewrote %s", t40CompatPath)
}

// TestT40WireFormatIsPinned is the wire-format gate: every JSON field name a
// consumer may depend on must match the committed fixture.
func TestT40WireFormatIsPinned(t *testing.T) {
	want := t40ReadWireFixture(t)
	got := t40WireFixtureBuild(t)

	if got.ContractVersion != want.ContractVersion {
		t.Fatalf("fixture records contract %q, but the API contract is %q", want.ContractVersion, got.ContractVersion)
	}
	if want.SchemaVersion != got.SchemaVersion {
		t.Fatalf("fixture schema version is %q, this test reads schema %q", want.SchemaVersion, got.SchemaVersion)
	}

	names := make([]string, 0, len(want.Types))
	for name := range want.Types {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		w, ok := want.Types[name]
		if !ok {
			t.Fatalf("the fixture does not record %s", name)
		}
		g, ok := got.Types[name]
		if !ok {
			t.Fatalf("%s is no longer part of the wire contract", name)
		}
		if !reflect.DeepEqual(g, w) {
			t.Errorf("%s field names changed:\n  committed: %v\n  current:   %v", name, w, g)
		}
	}

	// A type dropped from the test's list would silently lose its pin.
	samples := t40WireTypes()
	if len(samples) != len(want.Types) {
		t.Fatalf("the test pins %d types but the fixture records %d", len(samples), len(want.Types))
	}
	for name := range samples {
		if _, ok := want.Types[name]; !ok {
			t.Fatalf("the fixture does not pin %s", name)
		}
	}
}

// TestT40CommittedGoldenFixturesRoundTrip proves the committed golden documents
// still decode, and re-encode to the same field names. This is the "old JSON
// fixtures must round-trip" requirement, checked against fixtures the release
// process already ships rather than against new ones invented here.
func TestT40CommittedGoldenFixturesRoundTrip(t *testing.T) {
	articles := readBatch(t)
	if len(articles) == 0 {
		t.Fatal("testdata/batch.json holds no articles")
	}

	// The article fixture must survive a decode/encode cycle unchanged, which
	// is what a consumer who stores articles and replays them depends on.
	body, err := json.Marshal(articles)
	if err != nil {
		t.Fatalf("re-encoding the batch: %v", err)
	}
	var again []Article
	dec := json.NewDecoder(strings.NewReader(string(body)))
	if err := dec.Decode(&again); err != nil {
		t.Fatalf("re-decoding the batch: %v", err)
	}
	if !reflect.DeepEqual(articles, again) {
		t.Fatalf("the article fixture does not round-trip:\n%s", diffJSON(t, again, articles))
	}

	// The golden extraction output pins the Event and Features wire format.
	// Features.Teams is a list of team ids, not a list of Team values: the
	// engine reports which teams it used, not their catalogue records.
	var golden []struct {
		Article     Article      `json:"article"`
		Events      []Event      `json:"events"`
		Teams       []string     `json:"teams"`
		Warnings    []string     `json:"warnings"`
		Diagnostics []Diagnostic `json:"diagnostics"`
	}
	readJSONFile(t, filepath.Join("testdata", "golden", "batch-extract.json"), &golden)
	if len(golden) == 0 {
		t.Fatal("the golden extraction fixture is empty")
	}
	for _, entry := range golden {
		out, err := json.Marshal(entry)
		if err != nil {
			t.Fatalf("re-encoding a golden entry: %v", err)
		}
		var back map[string]json.RawMessage
		if err := json.Unmarshal(out, &back); err != nil {
			t.Fatalf("re-decoding a golden entry: %v", err)
		}
		for _, key := range []string{"article", "events"} {
			if _, ok := back[key]; !ok {
				t.Fatalf("the golden fixture's %q key did not survive the round trip", key)
			}
		}
		// Every event in the fixture must survive the cycle unchanged.
		for i, ev := range entry.Events {
			body, err := json.Marshal(ev)
			if err != nil {
				t.Fatalf("re-encoding event %d: %v", i, err)
			}
			var evBack Event
			if err := json.Unmarshal(body, &evBack); err != nil {
				t.Fatalf("re-decoding event %d: %v", i, err)
			}
			if !reflect.DeepEqual(ev, evBack) {
				t.Fatalf("event %d does not round-trip:\n%s", i, diffJSON(t, evBack, ev))
			}
		}
	}

	// The match result fixture pins the Match wire format.
	var matchGolden Match
	readJSONFile(t, filepath.Join("testdata", "dolphins-ir-result.json"), &matchGolden)
	out, err := json.Marshal(matchGolden)
	if err != nil {
		t.Fatalf("re-encoding the match fixture: %v", err)
	}
	var matchBack Match
	if err := json.Unmarshal(out, &matchBack); err != nil {
		t.Fatalf("re-decoding the match fixture: %v", err)
	}
	if !reflect.DeepEqual(matchGolden, matchBack) {
		t.Fatalf("the match fixture does not round-trip:\n%s", diffJSON(t, matchBack, matchGolden))
	}
}

// TestT40ConfigMigrationPolicy pins how a config document from an older release
// is read. The rules are: a missing config_version is the supported version, an
// explicit supported version is accepted, and anything else is rejected rather
// than guessed at.
func TestT40ConfigMigrationPolicy(t *testing.T) {
	// A complete config document, from which the version field is varied. An
	// empty document is not a valid config — window_hours is required — so the
	// migration rules are tested against a config that is otherwise complete.
	// DefaultConfig leaves ConfigVersion empty and the field is omitempty, so
	// marshalling it produces exactly the document an older producer wrote.
	withoutVersion, err := json.Marshal(DefaultConfig())
	if err != nil {
		t.Fatalf("encoding the default config: %v", err)
	}
	if _, ok := jsonKey(t, withoutVersion, "config_version"); ok {
		t.Fatal("DefaultConfig writes a config_version key; an older producer wrote none")
	}
	withVersion := setJSONKey(t, withoutVersion, "config_version", `"`+SupportedConfigVersion+`"`)

	// Cases a consumer can legitimately send. Each must load and read as the
	// supported version.
	for name, doc := range map[string]string{
		"no version field":    string(withoutVersion),
		"explicit supported":  string(withVersion),
		"version with limits": string(setJSONKey(t, withVersion, "limits", `{"max_events":3}`)),
	} {
		var c Config
		if err := json.Unmarshal([]byte(doc), &c); err != nil {
			t.Fatalf("%s: decoding the config: %v", name, err)
		}
		if got := c.EffectiveConfigVersion(); got != SupportedConfigVersion {
			t.Fatalf("%s: effective version is %q, want %q", name, got, SupportedConfigVersion)
		}
		if err := ValidateConfig(c); err != nil {
			t.Fatalf("%s: a supported config does not validate: %v", name, err)
		}
	}

	// A document that omits config_version entirely must still read as the
	// supported version even when it is otherwise minimal, because an older
	// producer never wrote the field at all.
	var bare Config
	if err := json.Unmarshal([]byte(`{"window_hours":24}`), &bare); err != nil {
		t.Fatalf("decoding a minimal config: %v", err)
	}
	if bare.ConfigVersion != "" {
		t.Fatalf("a config with no version field decoded to %q, want the empty string", bare.ConfigVersion)
	}
	if got := bare.EffectiveConfigVersion(); got != SupportedConfigVersion {
		t.Fatalf("EffectiveConfigVersion() = %q, want %q", got, SupportedConfigVersion)
	}

	// An unknown version is rejected, not silently upgraded. Guessing would run
	// the consumer's data through rules it was never written for.
	for _, version := range []string{"0", "2", "1.0", "v1"} {
		doc := `{"config_version":"` + version + `","window_hours":24}`
		var c Config
		if err := json.Unmarshal([]byte(doc), &c); err != nil {
			t.Fatalf("decoding %s: %v", doc, err)
		}
		if err := ValidateConfig(c); err == nil {
			t.Fatalf("config_version %q validated; an unsupported version must be rejected", version)
		} else if !errors.Is(err, ErrUnsupportedConfigVersion) {
			t.Fatalf("config_version %q: got %v, want an error wrapping ErrUnsupportedConfigVersion", version, err)
		}
		if _, err := New(c); err == nil {
			t.Fatalf("New accepted config_version %q", version)
		}
	}
}

// TestT40ConfigRoundTrip pins the config document itself: a config decoded from
// JSON and re-encoded must carry the same information, so a consumer that stores
// configs can compare them across runs.
func TestT40ConfigRoundTrip(t *testing.T) {
	c := DefaultConfig()
	c.ConfigVersion = SupportedConfigVersion
	c.Limits = DefaultLimits()

	body, err := json.Marshal(c)
	if err != nil {
		t.Fatalf("encoding the config: %v", err)
	}
	var back Config
	if err := json.Unmarshal(body, &back); err != nil {
		t.Fatalf("decoding the config back: %v", err)
	}
	if !reflect.DeepEqual(c, back) {
		t.Fatalf("the config does not round-trip:\n%s", diffJSON(t, back, c))
	}

	// The wire names must be the documented ones, not Go field names.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatalf("decoding the config keys: %v", err)
	}
	for _, key := range []string{"teams", "rules", "roles", "window_hours", "text_threshold", "config_version", "limits"} {
		if _, ok := raw[key]; !ok {
			t.Fatalf("the config document has no %q key; its keys are %v", key, keysOf(raw))
		}
	}
	for _, key := range []string{"Teams", "ConfigVersion", "Limits"} {
		if _, ok := raw[key]; ok {
			t.Fatalf("the config document leaked the Go field name %q", key)
		}
	}
}

// TestT40LimitsResolveIsPinned pins the limit defaults a consumer inherits when
// it leaves a limit unset. Resolve fills every non-positive field, so a
// zero-valued Limits is the same as the documented defaults.
func TestT40LimitsResolveIsPinned(t *testing.T) {
	resolved := Limits{}.Resolve()
	defaults := DefaultLimits()
	if !reflect.DeepEqual(resolved, defaults) {
		t.Fatalf("resolving an empty Limits gives %+v, want the defaults %+v", resolved, defaults)
	}
	// Resolve must be idempotent: resolving twice cannot change the answer.
	if again := resolved.Resolve(); !reflect.DeepEqual(again, resolved) {
		t.Fatalf("Resolve is not idempotent:\n first: %+v\nsecond: %+v", resolved, again)
	}
	// A positive value is kept, never widened.
	partial := Limits{MaxEvents: 2}.Resolve()
	if partial.MaxEvents != 2 {
		t.Fatalf("Resolve widened MaxEvents to %d, want 2", partial.MaxEvents)
	}
	if partial.MaxCandidates != defaults.MaxCandidates {
		t.Fatalf("Resolve did not fill MaxCandidates: %+v", partial)
	}
}

// TestT40EngineReportsItsContract pins what an engine tells a consumer about
// itself. A consumer that stores results must be able to record which contract
// produced them, and these three values are how.
func TestT40EngineReportsItsContract(t *testing.T) {
	e := newEngine(t)
	if got := e.ConfigVersion(); got != SupportedConfigVersion {
		t.Fatalf("ConfigVersion() = %q, want %q", got, SupportedConfigVersion)
	}
	if got := e.Limits(); !reflect.DeepEqual(got, DefaultLimits()) {
		t.Fatalf("Limits() = %+v, want %+v", got, DefaultLimits())
	}
	p := e.Provenance()
	if p.ConfigVersion != SupportedConfigVersion {
		t.Fatalf("Provenance().ConfigVersion = %q, want %q", p.ConfigVersion, SupportedConfigVersion)
	}
	if p.FingerprintVersion != FingerprintVersion() {
		t.Fatalf("Provenance().FingerprintVersion = %q, want %q", p.FingerprintVersion, FingerprintVersion())
	}
	if p.TaxonomyVersion != EventTaxonomy().Version {
		t.Fatalf("Provenance().TaxonomyVersion = %q, want %q", p.TaxonomyVersion, EventTaxonomy().Version)
	}
	if len(p.ConfigSHA256) != 64 {
		t.Fatalf("ConfigSHA256 = %q, want a 64-character digest", p.ConfigSHA256)
	}
}

// TestT40FacadeContractVersionMatchesTheContractDocument ties the constant a
// consumer reads to the version the contract document is written under. The two
// can drift: the document names its version in a header comment and the facade
// names it in code, and nothing else would notice if they disagreed.
func TestT40FacadeContractVersionMatchesTheContractDocument(t *testing.T) {
	if APIContractVersion != apicontract.ContractVersion {
		t.Fatalf("APIContractVersion = %q, but the contract document is written under %q",
			APIContractVersion, apicontract.ContractVersion)
	}
	// The contract document must also name the version in its header, so a
	// reader of the file alone knows which contract it is.
	body, err := os.ReadFile(filepath.Join("internal", "apicontract", "testdata", apicontract.GoldenName))
	if err != nil {
		t.Fatalf("reading the contract document: %v", err)
	}
	first, _, _ := strings.Cut(string(body), "\n")
	if !strings.Contains(first, apicontract.ContractVersion) {
		t.Fatalf("the contract document header does not name %q: %q", apicontract.ContractVersion, first)
	}
	if !strings.Contains(first, "v1") && APIContractVersion != "v1" {
		t.Fatalf("the contract document header does not name the API contract version: %q", first)
	}
}

// TestT40DiagnosticCodesAreStable pins the code set a consumer switches on. The
// codes are strings on the wire and in logs, so renumbering or renaming one is
// a breaking change for anyone who stores diagnostics.
func TestT40DiagnosticCodesAreStable(t *testing.T) {
	codes := DiagnosticCodes()
	if len(codes) != 12 {
		t.Fatalf("DiagnosticCodes() returned %d codes, want 12", len(codes))
	}
	seen := map[string]bool{}
	for _, c := range codes {
		if string(c) == "" {
			t.Fatal("an empty diagnostic code")
		}
		if seen[string(c)] {
			t.Fatalf("duplicate diagnostic code %q", c)
		}
		seen[string(c)] = true
	}
	// The list must be stable across calls, or a consumer cannot cache it.
	again := DiagnosticCodes()
	if !reflect.DeepEqual(codes, again) {
		t.Fatalf("DiagnosticCodes() is not stable:\n first: %v\nsecond: %v", codes, again)
	}
}

// t40ReadWireFixture reads the committed wire-format fixture.
func t40ReadWireFixture(t *testing.T) t40WireFixture {
	t.Helper()
	body, err := os.ReadFile(t40CompatPath) // #nosec G304 -- committed fixture
	if err != nil {
		t.Fatalf("reading %s: %v", t40CompatPath, err)
	}
	var f t40WireFixture
	if err := json.Unmarshal(body, &f); err != nil {
		t.Fatalf("decoding %s: %v", t40CompatPath, err)
	}
	return f
}

// t40ContractVersion returns the API contract version this repository pins. It
// is read from the contract package rather than restated here, so the fixture
// cannot drift from the code that defines the contract.
func t40ContractVersion(t *testing.T) string {
	t.Helper()
	return apicontract.ContractVersion
}

// jsonKey returns one key of a JSON object, reporting whether it was present.
func jsonKey(t *testing.T, body []byte, key string) (json.RawMessage, bool) {
	t.Helper()
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(body, &obj); err != nil {
		t.Fatalf("decoding the config: %v", err)
	}
	v, ok := obj[key]
	return v, ok
}

// setJSONKey adds or replaces one key in a JSON object, producing the document
// a producer that writes config_version would have written.
func setJSONKey(t *testing.T, body []byte, key, value string) []byte {
	t.Helper()
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(body, &obj); err != nil {
		t.Fatalf("decoding the config: %v", err)
	}
	obj[key] = json.RawMessage(value)
	out, err := json.Marshal(obj)
	if err != nil {
		t.Fatalf("re-encoding the config: %v", err)
	}
	return out
}

// keysOf returns the sorted keys of a decoded JSON object.
func keysOf(m map[string]json.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
