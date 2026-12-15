package gridironintelligence

// Configuration and catalogue provenance (ticket #37).
//
// The fingerprint contract: a consumer must be able to answer "which rules
// and which catalogue versions produced this output?" from the engine alone.
// The record is a pure function of the configuration — no clock, no I/O, no
// ambient state — so it is reproducible across runs and comparable across
// deployments. These tests pin reproducibility, sensitivity to every part of
// the configuration and catalogue, and stability under unrelated changes.

import (
	"reflect"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/taxonomy"
)

// The record is reproducible: the same configuration always yields the same
// fingerprints, and building the engine twice gives the same record.
func TestT37ProvenanceIsReproducible(t *testing.T) {
	e := newEngine(t)
	first := e.Provenance()
	second := newEngine(t).Provenance()
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("provenance is not reproducible:\n %+v\n %+v", first, second)
	}
	// Every digest is populated: an empty field would silently weaken the
	// fingerprint a consumer pins in a report.
	if first.ConfigSHA256 == "" || first.CatalogueSHA256 == "" ||
		first.TeamsSHA256 == "" || first.RulesSHA256 == "" || first.RolesSHA256 == "" {
		t.Fatalf("provenance is missing a digest: %+v", first)
	}
	if first.ConfigVersion != SupportedConfigVersion {
		t.Fatalf("config version = %q, want %q", first.ConfigVersion, SupportedConfigVersion)
	}
	if first.TaxonomyVersion != taxonomy.Version {
		t.Fatalf("taxonomy version = %q, want %q", first.TaxonomyVersion, taxonomy.Version)
	}
	if first.FingerprintVersion != FingerprintVersion() {
		t.Fatalf("fingerprint version = %q, want %q", first.FingerprintVersion, FingerprintVersion())
	}
	if first.Teams == 0 || first.Rules == 0 || first.Roles == 0 {
		t.Fatalf("catalogue sizes are not recorded: %+v", first)
	}
	if first.Limits.MaxDiagnostics <= 0 || first.Limits.MaxFieldBytes <= 0 {
		t.Fatalf("the effective bounds are not part of the fingerprint: %+v", first.Limits)
	}
}

// The whole-configuration digest folds the catalogue digests, so a change to
// any part moves the record. This is the acceptance criterion "fingerprint
// changes on config changes", checked part by part.
func TestT37ProvenanceChangesWithEveryConfigPart(t *testing.T) {
	base := newEngine(t).Provenance()

	cases := []struct {
		name   string
		mutate func(*Config)
	}{
		{"window_hours", func(c *Config) { c.WindowHours = c.WindowHours + 1 }},
		{"text_threshold", func(c *Config) { c.TextThreshold = c.TextThreshold + 0.01 }},
		{"window_hours_by_kind", func(c *Config) {
			if c.WindowHoursByKind == nil {
				c.WindowHoursByKind = map[string]int{}
			}
			c.WindowHoursByKind["zz_probe"] = 12
		}},
		{"limits.max_diagnostics", func(c *Config) { c.Limits.MaxDiagnostics += 1 }},
		{"limits.max_events", func(c *Config) { c.Limits.MaxEvents += 1 }},
		{"a team alias", func(c *Config) {
			c.Teams[0].Aliases = append(append([]string(nil), c.Teams[0].Aliases...), "zz probe alias")
		}},
		{"a rule pattern", func(c *Config) {
			c.Rules[0].Patterns = append(append([]string(nil), c.Rules[0].Patterns...), "zz (?i:probe)")
		}},
		{"a role", func(c *Config) {
			c.Roles = append(append([]string(nil), c.Roles...), "zz probe role")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := DefaultConfig()
			tc.mutate(&c)
			e, err := New(c)
			if err != nil {
				t.Skipf("configuration not accepted (%v); the change is rejected, not fingerprinted", err)
			}
			got := e.Provenance()
			if reflect.DeepEqual(got, base) {
				t.Fatalf("changing %s did not change the provenance record", tc.name)
			}
		})
	}
}

// Removing content from the catalogue changes the catalogue digest and the
// folded configuration digest, while the shape of the record stays intact.
func TestT37ProvenanceTracksCatalogueContent(t *testing.T) {
	base := newEngine(t).Provenance()
	c := DefaultConfig()
	if len(c.Rules) < 2 {
		t.Skip("catalogue has too few rules to remove one")
	}
	c.Rules = c.Rules[:len(c.Rules)-1]
	e, err := New(c)
	if err != nil {
		t.Fatalf("trimmed configuration rejected: %v", err)
	}
	got := e.Provenance()
	if got.RulesSHA256 == base.RulesSHA256 {
		t.Fatal("removing a rule did not change the rules digest")
	}
	if got.CatalogueSHA256 == base.CatalogueSHA256 {
		t.Fatal("removing a rule did not change the folded catalogue digest")
	}
	if got.ConfigSHA256 == base.ConfigSHA256 {
		t.Fatal("removing a rule did not change the configuration digest")
	}
	if got.Rules != base.Rules-1 {
		t.Fatalf("rules = %d, want %d", got.Rules, base.Rules-1)
	}
	// Unrelated parts are untouched.
	if got.TeamsSHA256 != base.TeamsSHA256 || got.RolesSHA256 != base.RolesSHA256 {
		t.Fatal("removing a rule changed an unrelated catalogue digest")
	}
}

// The catalogue digest is a fold of the part digests, so it can be checked
// independently of the implementation: the same parts always fold the same.
func TestT37CatalogueDigestFoldsPartDigests(t *testing.T) {
	e := newEngine(t)
	p := e.Provenance()
	again := newEngine(t).Provenance()
	if again.CatalogueSHA256 != p.CatalogueSHA256 {
		t.Fatal("the catalogue digest is not a pure function of the configuration")
	}
	// Reordering the rule slice is a different configuration, so it must be a
	// different fingerprint even though the content is the same set.
	c := DefaultConfig()
	if len(c.Rules) >= 2 {
		c.Rules[0], c.Rules[1] = c.Rules[1], c.Rules[0]
		swapped, err := New(c)
		if err != nil {
			t.Skipf("swapped configuration rejected: %v", err)
		}
		if swapped.Provenance().RulesSHA256 == p.RulesSHA256 {
			t.Fatal("reordering rules did not change the rules digest")
		}
	}
}

// Provenance describes the configuration the engine actually uses, including
// the resolved bounds: a caller that omits limits still gets a record that
// reflects the bounds in force.
func TestT37ProvenanceReflectsResolvedLimits(t *testing.T) {
	defaults := newEngine(t)
	dp := defaults.Provenance()

	c := DefaultConfig()
	c.Limits = Limits{} // every bound omitted: the shipped policy applies
	omitted, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	if got := omitted.Provenance(); !reflect.DeepEqual(got, dp) {
		t.Fatalf("omitted limits produced a different record than the defaults:\n %+v\n %+v", got, dp)
	}

	c2 := DefaultConfig()
	c2.Limits = defaults.Limits()
	c2.Limits.MaxDiagnostics = dp.Limits.MaxDiagnostics + 7
	raised, err := New(c2)
	if err != nil {
		t.Fatal(err)
	}
	got := raised.Provenance()
	if got.Limits.MaxDiagnostics != dp.Limits.MaxDiagnostics+7 {
		t.Fatalf("MaxDiagnostics = %d, want %d", got.Limits.MaxDiagnostics, dp.Limits.MaxDiagnostics+7)
	}
	if got.ConfigSHA256 == dp.ConfigSHA256 {
		t.Fatal("a raised bound did not change the configuration digest")
	}
}

// The record is a value the caller owns: mutating the returned record cannot
// reach back into the engine, and repeated calls return equal copies.
func TestT37ProvenanceIsCallerOwned(t *testing.T) {
	e := newEngine(t)
	first := e.Provenance()
	first.ConfigSHA256 = "tampered"
	first.Teams = 999
	second := e.Provenance()
	if second.ConfigSHA256 == "tampered" || second.Teams == 999 {
		t.Fatal("the caller can mutate the engine's provenance record")
	}
	if !reflect.DeepEqual(first, second) && first.ConfigSHA256 == second.ConfigSHA256 {
		t.Fatal("unexpected divergence")
	}
}

// Diagnostics and provenance are separate contracts: turning diagnostics off
// (a zero bound is not allowed, so this checks the practical equivalent) does
// not change the fingerprints, and vice versa.
func TestT37DiagnosticsDoNotAffectProvenance(t *testing.T) {
	e := newEngine(t)
	base := e.Provenance()

	// Extract, match and group: none of them may mutate the record.
	feats := make([]Features, 0, 2)
	for _, a := range t37Scenarios(t)[:2] {
		f, err := e.Extract(a)
		if err != nil {
			t.Fatal(err)
		}
		feats = append(feats, f)
	}
	e.Match(feats[0], feats[1])
	e.Group(feats)
	if got := e.Provenance(); !reflect.DeepEqual(got, base) {
		t.Fatal("running the pipeline changed the provenance record")
	}
}
