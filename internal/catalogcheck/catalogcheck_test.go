package catalogcheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/taxonomy"
)

// TestValidatePassesOnRepoTree runs the offline validator against the
// committed catalogue tree (run from the package dir, root is "../.."):
// the embedded defaults must satisfy their own schemas, canonical form and
// ordering. No network access is involved.
func TestValidatePassesOnRepoTree(t *testing.T) {
	if err := Validate(filepath.Join("..", "..")); err != nil {
		t.Fatalf("committed catalogue tree must validate: %v", err)
	}
}

// fixture team + file helpers.

type fixture struct {
	t     *testing.T
	root  string
	cat   string // internal/catalog dir
	tax   string // internal/taxonomy dir
	files map[string][]byte
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	cat := filepath.Join(root, "internal", "catalog")
	tax := filepath.Join(root, "internal", "taxonomy")
	for _, d := range []string{cat, tax} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	f := &fixture{t: t, root: root, cat: cat, tax: tax, files: map[string][]byte{}}
	return f
}

func team(comp domain.Competition, id, city, nickname string) domain.Team {
	return domain.Team{
		ID:          id,
		Competition: comp,
		City:        city,
		Nickname:    nickname,
		Name:        city + " " + nickname,
		Season:      "2026",
	}
}

func ncaaTeam(id, school, city, nickname, conference string) domain.Team {
	t := team(domain.NCAA, id, city, nickname)
	t.School = school
	t.Name = school + " " + nickname
	t.Conference = conference
	t.Division = "FBS"
	return t
}

func (f *fixture) set(name string, v any) {
	f.t.Helper()
	b, err := Canonical(v)
	if err != nil {
		f.t.Fatal(err)
	}
	f.files[name] = b
}

func (f *fixture) setRaw(name string, b []byte) {
	f.t.Helper()
	f.files[name] = b
}

func (f *fixture) write() {
	f.t.Helper()
	for name, b := range f.files {
		if name == "../taxonomy.json" {
			if err := os.WriteFile(filepath.Join(f.tax, "taxonomy.json"), b, 0o644); err != nil {
				f.t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(filepath.Join(f.cat, name), b, 0o644); err != nil {
			f.t.Fatal(err)
		}
	}
}

// validTree builds the minimal complete catalogue set: one team file per
// required league/subdivision, a rules document referencing canonical
// taxonomy events, a role document resolving to canonical taxonomy roles,
// a provenance record and a minimal valid taxonomy document. All documents
// are in canonical byte form and canonical order.
func (f *fixture) validTree() {
	f.set("nfl.json", []domain.Team{
		team(domain.NFL, "nfl.alpha_wolves", "Alpha", "Wolves"),
		team(domain.NFL, "nfl.beta_hawks", "Beta", "Hawks"),
	})
	f.set("cfl.json", []domain.Team{
		team(domain.CFL, "cfl.gamma_bears", "Gamma", "Bears"),
	})
	f.set("ufl.json", []domain.Team{
		team(domain.UFL, "ufl.delta_lions", "Delta", "Lions"),
	})
	f.set("ncaa_fbs_acc.json", []domain.Team{
		ncaaTeam("ncaa.alpha_state_alphas", "Alpha State", "Alpha", "Alphas", "ACC"),
	})
	f.set("ncaa_fcs_caa.json", []domain.Team{
		{ID: "ncaa.beta_uni_betas", Competition: domain.NCAA, School: "Beta Uni", City: "Beta", Nickname: "Betas",
			Name: "Beta Uni Betas", Conference: "CAA", Division: "FCS", Season: "2026"},
	})
	// "signed" and "game_win" are canonical events of the embedded taxonomy
	// (the cross-file contract validates against the embedded registry).
	f.set("rules.json", domain.RulesCatalogue{Version: "1.0.0", Rules: []domain.Rule{
		{ID: "game_win", Category: "game", Kind: "team_pair", Patterns: []string{"{{team}}\\s+beat\\s+{{opponent}}"}},
		{ID: "signed", Category: "roster_transaction", Patterns: []string{"{{team}}\\s+signs\\s+{{person}}"}},
	}})
	f.set("roles.json", domain.RolesCatalogue{Version: "1.0.0", Roles: []string{"HC", "QB", "quarterback"}})
	f.set("provenance.json", domain.Provenance{
		VerifiedOn: "2026-01-02",
		Seasons:    map[domain.Competition]string{domain.NFL: "2026", domain.NCAA: "2026", domain.CFL: "2026", domain.UFL: "2026"},
		Sources: []domain.ProvenanceSource{
			{Name: "s1", URL: "https://example.com/1", UsedFor: "a"},
			{Name: "s2", URL: "https://example.com/2", UsedFor: "b"},
			{Name: "s3", URL: "https://example.com/3", UsedFor: "c"},
			{Name: "s4", URL: "https://example.com/4", UsedFor: "d"},
			{Name: "s5", URL: "https://example.com/5", UsedFor: "e"},
		},
	})
	// Minimal valid taxonomy document (canonical byte form, sorted by id).
	fax := taxonomy.Taxonomy{
		Version:  "9.9.9",
		Statuses: []domain.Status{domain.Asserted, domain.Planned, domain.Rumored, domain.Negated, domain.Denied, domain.Canceled, domain.Corrected},
		Families: []taxonomy.Family{{ID: "roster_transaction", Name: "Roster transactions", Description: "d"}},
		Roles:    []taxonomy.Role{{ID: "quarterback", Name: "Quarterback", Aliases: []string{"QB"}}},
		Events: []taxonomy.Event{
			{ID: "signed", Family: "roster_transaction", Kind: taxonomy.KindPerson, Roles: []string{"quarterback"}, Required: []string{"team", "person"}, Optional: []string{"event_date"}},
		},
	}
	f.set("../taxonomy.json", fax)
}

func (f *fixture) validate() error {
	f.t.Helper()
	return Validate(f.root)
}

func expectProblem(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected a problem containing %q, got nil", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("expected a problem containing %q, got: %v", want, err)
	}
}

// TestValidateAcceptsValidTree verifies the happy path: a complete,
// canonically formed tree validates cleanly.
func TestValidateAcceptsValidTree(t *testing.T) {
	f := newFixture(t)
	f.validTree()
	f.write()
	if err := f.validate(); err != nil {
		t.Fatalf("valid tree must pass: %v", err)
	}
}

// TestValidateRejectsSpecifiedEdgeCases covers the edge cases named in the
// ticket: duplicate team ids across conference files, wrong subdivision,
// unknown rule action and malformed role aliases, plus the structural
// violations the schemas define.
func TestValidateRejectsSpecifiedEdgeCases(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(f *fixture)
		want   string
	}{
		{
			name: "duplicate team id across conference files",
			mutate: func(f *fixture) {
				f.set("ncaa_fbs_acc.json", []domain.Team{
					ncaaTeam("ncaa.duplicate_id", "Alpha State", "Alpha", "Alphas", "ACC"),
				})
				f.set("ncaa_fbs_mac.json", []domain.Team{
					ncaaTeam("ncaa.duplicate_id", "Alpha State", "Alpha", "Alphas", "MAC"),
				})
			},
			want: "duplicate team id",
		},
		{
			name: "wrong subdivision in file name",
			mutate: func(f *fixture) {
				tm := ncaaTeam("ncaa.alpha_state_alphas", "Alpha State", "Alpha", "Alphas", "ACC")
				tm.Division = "FCS" // file says ncaa_fbs_*
				f.set("ncaa_fbs_acc.json", []domain.Team{tm})
			},
			want: "does not match file subdivision",
		},
		{
			name: "unknown rule action",
			mutate: func(f *fixture) {
				f.set("rules.json", domain.RulesCatalogue{Version: "1.0.0", Rules: []domain.Rule{
					{ID: "sent_to_moon", Category: "roster_transaction", Patterns: []string{"x"}},
				}})
			},
			want: "unknown canonical event id",
		},
		{
			name: "malformed role alias",
			mutate: func(f *fixture) {
				f.set("roles.json", domain.RolesCatalogue{Version: "1.0.0", Roles: []string{"QB", "point_guard"}})
			},
			want: "not a canonical taxonomy role",
		},
		{
			name: "unknown json field",
			mutate: func(f *fixture) {
				f.setRaw("nfl.json", []byte(`[{"id":"nfl.alpha_wolves","competition":"NFL","city":"Alpha","nickname":"Wolves","name":"Alpha Wolves","season":"2026","players":["nobody"]}]`))
			},
			want: "strict JSON",
		},
		{
			name: "non-canonical byte form",
			mutate: func(f *fixture) {
				b := f.files["nfl.json"]
				f.setRaw("nfl.json", append(append([]byte{}, b...), []byte(" ")...)) // trailing space
			},
			want: "not in canonical byte form",
		},
		{
			name: "teams not sorted by id",
			mutate: func(f *fixture) {
				f.set("nfl.json", []domain.Team{
					team(domain.NFL, "nfl.beta_hawks", "Beta", "Hawks"),
					team(domain.NFL, "nfl.alpha_wolves", "Alpha", "Wolves"),
				})
			},
			want: "teams are sorted by id",
		},
		{
			name: "rules not sorted by id",
			mutate: func(f *fixture) {
				f.set("rules.json", domain.RulesCatalogue{Version: "1.0.0", Rules: []domain.Rule{
					{ID: "signed", Category: "roster_transaction", Patterns: []string{"{{team}}\\s+signs\\s+{{person}}"}},
					{ID: "game_win", Category: "game", Kind: "team_pair", Patterns: []string{"{{team}}\\s+beat\\s+{{opponent}}"}},
				}})
			},
			want: "rules are sorted by id",
		},
		{
			name: "roles not byte-sorted",
			mutate: func(f *fixture) {
				f.set("roles.json", domain.RolesCatalogue{Version: "1.0.0", Roles: []string{"quarterback", "QB"}})
			},
			want: "roles are byte-sorted",
		},
		{
			name: "non-semver version",
			mutate: func(f *fixture) {
				f.set("roles.json", domain.RolesCatalogue{Version: "latest", Roles: []string{"QB"}})
			},
			want: "must be semver",
		},
		{
			name: "unknown catalogue file",
			mutate: func(f *fixture) {
				f.setRaw("stray.json", []byte(`[]`))
			},
			want: "unknown catalogue file",
		},
		{
			name: "missing required file",
			mutate: func(f *fixture) {
				delete(f.files, "roles.json")
			},
			want: "roles.json: missing required catalogue file",
		},
		{
			name: "provenance missing competition season",
			mutate: func(f *fixture) {
				p := domain.Provenance{
					VerifiedOn: "2026-01-02",
					Seasons:    map[domain.Competition]string{domain.NFL: "2026", domain.NCAA: "2026", domain.CFL: "2026"},
					Sources:    []domain.ProvenanceSource{{Name: "s", URL: "https://e.com/1", UsedFor: "u"}},
				}
				f.set("provenance.json", p)
			},
			want: "seasons.UFL",
		},
		{
			name: "provenance too few URL-cited sources",
			mutate: func(f *fixture) {
				p := domain.Provenance{
					VerifiedOn: "2026-01-02",
					Seasons:    map[domain.Competition]string{domain.NFL: "2026", domain.NCAA: "2026", domain.CFL: "2026", domain.UFL: "2026"},
					Sources:    []domain.ProvenanceSource{{Name: "s", URL: "https://e.com/1", UsedFor: "u"}},
				}
				f.set("provenance.json", p)
			},
			want: "at least 5 URL-cited sources",
		},
		{
			name: "invalid RE2 pattern",
			mutate: func(f *fixture) {
				f.set("rules.json", domain.RulesCatalogue{Version: "1.0.0", Rules: []domain.Rule{
					{ID: "signed", Category: "roster_transaction", Patterns: []string{"{{team}}("}}, // unbalanced
				}})
			},
			want: "rulebook compilation",
		},
		{
			name: "taxonomy events not sorted by id",
			mutate: func(f *fixture) {
				fax := taxonomy.Taxonomy{
					Version:  "9.9.9",
					Statuses: []domain.Status{domain.Asserted, domain.Planned, domain.Rumored, domain.Negated, domain.Denied, domain.Canceled, domain.Corrected},
					Families: []taxonomy.Family{{ID: "roster_transaction", Name: "Roster transactions"}},
					Roles:    []taxonomy.Role{{ID: "quarterback", Name: "Quarterback"}},
					Events: []taxonomy.Event{
						{ID: "zzz_later", Family: "roster_transaction", Kind: "person", Required: []string{"team"}},
						{ID: "signed", Family: "roster_transaction", Kind: "person", Required: []string{"team"}},
					},
				}
				f.set("../taxonomy.json", fax)
			},
			want: "events must be sorted by id",
		},
		{
			name: "taxonomy duplicate event id",
			mutate: func(f *fixture) {
				fax := taxonomy.Taxonomy{
					Version:  "9.9.9",
					Statuses: []domain.Status{domain.Asserted, domain.Planned, domain.Rumored, domain.Negated, domain.Denied, domain.Canceled, domain.Corrected},
					Families: []taxonomy.Family{{ID: "roster_transaction", Name: "Roster transactions"}},
					Roles:    []taxonomy.Role{{ID: "quarterback", Name: "Quarterback"}},
					Events: []taxonomy.Event{
						{ID: "signed", Family: "roster_transaction", Kind: "person", Required: []string{"team"}},
						{ID: "signed", Family: "roster_transaction", Kind: "person", Required: []string{"team"}},
					},
				}
				f.set("../taxonomy.json", fax)
			},
			want: "duplicate event",
		},
		{
			name: "malformed json",
			mutate: func(f *fixture) {
				f.setRaw("nfl.json", []byte(`{`))
			},
			want: "strict JSON",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.validTree()
			tc.mutate(f)
			f.write()
			err := f.validate()
			expectProblem(t, err, tc.want)
		})
	}
}

// TestValidateMissingCatalogDir verifies the hard-fail path: an unreadable
// catalogue directory is an error, not a silent pass.
func TestValidateMissingCatalogDir(t *testing.T) {
	root := t.TempDir()
	if err := Validate(root); err == nil {
		t.Fatal("expected an error for a tree without internal/catalog")
	}
}

// TestCanonical verifies the canonical byte form: 2-space indent, a
// trailing newline, and stability across runs.
func TestCanonical(t *testing.T) {
	b1, err := Canonical([]domain.Team{team(domain.NFL, "nfl.a", "A", "B")})
	if err != nil {
		t.Fatal(err)
	}
	b2, err := Canonical([]domain.Team{team(domain.NFL, "nfl.a", "A", "B")})
	if err != nil {
		t.Fatal(err)
	}
	if string(b1) != string(b2) {
		t.Fatalf("canonical form is not stable: %q vs %q", b1, b2)
	}
	s := string(b1)
	if !strings.HasPrefix(s, "[\n  {\n    \"id\"") || !strings.HasSuffix(s, "\n]\n") {
		t.Fatalf("expected 2-space indent and trailing newline: %q", s)
	}
}
