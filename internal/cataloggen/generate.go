package cataloggen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
)

// Season is the documented season the catalogue was verified against
// (internal/catalog/PROVENANCE.md, provenance.json).
const Season = "2026"

// slug lowercases a string and maps runs of non-alphanumeric characters to
// a single underscore, trimming edge underscores: "Texas A&M" -> "texas_am",
// "Crimson Tide" -> "crimson_tide".
func slug(s string) string {
	var b strings.Builder
	lastUnderscore := true
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastUnderscore = false
			continue
		}
		if !lastUnderscore {
			b.WriteByte('_')
			lastUnderscore = true
		}
	}
	return strings.Trim(b.String(), "_")
}

// BuildNAATeam composes one domain.Team from a standings label and its
// verified enrichment. It returns an error when the label has no verified
// metadata (the generator must fail rather than emit an unverified entry).
func BuildNAATeam(label, conference, division string) (domain.Team, error) {
	meta, ok := standingsMeta[key(label)]
	if !ok {
		return domain.Team{}, fmt.Errorf("no verified metadata for standings team %q", label)
	}
	name := meta.School + " " + meta.Nickname
	id := "ncaa." + slug(meta.School+" "+meta.Nickname)
	aliases := make([]string, 0, len(meta.Aliases)+2)
	seen := map[string]bool{}
	add := func(s string) {
		k := strings.ToLower(strings.TrimSpace(s))
		if k == "" || seen[k] {
			return
		}
		seen[k] = true
		aliases = append(aliases, s)
	}
	add(meta.School)
	add(meta.Nickname)
	for _, a := range meta.Aliases {
		add(a)
	}
	// The full name is always indexed; drop any alias that duplicates it.
	aliases = removeFirst(aliases, func(s string) bool { return strings.EqualFold(s, name) })
	// Abbreviations must not duplicate the name or any alias (validation
	// rejects same-team duplicates); acronym schools (SMU, UCLA, Navy, ...)
	// always hit this.
	abbrev := make([]string, 0, len(meta.Abbrev))
	for _, ab := range meta.Abbrev {
		k := strings.ToLower(strings.TrimSpace(ab))
		if seen[k] {
			continue
		}
		seen[k] = true
		abbrev = append(abbrev, ab)
	}
	return domain.Team{
		ID:            id,
		Competition:   domain.NCAA,
		School:        meta.School,
		City:          meta.City,
		Nickname:      meta.Nickname,
		Name:          name,
		Abbreviations: abbrev,
		Aliases:       aliases,
		Conference:    conference,
		Division:      division,
		Season:        Season,
	}, nil
}

func removeFirst[V any](v []V, pred func(V) bool) []V {
	for i, x := range v {
		if pred(x) {
			return append(v[:i:i], v[i+1:]...)
		}
	}
	return v
}

// buildProTeams converts the verified pro roster of one league into domain
// teams with empty school/division (professional teams are not NCAA).
func buildProTeams(comp domain.Competition) []domain.Team {
	pros := proTeams(comp)
	teams := make([]domain.Team, 0, len(pros))
	for _, p := range pros {
		teams = append(teams, domain.Team{
			ID:              p.ID,
			Competition:     p.Competition,
			City:            p.City,
			Nickname:        p.Nickname,
			Name:            p.City + " " + p.Nickname,
			Abbreviations:   p.Abbreviations,
			Aliases:         p.Aliases,
			HistoricalNames: p.HistoricalNames,
			Season:          Season,
		})
	}
	return teams
}

// ncaaFileName returns the team file name for a conference label and
// subdivision: ncaa_fbs_acc.json, ncaa_fcs_big_sky.json, etc.
func ncaaFileName(division, conference string) string {
	return "ncaa_" + strings.ToLower(division) + "_" + confIDLower(conference) + ".json"
}

func confIDLower(conference string) string {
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
	return strings.Trim(b.String(), "_")
}

// Files bundles the generated team files: map file name -> JSON bytes.
type Files map[string][]byte

// Generate produces all team catalogue files from the parsed NCAA standings
// blocks (division -> page-order blocks) plus the verified pro rosters. It
// validates the full result and fails with a descriptive error on any
// missing metadata, duplicate team, duplicate alias within a team,
// duplicate id, or unused enrichment entry (which would indicate stale
// metadata out of sync with the standings).
func Generate(fbs, fcs []ConferenceBlock) (Files, error) {
	files := Files{}

	// Professional leagues.
	for _, comp := range []struct {
		comp domain.Competition
		file string
		want int
	}{{domain.NFL, "nfl.json", 32}, {domain.CFL, "cfl.json", 9}, {domain.UFL, "ufl.json", 8}} {
		teams := buildProTeams(comp.comp)
		if len(teams) != comp.want {
			return nil, fmt.Errorf("roster count for %s is %d, want %d", comp.comp, len(teams), comp.want)
		}
		sortTeamsByID(teams)
		b, err := marshalTeams(teams)
		if err != nil {
			return nil, err
		}
		files[comp.file] = b
	}

	// NCAA: one file per conference, division-tagged.
	ids := map[string]string{}
	for name, b := range files {
		var ts []domain.Team
		if err := json.Unmarshal(b, &ts); err != nil {
			return nil, err
		}
		for _, t := range ts {
			ids[t.ID] = name
		}
	}
	used := map[string]bool{}
	for _, div := range []struct {
		division string
		blocks   []ConferenceBlock
	}{{"FBS", fbs}, {"FCS", fcs}} {
		byFile := map[string][]domain.Team{}
		for _, block := range div.blocks {
			fileName := ncaaFileName(div.division, block.Label)
			for _, label := range block.Teams {
				t, err := BuildNAATeam(label, block.Label, div.division)
				if err != nil {
					return nil, err
				}
				if prev, dup := ids[t.ID]; dup {
					return nil, fmt.Errorf("duplicate team id %s (%s and %s)", t.ID, prev, fileName)
				}
				ids[t.ID] = fileName
				used[key(label)] = true
				byFile[fileName] = append(byFile[fileName], t)
			}
		}
		for fileName, teams := range byFile {
			sortTeamsByID(teams)
			b, err := marshalTeams(teams)
			if err != nil {
				return nil, err
			}
			files[fileName] = b
		}
	}

	// Every enrichment entry must correspond to a standings team; an unused
	// entry means the metadata table drifted from the official standings.
	for k := range standingsMeta {
		if !used[k] {
			return nil, fmt.Errorf("enrichment entry %q has no matching standings team", k)
		}
	}
	return files, nil
}

// Compare checks the committed team files under dir against the files
// regenerated from the reviewed source snapshots and reports every
// difference at team-id granularity (ticket #54): files that differ only
// byte-wise still list the affected ids, and unexpected files list their
// ids. It returns an error listing all problems, or nil when the committed
// files are byte-identical to the regenerated output.
func Compare(dir string, files Files) error {
	var problems []string

	committed, err := os.ReadDir(dir) // #nosec G304 -- developer tool, operator-supplied dir
	if err != nil {
		return fmt.Errorf("reading team dir %s: %w", dir, err)
	}
	committedNames := map[string]bool{}
	for _, e := range committed {
		if e.IsDir() || !isTeamFileName(e.Name()) {
			continue
		}
		committedNames[e.Name()] = true
	}
	for name := range files {
		committedNames[name] = false
	}

	for name := range committedNames {
		want, inRegen := files[name]
		if !inRegen {
			ids, _ := teamIDs(filepath.Join(dir, name)) // #nosec G304
			problems = append(problems, fmt.Sprintf("%s: unexpected team file (not produced by the snapshots); ids: %s", name, orNone(ids)))
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, name)) // #nosec G304
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: unreadable: %v", name, err))
			continue
		}
		if bytes.Equal(b, want) {
			continue
		}
		problems = append(problems, diffFile(name, b, want))
	}
	if len(problems) == 0 {
		return nil
	}
	sort.Strings(problems)
	return fmt.Errorf("committed team files differ from the regenerated output (regenerate with cmd/gencatalog):\n  - %s", strings.Join(problems, "\n  - "))
}

// diffFile describes one team file that is not byte-identical to the
// regenerated output, reporting the affected team ids: ids missing from the
// committed file, ids present only in the committed file and ids whose
// record changed (subdivision, conference, metadata, ordering, byte form).
func diffFile(name string, committed, regen []byte) string {
	cTeams, cErr := parseTeams(committed)
	rTeams, rErr := parseTeams(regen)
	if cErr != nil || rErr != nil {
		return name + ": not JSON (" + strings.Join(filterNil([]string{errText(cErr), errText(rErr)}), "; ") + ")"
	}
	cByID := map[string]int{}
	for i, t := range cTeams {
		cByID[t.ID] = i
	}
	var missing, extra []string
	var changed []string
	for _, t := range cTeams {
		_, ok := findID(rTeams, t.ID)
		if !ok {
			extra = append(extra, t.ID)
		}
	}
	for _, t := range rTeams {
		i, ok := cByID[t.ID]
		if !ok {
			missing = append(missing, t.ID)
			continue
		}
		cb, _ := json.MarshalIndent(cTeams[i], "", "  ")
		rb, _ := json.MarshalIndent(t, "", "  ")
		if !bytes.Equal(cb, rb) {
			changed = append(changed, t.ID)
		}
	}
	parts := []string{"byte-level drift"}
	parts = append(parts, "missing ids: "+orNone(missing))
	parts = append(parts, "unexpected ids: "+orNone(extra))
	parts = append(parts, "changed records: "+orNone(changed))
	return name + ": " + strings.Join(parts, "; ")
}

func parseTeams(b []byte) ([]domain.Team, error) {
	var teams []domain.Team
	err := json.Unmarshal(b, &teams)
	return teams, err
}

func findID(teams []domain.Team, id string) (int, bool) {
	for i, t := range teams {
		if t.ID == id {
			return i, true
		}
	}
	return 0, false
}

func teamIDs(path string) ([]string, error) {
	b, err := os.ReadFile(path) // #nosec G304
	if err != nil {
		return nil, err
	}
	teams, _ := parseTeams(b)
	ids := make([]string, 0, len(teams))
	for _, t := range teams {
		ids = append(ids, t.ID)
	}
	return ids, nil
}

// isTeamFileName reports whether a catalogue JSON document is a team file
// (the generator's output); rules.json, roles.json and provenance.json are
// versioned catalogue documents, not team files, and are out of scope here.
func isTeamFileName(name string) bool {
	if name == "nfl.json" || name == "cfl.json" || name == "ufl.json" {
		return true
	}
	return strings.HasPrefix(name, "ncaa_") && strings.HasSuffix(name, ".json")
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func filterNil(parts []string) []string {
	out := parts[:0]
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func orNone(ids []string) string {
	if len(ids) == 0 {
		return "none"
	}
	return strings.Join(ids, ", ")
}

// sortTeamsByID applies the canonical ordering of team files: records
// sorted by their canonical id (ticket #12, schemas/v1/team.schema.json).
func sortTeamsByID(teams []domain.Team) {
	sort.Slice(teams, func(i, j int) bool { return teams[i].ID < teams[j].ID })
}

// marshalTeams serializes a team list with the deterministic 2-space-indent
// JSON encoding plus trailing newline.
func marshalTeams(teams []domain.Team) ([]byte, error) {
	b, err := json.MarshalIndent(teams, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// SortedNames returns the file names in deterministic (sorted) order.
func SortedNames(files Files) []string {
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}
