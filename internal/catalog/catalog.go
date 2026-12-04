// Package catalog holds the static, embedded seed catalogues: one JSON file
// per professional league (nfl.json, cfl.json, ufl.json), one JSON file per
// NCAA subdivision and conference (ncaa_fbs_*.json, ncaa_fcs_*.json), the
// rule catalogue (rules.json) and the source provenance record
// (provenance.json). Catalogues are configuration, not state: they are
// static, validated and shipped in the build via go:embed so the library
// works with no file I/O (ARCHITECTURE.md, A1/B2).
//
// The NCAA team files are produced by the deterministic generator tool
// (cmd/gencatalog) from official NCAA FBS/FCS standings snapshots
// (internal/catalog/snapshots) plus verified team metadata
// (internal/cataloggen/enrichment.go). Regenerating the tool with the same
// inputs must produce byte-identical files.
package catalog

import (
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
)

//go:embed nfl.json cfl.json ufl.json ncaa_*.json rules.json provenance.json
var data embed.FS

//go:embed snapshots/*.html
var snapshots embed.FS

// fileSpec describes one embedded team file: the competition it must
// contain, the NCAA subdivision it encodes ("" for professional leagues)
// and the normalized conference id it encodes ("" for professional leagues
// and independent programs).
type fileSpec struct {
	name        string // file name, for error messages
	competition domain.Competition
	division    string
	conference  string
}

// ncaaFileSpec parses an NCAA team file name of the form
// ncaa_fbs_<conference>.json or ncaa_fcs_<conference>.json.
func ncaaFileSpec(name string) (fileSpec, bool) {
	const fbsPrefix, fcsPrefix = "ncaa_fbs_", "ncaa_fcs_"
	var spec fileSpec
	switch {
	case strings.HasPrefix(name, fbsPrefix) && strings.HasSuffix(name, ".json"):
		spec = fileSpec{name: name, competition: domain.NCAA, division: "FBS"}
		spec.conference = strings.TrimSuffix(strings.TrimPrefix(name, fbsPrefix), ".json")
	case strings.HasPrefix(name, fcsPrefix) && strings.HasSuffix(name, ".json"):
		spec = fileSpec{name: name, competition: domain.NCAA, division: "FCS"}
		spec.conference = strings.TrimSuffix(strings.TrimPrefix(name, fcsPrefix), ".json")
	default:
		return fileSpec{}, false
	}
	if spec.conference == "" || strings.Contains(spec.conference, ".") {
		return fileSpec{}, false
	}
	return spec, true
}

// teamFiles lists the embedded team files in the deterministic load order:
// professional leagues first (nfl, cfl, ufl), then NCAA FBS files and NCAA
// FCS files in sorted name order.
func teamFiles() ([]fileSpec, error) {
	pro := []fileSpec{
		{name: "nfl.json", competition: domain.NFL},
		{name: "cfl.json", competition: domain.CFL},
		{name: "ufl.json", competition: domain.UFL},
	}
	var fbs, fcs []string
	entries, err := data.ReadDir(".")
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		if spec, ok := ncaaFileSpec(e.Name()); ok {
			if spec.division == "FBS" {
				fbs = append(fbs, e.Name())
			} else {
				fcs = append(fcs, e.Name())
			}
		}
	}
	// Verify the professional files are actually embedded.
	for _, spec := range pro {
		if _, err := data.ReadFile(spec.name); err != nil {
			return nil, fmt.Errorf("catalog: required team file %s is missing: %w", spec.name, err)
		}
	}
	if len(fbs) == 0 {
		return nil, fmt.Errorf("catalog: no NCAA FBS team files (ncaa_fbs_*.json) embedded")
	}
	if len(fcs) == 0 {
		return nil, fmt.Errorf("catalog: no NCAA FCS team files (ncaa_fcs_*.json) embedded")
	}
	sort.Strings(fbs)
	sort.Strings(fcs)
	out := pro
	for _, n := range fbs {
		out = append(out, mustSpec(n))
	}
	for _, n := range fcs {
		out = append(out, mustSpec(n))
	}
	return out, nil
}

func mustSpec(name string) fileSpec {
	spec, ok := ncaaFileSpec(name)
	if !ok {
		panic("unreachable: " + name)
	}
	return spec
}

// confID normalizes a conference display name to its file-segment id:
// lowercase, non-alphanumerics collapsed to single underscores
// ("Big 12" -> "big_12", "Pac-12" -> "pac_12", "CUSA" -> "cusa").
func confID(conference string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(conference) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			continue
		}
		if b.Len() > 0 && b.String()[b.Len()-1] != '_' {
			b.WriteByte('_')
		}
	}
	id := strings.Trim(b.String(), "_")
	return id
}

// validateTeam checks one team record against its file spec and the shared
// field contract, returning a descriptive error on violation.
func validateTeam(spec fileSpec, t domain.Team, idx int) error {
	f := fmt.Sprintf("%s: teams[%d]", spec.name, idx)
	if strings.TrimSpace(t.ID) == "" {
		return fmt.Errorf("%s.id: is required and must not be empty", f)
	}
	if t.Competition != spec.competition {
		return fmt.Errorf("%s.competition: %s does not match file competition %s", f, t.Competition, spec.competition)
	}
	if !strings.HasPrefix(t.ID, t.Competition.Prefix()+".") {
		return fmt.Errorf("%s.id: must be qualified with the competition prefix %s", f, t.Competition.Prefix())
	}
	if strings.TrimSpace(t.City) == "" {
		return fmt.Errorf("%s.city: is required and must not be empty", f)
	}
	if strings.TrimSpace(t.Nickname) == "" {
		return fmt.Errorf("%s.nickname: is required and must not be empty", f)
	}
	if strings.TrimSpace(t.Name) == "" {
		return fmt.Errorf("%s.name: is required and must not be empty", f)
	}
	base := t.City
	if t.School != "" {
		base = t.School
	}
	if normSpace(t.Name) != normSpace(base+" "+t.Nickname) {
		return fmt.Errorf("%s.name: %q must be %q and %q joined by a space", f, t.Name, base, t.Nickname)
	}
	if t.Season == "" {
		return fmt.Errorf("%s.season: is required (4-digit season year)", f)
	}
	seen := map[string]bool{}
	for _, a := range append([]string{t.Name}, t.Aliases...) {
		k := strings.ToLower(a)
		if k == "" {
			return fmt.Errorf("%s.aliases: must not contain empty aliases", f)
		}
		if seen[k] {
			return fmt.Errorf("%s.aliases: duplicate alias %q", f, a)
		}
		seen[k] = true
	}
	if spec.competition == domain.NCAA {
		if strings.TrimSpace(t.School) == "" {
			return fmt.Errorf("%s.school: is required for NCAA teams", f)
		}
		if t.Division != spec.division {
			return fmt.Errorf("%s.division: %q does not match file subdivision %s", f, t.Division, spec.division)
		}
		if strings.TrimSpace(t.Conference) == "" {
			return fmt.Errorf("%s.conference: is required for NCAA teams", f)
		}
		if spec.conference != "" && confID(t.Conference) != spec.conference {
			return fmt.Errorf("%s.conference: %q does not match file conference %q", f, t.Conference, spec.conference)
		}
	} else {
		if t.School != "" {
			return fmt.Errorf("%s.school: must be empty for %s teams", f, spec.competition)
		}
		if t.Division != "" {
			return fmt.Errorf("%s.division: must be empty for %s teams (FBS/FCS are NCAA subdivisions)", f, spec.competition)
		}
	}
	return nil
}

// normSpace case-folds and collapses whitespace for name comparison.
func normSpace(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

// loadTeams reads every embedded team file in deterministic order,
// validates each record against its file and returns the merged team list
// (files in load order, records in file order). Any missing required file,
// empty file, malformed JSON, invalid record, subdivision/conference
// mismatch or duplicate canonical id is a load error, never a silent skip.
func loadTeams() ([]domain.Team, error) {
	specs, err := teamFiles()
	if err != nil {
		return nil, err
	}
	teams := make([]domain.Team, 0, 300)
	ids := map[string]string{} // id -> file
	for _, spec := range specs {
		b, err := data.ReadFile(spec.name)
		if err != nil {
			return nil, fmt.Errorf("catalog: %w", err)
		}
		var fileTeams []domain.Team
		if err := json.Unmarshal(b, &fileTeams); err != nil {
			return nil, fmt.Errorf("catalog: %s: malformed JSON: %w", spec.name, err)
		}
		if len(fileTeams) == 0 {
			return nil, fmt.Errorf("catalog: %s: file is empty", spec.name)
		}
		for i, t := range fileTeams {
			if err := validateTeam(spec, t, i); err != nil {
				return nil, fmt.Errorf("catalog: %v", err)
			}
			if prev, dup := ids[t.ID]; dup {
				return nil, fmt.Errorf("catalog: duplicate team id %s (in %s and %s)", t.ID, prev, spec.name)
			}
			ids[t.ID] = spec.name
			teams = append(teams, t)
		}
	}
	return teams, nil
}

// DefaultConfig loads the embedded seed catalogues and role dictionary and
// sets the default numeric settings. It loads the per-league team files
// (nfl.json, cfl.json, ufl.json) and the per-conference NCAA files
// (ncaa_fbs_*.json, ncaa_fcs_*.json), rules.json, and applies the
// documented structural validation. A missing required file, empty file,
// malformed JSON or invalid team record is a load error so the library
// never initializes an engine with a partially loaded or invalid default
// catalogue. Callers may extend or replace Teams, Rules and Roles before
// constructing an engine; New re-validates the full configuration.
func DefaultConfig() (domain.Config, error) {
	var c domain.Config

	teams, err := loadTeams()
	if err != nil {
		return c, err
	}
	c.Teams = teams

	if b, err := data.ReadFile("rules.json"); err != nil {
		return c, fmt.Errorf("catalog: rules.json: %w", err)
	} else {
		if err := json.Unmarshal(b, &c.Rules); err != nil {
			return c, fmt.Errorf("catalog: rules.json: malformed JSON: %w", err)
		}
		if len(c.Rules) == 0 {
			return c, fmt.Errorf("catalog: rules.json: file is empty")
		}
	}

	// Default role dictionary and settings
	// Default role dictionary (ticket #11): position abbreviations and full
	// position names, coaching and front-office titles, roster designations
	// and competition-specific terminology (e.g. the CFL designated player).
	c.Roles = []string{
		"QB", "RB", "FB", "WR", "TE", "OL", "OT", "OG", "C", "G", "T", "DL", "DT", "DE", "EDGE", "LB", "ILB", "OLB",
		"CB", "DB", "S", "FS", "SS", "K", "P", "LS", "HC", "OC", "DC", "STC", "GM", "PS", "DP",
		"quarterback", "running back", "fullback", "wide receiver", "tight end", "offensive lineman", "offensive tackle",
		"offensive guard", "center", "guard", "defensive lineman", "defensive tackle", "defensive end", "edge rusher",
		"linebacker", "inside linebacker", "outside linebacker", "cornerback", "defensive back", "safety", "free safety",
		"strong safety", "kicker", "punter", "long snapper",
		"head coach", "offensive coordinator", "defensive coordinator", "special teams coordinator", "general manager",
		"coach", "owner", "team president", "practice squad", "designated player",
	}
	c.WindowHours = 48
	c.TextThreshold = .45

	return c, nil
}

// Provenance returns the source provenance record for the embedded team
// catalogue: the documented season each entry was verified for, the
// authoritative sources it was checked against, and audit notes
// (internal/catalog/PROVENANCE.md).
func Provenance() (domain.Provenance, error) {
	var p domain.Provenance
	b, err := data.ReadFile("provenance.json")
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return p, err
	}
	return p, err
}
