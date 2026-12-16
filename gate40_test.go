package gridironintelligence

// Command-line tests for the release evaluation gate (ticket #40).
//
// The gate is the step that stands between a commit and a tag, so its exit
// codes are part of its contract: a release script must be able to tell "the
// thresholds are not met" from "the report could not be read" from "the command
// was invoked wrong". These tests build the command and check all three.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/release"
)

// TestT40GateCommandPassesOnTheCommittedReport runs the gate with no arguments,
// which is how a release script calls it.
func TestT40GateCommandPassesOnTheCommittedReport(t *testing.T) {
	root := repo39Root(t)
	got := t39Run(t, root, "gate")
	if got.code != 0 {
		t.Fatalf("girelease gate exited %d, want 0\nstderr: %s", got.code, got.stderr)
	}
	if !strings.Contains(got.stdout, "PASS") {
		t.Errorf("the gate report does not say PASS: %q", got.stdout)
	}
	if !strings.Contains(got.stdout, release.GateVersion) {
		t.Errorf("the gate report does not name the gate version: %q", got.stdout)
	}
	if got.stderr != "" {
		t.Errorf("a passing gate wrote to stderr: %q", got.stderr)
	}
}

// TestT40GateCommandExitsSevenOnAShortfall is the exit code a release script
// tests: 7 means the thresholds are not met, which is a decision, not a
// malfunction.
func TestT40GateCommandExitsSevenOnAShortfall(t *testing.T) {
	dir := t.TempDir()
	// A report with nothing measured: every ratio is undefined, so every
	// threshold fails.
	path := filepath.Join(dir, "empty.json")
	if err := os.WriteFile(path, []byte(`{"meta":{"split":"all"}}`), 0o644); err != nil {
		t.Fatalf("writing the fixture: %v", err)
	}

	got := t39Run(t, dir, "gate", "-baseline", path)
	if got.code != 7 {
		t.Fatalf("girelease gate exited %d, want 7\nstderr: %s", got.code, got.stderr)
	}
	// The report goes to stdout whether it passes or fails.
	if !strings.Contains(got.stdout, "FAIL") {
		t.Errorf("the gate report does not say FAIL: %q", got.stdout)
	}
	if !strings.Contains(got.stdout, "not measured") {
		t.Errorf("the gate report does not say the metrics were not measured: %q", got.stdout)
	}
	// The verdict is also a machine-readable document on stderr.
	var doc struct {
		SchemaVersion string `json:"schema_version"`
		OK            *bool  `json:"ok"`
		ExitCode      int    `json:"exit_code"`
		Error         string `json:"error"`
	}
	if err := json.Unmarshal([]byte(got.stderr), &doc); err != nil {
		t.Fatalf("the failure is not one JSON document: %v\n%s", err, got.stderr)
	}
	if doc.OK != nil && *doc.OK {
		t.Error("a failing gate reports ok=true")
	}
	if doc.ExitCode != 7 {
		t.Errorf("the failure document says exit_code %d, want 7", doc.ExitCode)
	}
	if !strings.Contains(doc.Error, "gate not met") {
		t.Errorf("the failure document does not name the gate: %q", doc.Error)
	}
}

// TestT40GateCommandSeparatesGateFailuresFromReadFailures proves the two
// failures a release script must distinguish carry different exit codes.
func TestT40GateCommandSeparatesGateFailuresFromReadFailures(t *testing.T) {
	dir := t.TempDir()
	for name, args := range map[string][]string{
		"a report that does not meet the thresholds": {"-baseline", filepath.Join(dir, "empty.json")},
		"a report that cannot be read":               {"-baseline", filepath.Join(dir, "absent.json")},
		"a report that is not JSON":                  {"-baseline", filepath.Join(dir, "broken.json")},
	} {
		t.Run(name, func(t *testing.T) {
			switch args[1] {
			case filepath.Join(dir, "empty.json"):
				if err := os.WriteFile(args[1], []byte(`{}`), 0o644); err != nil {
					t.Fatalf("writing the fixture: %v", err)
				}
			case filepath.Join(dir, "broken.json"):
				if err := os.WriteFile(args[1], []byte(`{"extraction":`), 0o644); err != nil {
					t.Fatalf("writing the fixture: %v", err)
				}
			}
			got := t39Run(t, dir, append([]string{"gate"}, args...)...)
			want := 7
			if args[1] != filepath.Join(dir, "empty.json") {
				want = 6 // an unreadable report is an output failure, not a gate verdict
			}
			if got.code != want {
				t.Errorf("girelease gate %v exited %d, want %d\nstderr: %s", args, got.code, want, got.stderr)
			}
		})
	}
}

// TestT40GateCommandEmitsJSON checks the machine-readable form, which is what a
// release log records.
func TestT40GateCommandEmitsJSON(t *testing.T) {
	root := repo39Root(t)
	got := t39Run(t, root, "gate", "-json")
	if got.code != 0 {
		t.Fatalf("girelease gate -json exited %d, want 0\nstderr: %s", got.code, got.stderr)
	}
	var doc release.GateResult
	if err := json.Unmarshal([]byte(got.stdout), &doc); err != nil {
		t.Fatalf("the gate result is not JSON: %v\n%s", err, got.stdout)
	}
	if doc.GateVersion != release.GateVersion {
		t.Errorf("gate version = %q, want %q", doc.GateVersion, release.GateVersion)
	}
	if doc.Checked != len(release.DefaultThresholds()) {
		t.Errorf("the gate checked %d thresholds, want %d", doc.Checked, len(release.DefaultThresholds()))
	}
	if !doc.Passed() {
		t.Errorf("the committed report did not pass: %+v", doc.Violations)
	}
}

// TestT40GateCommandRejectsBadInvocation checks the usage class, so a typo in a
// release script is not mistaken for a failing gate.
func TestT40GateCommandRejectsBadInvocation(t *testing.T) {
	root := repo39Root(t)
	for name, args := range map[string][]string{
		"a positional argument": {"gate", "extra"},
		"an unknown flag":       {"gate", "-nope"},
	} {
		t.Run(name, func(t *testing.T) {
			got := t39Run(t, root, args...)
			if got.code != 1 {
				t.Errorf("girelease %v exited %d, want 1 (usage)\nstderr: %s", args, got.code, got.stderr)
			}
		})
	}
}

// TestT40GateCommandIsAdvertised checks the gate appears in the usage text and
// the command list, so a maintainer can discover it.
func TestT40GateCommandIsAdvertised(t *testing.T) {
	root := repo39Root(t)
	got := t39Run(t, root, "help")
	if got.code != 0 {
		t.Fatalf("girelease help exited %d, want 0\nstderr: %s", got.code, got.stderr)
	}
	for _, want := range []string{"gate", "-baseline", release.BaselineName, "7  gate"} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("girelease help does not mention %q", want)
		}
	}
}

// TestT40GateCommandIsListedInCommands checks an unknown command names the gate
// among the accepted ones.
func TestT40GateCommandIsListedInCommands(t *testing.T) {
	root := repo39Root(t)
	got := t39Run(t, root, "nonsense")
	if got.code != 1 {
		t.Fatalf("girelease nonsense exited %d, want 1", got.code)
	}
	if !strings.Contains(got.stderr, "gate") {
		t.Errorf("the usage error does not list the gate: %q", got.stderr)
	}
}
