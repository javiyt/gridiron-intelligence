package gridironintelligence

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/catalog"
	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
	"github.com/javiyt/gridiron-intelligence/internal/reidentify"
	"github.com/javiyt/gridiron-intelligence/internal/scaledcorpus"
)

// The corpora in testdata/corpus are published, and a corpus that describes
// people is a claim about them. These tests are the claim being checked: every
// committed corpus is audited, the audit record is the record, and the record
// is not allowed to grow silently.

const (
	t99Record  = "testdata/corpus/DEIDENTIFIED.json"
	t99Base    = "testdata/corpus/corpus.json"
	t99Scaled  = "testdata/corpus/scaled-v1.json"
	t99Synth   = "testdata/corpus/synthetic-v1.json"
	t99Corpora = t99Base + "," + t99Synth + "," + t99Scaled
)

// t99RecordDoc is the committed audit record.
type t99RecordDoc struct {
	Version string   `json:"version"`
	Corpora []t99Rec `json:"corpora"`
}

type t99Rec struct {
	Path     string               `json:"path"`
	Audit    string               `json:"audit"`
	Articles int                  `json:"articles"`
	Persons  int                  `json:"persons"`
	Findings []reidentify.Finding `json:"findings"`
	Note     string               `json:"note"`
	Cleared  string               `json:"cleared_by"`
}

func t99Read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repo99Root(t), path))
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return b
}

func repo99Root(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("reading the working directory: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wd, "go.mod")); err == nil {
		return wd
	}
	return filepath.Dir(wd)
}

func t99Corpus(t *testing.T, path string) evalcorpus.Corpus {
	t.Helper()
	var c evalcorpus.Corpus
	if err := json.Unmarshal(t99Read(t, path), &c); err != nil {
		t.Fatalf("decoding %s: %v", path, err)
	}
	return c
}

func t99Cfg(t *testing.T) domain.Config {
	t.Helper()
	cfg, err := catalog.DefaultConfig()
	if err != nil {
		t.Fatalf("loading the catalogue: %v", err)
	}
	return cfg
}

func t99Doc(t *testing.T) t99RecordDoc {
	t.Helper()
	var doc t99RecordDoc
	if err := json.Unmarshal(t99Read(t, t99Record), &doc); err != nil {
		t.Fatalf("decoding %s: %v", t99Record, err)
	}
	return doc
}

// TestT99EveryCommittedCorpusIsAudited is the coverage guard: a corpus nobody
// audits is a corpus nobody has looked at, and the record is the list of
// corpora that have been.
func TestT99EveryCommittedCorpusIsAudited(t *testing.T) {
	entries, err := os.ReadDir(filepath.Join(repo99Root(t), "testdata/corpus"))
	if err != nil {
		t.Fatalf("reading testdata/corpus: %v", err)
	}
	recorded := map[string]bool{}
	for _, cr := range t99Doc(t).Corpora {
		recorded[cr.Path] = true
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		path := "testdata/corpus/" + e.Name()
		if path == t99Record || path == "testdata/corpus/coverage.json" {
			continue
		}
		if !recorded[path] {
			t.Errorf("%s is committed but not audited; add it to %s", path, t99Record)
		}
	}
}

// TestT99GeneratedAndFixtureCorporaAreClean is the gate the ticket asks for:
// the corpora this repository can regenerate must carry no finding at all.
func TestT99GeneratedAndFixtureCorporaAreClean(t *testing.T) {
	cfg := t99Cfg(t)
	for _, path := range []string{t99Base, t99Synth} {
		rep := reidentify.Audit(t99Corpus(t, path), reidentify.Options{Config: cfg})
		if !rep.OK() {
			t.Errorf("%s: %s", path, rep)
		}
	}
}

// TestT99RecordMatchesTheAudit is the CI gate proper. It compares findings
// rather than counts, so trading one finding for another is drift, and it
// fails when a recorded finding disappears without the record being updated.
func TestT99RecordMatchesTheAudit(t *testing.T) {
	cfg := t99Cfg(t)
	doc := t99Doc(t)
	if doc.Version != reidentify.Version {
		t.Fatalf("record was written by audit v%s, this build is v%s", doc.Version, reidentify.Version)
	}
	for _, cr := range doc.Corpora {
		rep := reidentify.Audit(t99Corpus(t, cr.Path), reidentify.Options{Config: cfg})
		if rep.Version != cr.Audit {
			t.Errorf("%s: recorded audit v%s, got v%s", cr.Path, cr.Audit, rep.Version)
		}
		if rep.Articles != cr.Articles || rep.Persons != cr.Persons {
			t.Errorf("%s: recorded %d articles / %d persons, audit says %d / %d",
				cr.Path, cr.Articles, cr.Persons, rep.Articles, rep.Persons)
		}
		want, got := findingKeys(cr.Findings), findingKeys(rep.Findings)
		if strings.Join(want, "\n") != strings.Join(got, "\n") {
			t.Errorf("%s: recorded findings and audit disagree\nrecorded:\n  %s\naudit:\n  %s",
				cr.Path, strings.Join(want, "\n  "), strings.Join(got, "\n  "))
		}
		if len(rep.Findings) > 0 && cr.Cleared == "" {
			t.Errorf("%s carries %d findings and the record names no ticket that clears them",
				cr.Path, len(rep.Findings))
		}
	}
}

func findingKeys(fs []reidentify.Finding) []string {
	out := make([]string, 0, len(fs))
	for _, f := range fs {
		out = append(out, f.String())
	}
	return out
}

// TestT99AuditFailsWhenARealNameIsInjected is the ticket's negative criterion
// at the level the corpora are published: an article carrying a real player
// name fails, and so does the record check that stands in front of CI.
func TestT99AuditFailsWhenARealNameIsInjected(t *testing.T) {
	cfg := t99Cfg(t)
	base := t99Corpus(t, t99Synth)

	cases := map[string]func(*evalcorpus.Corpus){
		"a real player name in the text": func(c *evalcorpus.Corpus) {
			c.Articles[0].Content += " Patrick Mahomes signed the extension."
		},
		"a real player name in the title": func(c *evalcorpus.Corpus) {
			c.Articles[0].Title = "Patrick Mahomes returns to Kansas City"
		},
		"a real player name as the label": func(c *evalcorpus.Corpus) {
			for i := range c.Articles {
				for j := range c.Articles[i].Annotation.Events {
					if c.Articles[i].Annotation.Events[j].Person != "" {
						c.Articles[i].Annotation.Events[j].Person = "Travis Kelce"
						return
					}
				}
			}
		},
		"a real stadium": func(c *evalcorpus.Corpus) {
			c.Articles[0].Content += " The game was played at Arrowhead Stadium."
		},
		"a resolvable source URL": func(c *evalcorpus.Corpus) {
			c.Articles[0].Source.URL = "https://www.nfl.com/news/story"
		},
		"a link in the text": func(c *evalcorpus.Corpus) {
			c.Articles[0].Content += " Full coverage at https://www.espn.com/nfl/."
		},
		"an origin detail": func(c *evalcorpus.Corpus) {
			c.Articles[0].Content += " He was born in Toledo and grew up mostly in Waco."
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			c := base
			mutate(&c)
			rep := reidentify.Audit(c, reidentify.Options{Config: cfg})
			if rep.OK() {
				t.Fatalf("injected %s was not caught", strings.ToLower(name))
			}
		})
	}
}

// TestT99PseudonymIsStableAcrossArticles is the other acceptance criterion. A
// person named in both articles of one story must carry the same pseudonym in
// both, and one pseudonym must not stand for two people.
//
// The mapping is not stored, so this cannot ask "did the same real person get
// the same pseudonym". What it can ask is the question the corpus actually
// depends on: does a story's pair agree about who it is about, and does one
// pseudonym ever get labelled with two different clubs. An unstable mapping
// would make the grouping labels meaningless, and it would also be a
// re-identification surface, since two articles that disagree about who a
// pseudonym is would both point at the same real person.
func TestT99PseudonymIsStableAcrossArticles(t *testing.T) {
	c := t99Corpus(t, t99Synth)

	people := map[string]evalcorpus.Article{} // pseudonym -> first article naming it
	for _, a := range c.Articles {
		for _, ev := range a.Annotation.Events {
			if ev.Person == "" {
				continue
			}
			if !scaledcorpus.IsPseudonym(ev.Person) {
				t.Errorf("%s labels %q, which the pseudonym pools cannot write", a.ID, ev.Person)
				continue
			}
			if first, ok := people[ev.Person]; ok {
				if first.Annotation.Events[0].Team != ev.Team {
					t.Errorf("%q is labelled with %s in %s and %s in %s",
						ev.Person, first.Annotation.Events[0].Team, first.ID, ev.Team, a.ID)
				}
				continue
			}
			people[ev.Person] = a
		}
	}
	if len(people) < 10 {
		t.Fatalf("only %d pseudonyms are labelled; the stability claim is untested", len(people))
	}

	// The pair-level claim: a story's two articles must not disagree about who
	// the story is about.
	pairs := 0
	for _, p := range c.Pairs {
		if p.Label != evalcorpus.LabelPositive {
			continue
		}
		la, lb := t99Persons(t, c, p.A), t99Persons(t, c, p.B)
		if len(la) == 0 || len(lb) == 0 {
			continue
		}
		pairs++
		if strings.Join(la, ",") != strings.Join(lb, ",") {
			t.Errorf("story %s: %s names %v and %s names %v", p.StoryID, p.A, la, p.B, lb)
		}
	}
	if pairs == 0 {
		t.Fatal("no positive pair names a person in both articles; the stability claim is untested")
	}
	t.Logf("%d pseudonyms labelled, %d positive pairs agree", len(people), pairs)
}

// t99Persons lists the people an article labels, sorted so that two articles
// can be compared as strings.
func t99Persons(t *testing.T, c evalcorpus.Corpus, id string) []string {
	t.Helper()
	for _, a := range c.Articles {
		if a.ID != id {
			continue
		}
		var out []string
		for _, ev := range a.Annotation.Events {
			if ev.Person != "" {
				out = append(out, ev.Person)
			}
		}
		sort.Strings(out)
		return out
	}
	t.Fatalf("article %s named by a pair is not in the corpus", id)
	return nil
}

// TestT99NoCorpusNameIsRepeatedAcrossLeagues guards the weaker but cheaper
// property that a pseudonym is not also a club: the audit's vocabulary and the
// catalogue are disjoint, and a name that is both would resolve two ways.
func TestT99NoCorpusNameIsRepeatedAcrossLeagues(t *testing.T) {
	cfg := t99Cfg(t)
	clubs := map[string]bool{}
	for _, team := range cfg.Teams {
		clubs[strings.ToLower(team.Name)] = true
		for _, alias := range team.Aliases {
			clubs[strings.ToLower(alias)] = true
		}
	}
	for _, path := range []string{t99Base, t99Synth, t99Scaled} {
		for _, a := range t99Corpus(t, path).Articles {
			for _, ev := range a.Annotation.Events {
				if ev.Person == "" || !scaledcorpus.IsPseudonym(ev.Person) {
					continue
				}
				fields := strings.Fields(ev.Person)
				if len(fields) != 3 {
					continue
				}
				for _, part := range []string{fields[0], fields[2]} {
					if clubs[strings.ToLower(part)] {
						t.Errorf("%s in %s: %q is both a pseudonym part and a club name", ev.Person, path, part)
					}
				}
			}
		}
	}
}
