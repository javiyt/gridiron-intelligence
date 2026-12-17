package gridironintelligence

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/catalog"
	"github.com/javiyt/gridiron-intelligence/internal/corpusgen"
	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
	"github.com/javiyt/gridiron-intelligence/internal/scaledcorpus"
	"github.com/javiyt/gridiron-intelligence/internal/scaledcoverage"
)

// The synthetic corpus is generated, so the interesting questions are about the
// command that generates it: does the same invocation give the same bytes, does
// -check notice a hand edit, and does what it writes actually extract.

const (
	t98Corpus  = "testdata/corpus/synthetic-v1.json"
	t98Profile = "testdata/corpus/coverage.json"
	t98Seed    = "gridiron-synthetic-v1"
)

// t98Result is one invocation of the generator.
type t98Result struct {
	code   int
	stdout string
	stderr string
}

// t98Run builds cmd/gencorpus and invokes it at the repository root.
func t98Run(t *testing.T, args ...string) t98Result {
	t.Helper()
	root := repo98Root(t)
	bin := filepath.Join(t.TempDir(), "gencorpus")
	build := exec.Command("go", "build", "-o", bin, "./cmd/gencorpus") // #nosec G204 -- fixed target
	build.Dir = root
	var buildErr bytes.Buffer
	build.Stderr = &buildErr
	if err := build.Run(); err != nil {
		t.Fatalf("building cmd/gencorpus: %v\n%s", err, buildErr.String())
	}

	cmd := exec.Command(bin, args...) // #nosec G204 -- fixed test binary and fixed arguments
	cmd.Dir = root
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	code := 0
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("running gencorpus %v: %v", args, err)
		}
		code = exitErr.ExitCode()
	}
	return t98Result{code: code, stdout: out.String(), stderr: errOut.String()}
}

func repo98Root(t *testing.T) string {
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

func readT98(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repo98Root(t), path))
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return b
}

func decodeT98(t *testing.T, raw []byte) evalcorpus.Corpus {
	t.Helper()
	var c evalcorpus.Corpus
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatalf("decoding corpus: %v", err)
	}
	return c
}

// TestT98CheckAcceptsTheCommittedCorpus is the CI gate: the corpus in the
// repository has to be the one the generator produces, with no arguments at all.
func TestT98CheckAcceptsTheCommittedCorpus(t *testing.T) {
	res := t98Run(t, "-check", t98Corpus)
	if res.code != 0 {
		t.Fatalf("-check failed: %s%s", res.stdout, res.stderr)
	}
	if !strings.Contains(res.stdout, t98Corpus) {
		t.Errorf("stdout %q does not name the corpus", res.stdout)
	}
}

// TestT98CheckFailsOnAHandEdit is the ticket's negative criterion. The check
// compares rendered bytes, so an edit that only re-indents or reorders keys is
// caught too: whitespace is part of the committed document.
func TestT98CheckFailsOnAHandEdit(t *testing.T) {
	committed := readT98(t, t98Corpus)

	cases := map[string]func([]byte) []byte{
		"retitle an article": func(b []byte) []byte {
			return bytes.Replace(b, []byte(`"title": "`), []byte(`"title": "Edited `), 1)
		},
		"drop a labelled event": func(b []byte) []byte {
			var c evalcorpus.Corpus
			if err := json.Unmarshal(b, &c); err != nil {
				t.Fatal(err)
			}
			for i := range c.Articles {
				if n := len(c.Articles[i].Annotation.Events); n > 0 {
					c.Articles[i].Annotation.Events = c.Articles[i].Annotation.Events[:n-1]
					break
				}
			}
			return t98Render(t, c)
		},
		"re-indent the document": func(b []byte) []byte {
			var c evalcorpus.Corpus
			if err := json.Unmarshal(b, &c); err != nil {
				t.Fatal(err)
			}
			out, err := json.MarshalIndent(c, "", "    ")
			if err != nil {
				t.Fatal(err)
			}
			return append(out, '\n')
		},
	}

	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			edited := mutate(committed)
			if bytes.Equal(edited, committed) {
				t.Fatalf("the edit changed nothing, so the test proves nothing")
			}
			path := filepath.Join(t.TempDir(), "hand-edited.json")
			if err := os.WriteFile(path, edited, 0o600); err != nil { // #nosec G304 -- test scratch file
				t.Fatal(err)
			}
			res := t98Run(t, "-check", path)
			if res.code == 0 {
				t.Fatalf("-check accepted a hand-edited corpus:\n%s", res.stdout)
			}
			if !strings.Contains(res.stderr, "not what the generator produces") {
				t.Errorf("stderr %q does not explain the failure", res.stderr)
			}
		})
	}
}

func t98Render(t *testing.T, c evalcorpus.Corpus) []byte {
	t.Helper()
	out, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	return append(out, '\n')
}

// TestT98RegenerationIsByteIdentical runs the generator twice into two files and
// compares the bytes, which is the ticket's first acceptance criterion stated at
// the command rather than at the package.
func TestT98RegenerationIsByteIdentical(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.json")
	second := filepath.Join(dir, "second.json")

	for _, out := range []string{first, second} {
		res := t98Run(t, "-seed", t98Seed, "-out", out)
		if res.code != 0 {
			t.Fatalf("generating %s: %s%s", out, res.stdout, res.stderr)
		}
	}
	a := readT98File(t, first)
	b := readT98File(t, second)
	if !bytes.Equal(a, b) {
		t.Fatalf("two runs of the same command differ: %d vs %d bytes", len(a), len(b))
	}
	if !bytes.Equal(a, readT98(t, t98Corpus)) {
		t.Error("the generated corpus differs from the committed one")
	}
}

func readT98File(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return b
}

// TestT98CommittedCorpusValidatesAndExtracts is the point of the whole corpus:
// every labelled event has to come back out of the extractor, with the same
// person and the same team. A corpus whose labels the engine cannot reproduce
// would measure the corpus, not the library.
func TestT98CommittedCorpusValidatesAndExtracts(t *testing.T) {
	cfg, err := catalog.DefaultConfig()
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	c := decodeT98(t, readT98(t, t98Corpus))
	if err := evalcorpus.Validate(c, cfg); err != nil {
		t.Fatalf("Validate: %v", err)
	}

	eng, err := New(DefaultConfig())
	if err != nil {
		t.Fatalf("engine: %v", err)
	}
	missed := 0
	for _, a := range c.Articles {
		f, err := eng.Extract(domain.Article{
			ID:          a.ID,
			Competition: domain.Competition(a.Competition),
			Title:       a.Title,
			Content:     a.Content,
			PublishedAt: a.Source.PublishedAt,
		})
		if err != nil {
			t.Fatalf("%s: Extract: %v", a.ID, err)
		}
		for _, want := range a.Annotation.Events {
			if !t98HasEvent(f.Events, want) {
				missed++
				t.Errorf("%s: labelled %s / %s / %s, extractor returned %s",
					a.ID, want.Action, want.Person, want.Team, t98Actions(f.Events))
			}
		}
	}
	if missed > 0 {
		t.Fatalf("%d labelled events did not extract", missed)
	}
}

// TestT98CommittedCorpusExtractsEveryLabelledField is the tightest statement of
// what the corpus is for. Finding the event is not enough: every field the label
// states has to come back identical, and the extractor has to assert nothing the
// article does not say.
//
// The looser check above answers "did the engine find it". This one answers
// "is the label still true", which is the property that makes the corpus worth
// measuring against. A label that drifts from the text it came from, a template
// that lets the extractor claim a club the prose never names, or a status the
// article does not support all fail here.
func TestT98CommittedCorpusExtractsEveryLabelledField(t *testing.T) {
	c := decodeT98(t, readT98(t, t98Corpus))

	t98AssertExactExtraction(t, c)
}

// TestT98GeneratedCorpusExtractsExactly runs the same check over a corpus built
// in this process rather than read off disk.
//
// The committed file is the output of the generator, so a test that only reads
// the file cannot see a defect in the generator: it would keep passing while the
// templates and the labelling drifted, and the drift would only surface the next
// time someone regenerated. Generating here ties the two together.
func TestT98GeneratedCorpusExtractsExactly(t *testing.T) {
	cfg, err := catalog.DefaultConfig()
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	p, err := scaledcoverage.Load(t98Profile)
	if err != nil {
		t.Fatalf("profile: %v", err)
	}
	c, err := corpusgen.Generate(cfg, corpusgen.Options{Seed: t98Seed, Profile: p})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	t98AssertExactExtraction(t, c)
}

// t98AssertExactExtraction requires that every labelled event comes back out of
// the extractor field for field, and that the extractor asserts nothing else.
func t98AssertExactExtraction(t *testing.T, c evalcorpus.Corpus) {
	t.Helper()
	eng, err := New(DefaultConfig())
	if err != nil {
		t.Fatalf("engine: %v", err)
	}
	for _, a := range c.Articles {
		f, err := eng.Extract(domain.Article{
			ID:          a.ID,
			Competition: domain.Competition(a.Competition),
			Title:       a.Title,
			Content:     a.Content,
			PublishedAt: a.Source.PublishedAt,
		})
		if err != nil {
			t.Fatalf("%s: Extract: %v", a.ID, err)
		}
		got := map[string]domain.Event{}
		for _, ev := range f.Events {
			if !ev.Primary {
				continue
			}
			got[t98Key(string(ev.Action), ev)] = ev
		}
		for _, want := range a.Annotation.Events {
			key := t98WantKey(want)
			if _, ok := got[key]; !ok {
				t.Errorf("%s: label %s not reproduced; extractor asserted %s",
					a.ID, key, strings.Join(t98Keys(f.Events), "; "))
				continue
			}
			delete(got, key)
		}
		// Anything left was asserted by the extractor and stated nowhere in the
		// label: either the corpus under-labels the article or the engine is
		// inventing a claim.
		for key := range got {
			t.Errorf("%s: extractor asserted %s, which the label does not state", a.ID, key)
		}
	}
}

// t98Key is the identity of an event as far as this corpus is concerned: the
// fields the annotation schema can state and the extractor can return. Score and
// venue are not in it because domain.Event carries neither.
func t98Key(action string, ev domain.Event) string {
	person := ""
	if ev.Person != nil {
		person = ev.Person.Name
	}
	return strings.Join([]string{action, person, string(ev.Team), string(ev.Opponent),
		string(ev.Competition), string(ev.Status), ev.EventDate}, "|")
}

func t98WantKey(want evalcorpus.Event) string {
	return strings.Join([]string{want.Action, want.Person, want.Team, want.Opponent,
		want.Competition, want.Status, want.Date}, "|")
}

func t98Keys(events []domain.Event) []string {
	out := make([]string, 0, len(events))
	for _, ev := range events {
		out = append(out, t98Key(string(ev.Action), ev))
	}
	return out
}

func t98HasEvent(got []domain.Event, want evalcorpus.Event) bool {
	for _, ev := range got {
		if string(ev.Action) != want.Action {
			continue
		}
		if want.Person != "" && (ev.Person == nil || ev.Person.Name != want.Person) {
			continue
		}
		if want.Team != "" && string(ev.Team) != want.Team {
			continue
		}
		return true
	}
	return false
}

func t98Actions(events []domain.Event) string {
	out := make([]string, 0, len(events))
	for _, ev := range events {
		out = append(out, string(ev.Action))
	}
	if len(out) == 0 {
		return "nothing"
	}
	return strings.Join(out, ", ")
}

// TestT98CommittedCorpusNamesAreSynthetic is the leak backstop on the file that
// ships: every labelled person has to come from the pseudonym vocabulary the
// generator draws, so none of them is a real player.
func TestT98CommittedCorpusNamesAreSynthetic(t *testing.T) {
	c := decodeT98(t, readT98(t, t98Corpus))
	names := scaledcorpus.NewPseudonym(t98Seed)
	pool := map[string]bool{}
	for i := 0; i < 100000; i++ {
		pool[names.SyntheticName(i)] = true
	}
	checked := 0
	for _, a := range c.Articles {
		for _, ev := range a.Annotation.Events {
			if ev.Person == "" {
				continue
			}
			checked++
			if !pool[ev.Person] {
				t.Errorf("%s: person %q is not in the synthetic pool", a.ID, ev.Person)
			}
		}
	}
	if checked == 0 {
		t.Fatal("the corpus labels no person at all")
	}
}
