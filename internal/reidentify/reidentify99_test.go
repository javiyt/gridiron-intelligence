package reidentify

import (
	"strings"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/catalog"
	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
	"github.com/javiyt/gridiron-intelligence/internal/scaledcorpus"
)

// The audit is the thing that says whether a corpus is safe to publish, so the
// tests that matter here are the negative ones: an audit that cannot be made to
// fail is decoration. Every check below is proved by injecting the thing it
// claims to reject.

const (
	t99Seed   = "gridiron-synthetic-v1"
	t99Corpus = "synthetic"
)

func t99Config(t *testing.T) domain.Config {
	t.Helper()
	cfg, err := catalog.DefaultConfig()
	if err != nil {
		t.Fatalf("loading the catalogue: %v", err)
	}
	return cfg
}

// t99Article is one clean article: a pseudonym, a real club, a reserved URL and
// no origin detail.
func t99Article(t *testing.T, id, title, content, person string) evalcorpus.Article {
	t.Helper()
	return evalcorpus.Article{
		ID:          id,
		Competition: "NFL",
		Title:       title,
		Content:     content,
		Source: evalcorpus.Source{
			Kind:          "reconstructed",
			URL:           "https://news.example.invalid/story/" + id,
			License:       "reconstructed-fixtures",
			Reconstructed: true,
		},
		Annotation: evalcorpus.Annotation{Events: []evalcorpus.Event{{
			Action: "signed", Person: person, Team: "Miami Dolphins", Status: "asserted",
		}}},
	}
}

// t99CorpusBuild is a one-article corpus with a clean default, so a test can
// change exactly one thing.
func t99CorpusBuild(t *testing.T, a evalcorpus.Article) evalcorpus.Corpus {
	t.Helper()
	return evalcorpus.Corpus{
		Version:  evalcorpus.CorpusVersion,
		License:  evalcorpus.Policy{Policy: "synthetic"},
		Articles: []evalcorpus.Article{a},
	}
}

func t99Clean(t *testing.T) (evalcorpus.Corpus, evalcorpus.Article) {
	t.Helper()
	person := scaledcorpus.NewPseudonym(t99Seed).SyntheticName(3)
	a := t99Article(t, "ar-clean", "Dolphins sign "+person,
		"The Miami Dolphins signed "+person+" to a two-year deal.", person)
	return t99CorpusBuild(t, a), a
}

func t99Audit(t *testing.T, c evalcorpus.Corpus) Report {
	t.Helper()
	return Audit(c, Options{Config: t99Config(t)})
}

func t99Has(rep Report, code string) bool {
	for _, f := range rep.Findings {
		if f.Code == code {
			return true
		}
	}
	return false
}

// TestT99CleanCorpusPasses is the baseline every negative test below deviates
// from. If it fails, the negative tests prove nothing.
func TestT99CleanCorpusPasses(t *testing.T) {
	c, _ := t99Clean(t)
	rep := t99Audit(t, c)
	if !rep.OK() {
		t.Fatalf("clean corpus flagged: %s", rep)
	}
	if rep.Persons != 1 {
		t.Errorf("persons = %d, want 1", rep.Persons)
	}
}

// TestT99RealNameIsFlagged is the ticket's central negative criterion: the
// audit fails when a real person name is put into a corpus. It is not a list
// of real names doing the work — the name below is invented and still flagged,
// because the check is that the name is not one the pools can write.
func TestT99RealNameIsFlagged(t *testing.T) {
	c, _ := t99Clean(t)
	c.Articles[0].Title = "Dolphins sign Tom Brady"
	c.Articles[0].Content = "The Miami Dolphins signed Tom Brady to a two-year deal."
	c.Articles[0].Annotation.Events[0].Person = "Tom Brady"
	rep := t99Audit(t, c)
	if !t99Has(rep, CodeNameNotSynthetic) {
		t.Fatalf("a name outside the closed vocabulary was not flagged: %s", rep)
	}
	if !t99Has(rep, CodePersonNotSynthetic) {
		t.Errorf("a labelled person outside the pools was not flagged: %s", rep)
	}
}

// TestT99InventedNameIsFlagged proves the check is closed-vocabulary rather
// than a blacklist: "Prufrock D. Nobody" is not a famous player and is still
// rejected, because no pool can have written it.
func TestT99InventedNameIsFlagged(t *testing.T) {
	c, _ := t99Clean(t)
	c.Articles[0].Content = "The Miami Dolphins signed Prufrock D. Nobody to a one-year deal."
	c.Articles[0].Annotation.Events[0].Person = "Prufrock D. Nobody"
	rep := t99Audit(t, c)
	if !t99Has(rep, CodePersonNotSynthetic) {
		t.Fatalf("an invented name was accepted: %s", rep)
	}
}

// TestT99SurnameAloneIsFlagged covers the shape a substitution leaves behind
// when the mapping is applied to a surname only: a pseudonym's halves are not
// vocabulary words, so a half-name is still a name.
func TestT99SurnameAloneIsFlagged(t *testing.T) {
	c, _ := t99Clean(t)
	c.Articles[0].Content = "The Miami Dolphins signed Crumpham to a one-year deal."
	rep := t99Audit(t, c)
	if !t99Has(rep, CodeNameNotSynthetic) {
		t.Fatalf("a surname fragment was accepted: %s", rep)
	}
}

// TestT99PseudonymAfterARoleWordIsNotFlagged is the false-positive guard.
// "Quarterback X. Y" is one capitalised run, and only the last three words are
// the name; without the suffix rule the audit would flag every name that
// follows a position word.
func TestT99PseudonymAfterARoleWordIsNotFlagged(t *testing.T) {
	c, _ := t99Clean(t)
	person := scaledcorpus.NewPseudonym(t99Seed).SyntheticName(11)
	c.Articles[0].Title = person + " returns to the Dolphins"
	c.Articles[0].Content = "Quarterback " + person + " announced he will return for the season."
	c.Articles[0].Annotation.Events[0].Person = person
	rep := t99Audit(t, c)
	if !rep.OK() {
		t.Fatalf("a pseudonym preceded by a role word was flagged: %s", rep)
	}
}

// TestT99ResolvableURLIsFlagged is the other hard negative: no article may
// carry a URL that could be fetched.
func TestT99ResolvableURLIsFlagged(t *testing.T) {
	cases := map[string]string{
		"source host resolves":  "https://www.espn.com/nfl/story/_/id/1234",
		"source host is a real": "https://espn.com/story",
		"text carries a link":   "",
		"text carries a host":   "",
		"credentials in a URL":  "",
	}
	for name, url := range cases {
		t.Run(name, func(t *testing.T) {
			c, _ := t99Clean(t)
			switch name {
			case "text carries a link":
				c.Articles[0].Content += " Full report at https://example.com/report."
			case "text carries a host":
				c.Articles[0].Content += " The full table is at espn.com."
			case "credentials in a URL":
				c.Articles[0].Source.URL = "https://user:pass@example.invalid/x"
			default:
				c.Articles[0].Source.URL = url
			}
			rep := t99Audit(t, c)
			if !t99Has(rep, CodeResolvableURL) {
				t.Fatalf("a resolvable or fetchable reference was accepted: %s", rep)
			}
		})
	}
}

// TestT99ReservedURLsAreAccepted is the positive half: a reserved domain is
// exactly what the corpora use, and it must not be flagged.
func TestT99ReservedURLsAreAccepted(t *testing.T) {
	for _, u := range []string{
		"https://news.example.invalid/story/x",
		"https://store.localhost/story/x",
		"http://example.test/x",
	} {
		c, _ := t99Clean(t)
		c.Articles[0].Source.URL = u
		if rep := t99Audit(t, c); !rep.OK() {
			t.Errorf("reserved URL %q was flagged: %s", u, rep)
		}
	}
}

// TestT99BiographicalDetailIsFlagged is the check a rename cannot satisfy: a
// pseudonym attached to a real birthplace can still find a real person.
func TestT99BiographicalDetailIsFlagged(t *testing.T) {
	cases := []string{
		"He was born in Rwanda and grew up mostly in Quebec.",
		"She is originally from Waco.",
		"He is a native of Honolulu.",
		"The club said he hails from Xavier.",
	}
	for _, frag := range cases {
		t.Run(frag, func(t *testing.T) {
			c, _ := t99Clean(t)
			c.Articles[0].Content = c.Articles[0].Content + " " + frag
			rep := t99Audit(t, c)
			if !t99Has(rep, CodeBiographicalDetail) {
				t.Fatalf("origin detail %q was accepted: %s", frag, rep)
			}
		})
	}
}

// TestT99BiographicalDetailNeedsAPerson is the false-positive guard on the
// check above: a place with no person in the article is not an
// identification, it is coverage.
func TestT99BiographicalDetailNeedsAPerson(t *testing.T) {
	c, _ := t99Clean(t)
	c.Articles[0].Annotation.Events = nil
	c.Articles[0].Content = "The Dolphins opened a facility in Waco before the season."
	rep := t99Audit(t, c)
	if t99Has(rep, CodeBiographicalDetail) {
		t.Fatalf("an origin clause with no person was flagged: %s", rep)
	}
}

// TestT99OrdinaryCapitalIsNotAName is the third false-positive guard. A word
// the writer also used lower-cased is vocabulary, not a proper noun.
func TestT99OrdinaryCapitalIsNotAName(t *testing.T) {
	c, _ := t99Clean(t)
	c.Articles[0].Content = "The deal was announced on Tuesday. The club said the terms were agreed."
	if rep := t99Audit(t, c); !rep.OK() {
		t.Fatalf("ordinary capitals were flagged: %s", rep)
	}
}

// TestT99AuditIsDeterministic is a reproducibility requirement: two runs over
// the same corpus produce the same document, in the same order, so a recorded
// report can be diffed.
func TestT99AuditIsDeterministic(t *testing.T) {
	c, _ := t99Clean(t)
	c.Articles = append(c.Articles, evalcorpus.Article{
		ID:      "ar-z",
		Title:   "Something nobody accounted for",
		Content: "Zurqval P. Notatail joined the club.",
		Source: evalcorpus.Source{
			Kind: "reconstructed", URL: "https://x.example.invalid/z",
			License: "reconstructed-fixtures", Reconstructed: true,
		},
	})
	first := t99Audit(t, c)
	for i := 0; i < 20; i++ {
		again := t99Audit(t, c)
		if len(again.Findings) != len(first.Findings) {
			t.Fatalf("finding count changed between runs: %d then %d", len(first.Findings), len(again.Findings))
		}
		for j := range first.Findings {
			if first.Findings[j] != again.Findings[j] {
				t.Fatalf("finding %d differs between runs: %+v then %+v", j, first.Findings[j], again.Findings[j])
			}
		}
	}
	if !t99Has(first, CodeNameNotSynthetic) {
		t.Fatalf("an unknown name was not flagged: %s", first)
	}
}

// TestT99VocabularyStaysSmall is the guard against the audit rotting into the
// thing it was built to avoid. A vocabulary long enough to be a catalogue of
// people would be the blacklist by another name, and nobody would notice
// because it grows one word at a time.
func TestT99VocabularyStaysSmall(t *testing.T) {
	const ceiling = 120
	v := Vocabulary()
	if len(v) > ceiling {
		t.Fatalf("the vocabulary has %d words; the ceiling is %d. Adding a word "+
			"means a person has read it, and a vocabulary that grows past a "+
			"hundred words is a catalogue in all but name.", len(v), ceiling)
	}
	seen := map[string]bool{}
	for _, w := range v {
		if seen[w] {
			t.Errorf("the vocabulary repeats %q", w)
		}
		seen[w] = true
		if strings.Contains(w, " ") {
			t.Errorf("the vocabulary entry %q is not a single word", w)
		}
	}
}

// TestT99KnownExtendsTheVocabulary lets a caller audit material the repository
// does not carry, without editing the committed list.
func TestT99KnownExtendsTheVocabulary(t *testing.T) {
	c, _ := t99Clean(t)
	c.Articles[0].Content += " The visit was arranged through Qyzrph."
	if rep := t99Audit(t, c); !t99Has(rep, CodeNameNotSynthetic) {
		t.Fatalf("an unknown proper noun was accepted: %s", rep)
	}
	rep := Audit(c, Options{Config: t99Config(t), Known: []string{"Qyzrph"}})
	if !rep.OK() {
		t.Fatalf("a caller-vouched proper noun was still flagged: %s", rep)
	}
}

// TestT99AuditTakesTheCorpusByValue is the no-I/O guarantee expressed as a
// test rather than a comment: the package never opens a file, so the same
// corpus value audits the same way wherever it came from.
func TestT99AuditTakesTheCorpusByValue(t *testing.T) {
	c, _ := t99Clean(t)
	before := t99Audit(t, c)
	c.Articles[0].Content = "The Miami Dolphins signed Zurqval P. Notatail to a one-year deal."
	after := t99Audit(t, c)
	if before.OK() == after.OK() {
		t.Fatalf("the audit did not notice a changed corpus: %s", after)
	}
	if rep := t99Audit(t, c); rep.Findings == nil || len(rep.Findings) != len(after.Findings) {
		t.Errorf("a second audit over the same value differs: %d then %d",
			len(after.Findings), len(rep.Findings))
	}
}
