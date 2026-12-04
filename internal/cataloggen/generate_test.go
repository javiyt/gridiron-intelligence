package cataloggen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
)

func fixtureFiles() Files {
	marshal := func(teams []domain.Team) []byte {
		// MarshalIndent via marshalTeams keeps the fixture byte form stable.
		b, err := marshalTeams(teams)
		if err != nil {
			panic(err)
		}
		return b
	}
	pro := []domain.Team{{ID: "nfl.alpha_wolves", Competition: domain.NFL, City: "Alpha", Nickname: "Wolves", Name: "Alpha Wolves", Season: "2026"}}
	ncaa := []domain.Team{{ID: "ncaa.beta_bears", Competition: domain.NCAA, School: "Beta", City: "Beta", Nickname: "Bears", Name: "Beta Bears", Conference: "CAA", Division: "FCS", Season: "2026"}}
	return Files{
		"nfl.json":          marshal(pro),
		"ncaa_fcs_caa.json": marshal(ncaa),
	}
}

func writeDir(t *testing.T, dir string, files map[string][]byte) {
	t.Helper()
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// TestCompareIdentical: a directory holding exactly the regenerated files
// reports no drift.
func TestCompareIdentical(t *testing.T) {
	files := fixtureFiles()
	dir := t.TempDir()
	m := map[string][]byte{}
	for n, b := range files {
		m[n] = b
	}
	writeDir(t, dir, m)
	if err := Compare(dir, files); err != nil {
		t.Fatalf("identical tree must not report drift: %v", err)
	}
}

// TestCompareReportsChangedRecord: a committed file with a changed team
// record (wrong subdivision) is reported with the affected id.
func TestCompareReportsChangedRecord(t *testing.T) {
	files := fixtureFiles()
	dir := t.TempDir()
	m := map[string][]byte{}
	for n, b := range files {
		m[n] = b
	}
	// Rewrite the FCS file with a misclassified subdivision.
	bad := `[
  {
    "id": "ncaa.beta_bears",
    "competition": "NCAA",
    "school": "Beta",
    "city": "Beta",
    "nickname": "Bears",
    "name": "Beta Bears",
    "conference": "CAA",
    "division": "FBS",
    "season": "2026"
  }
]
`
	m["ncaa_fcs_caa.json"] = []byte(bad)
	writeDir(t, dir, m)
	err := Compare(dir, files)
	if err == nil {
		t.Fatal("changed record must be reported")
	}
	s := err.Error()
	if !strings.Contains(s, "ncaa_fcs_caa.json") || !strings.Contains(s, "ncaa.beta_bears") {
		t.Fatalf("error must name the file and the affected id: %s", s)
	}
	if !strings.Contains(s, "changed records") {
		t.Fatalf("error must classify the drift as a changed record: %s", s)
	}
}

// TestCompareReportsMissingAndUnexpected: an id dropped from the committed
// file is reported missing, and an id present only in a committed file is
// reported unexpected; an unexpected team file lists its ids.
func TestCompareReportsMissingAndUnexpected(t *testing.T) {
	files := fixtureFiles()
	dir := t.TempDir()
	writeDir(t, dir, map[string][]byte{
		"nfl.json": files["nfl.json"],
		// The FCS file lost its only team.
		"ncaa_fcs_caa.json": []byte("[]\n"),
		// A file the snapshots do not produce.
		"ncaa_fbs_mac.json": []byte(`[
  {
    "id": "ncaa.stale_foxes",
    "competition": "NCAA",
    "school": "Stale",
    "city": "Stale",
    "nickname": "Foxes",
    "name": "Stale Foxes",
    "conference": "MAC",
    "division": "FBS",
    "season": "2026"
  }
]
`),
	})
	err := Compare(dir, files)
	if err == nil {
		t.Fatal("missing/unexpected drift must be reported")
	}
	s := err.Error()
	for _, want := range []string{
		"ncaa_fcs_caa.json", "ncaa.beta_bears", "missing ids",
		"ncaa_fbs_mac.json", "unexpected team file", "ncaa.stale_foxes",
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("error missing %q: %s", want, s)
		}
	}
}
