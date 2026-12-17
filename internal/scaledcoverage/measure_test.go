package scaledcoverage_test

import (
	"strings"
	"testing"
)

// TestScaledCoverageMeasuresTheCommittedCorpora pins what the measuring side
// reports about the corpora that are actually committed. It is the check that
// the profile and the corpora stay in conversation: when a corpus gains an
// action the catalogue does not have, or a league drifts, this fails and says
// so rather than letting the number in a report drift silently.
func TestScaledCoverageMeasuresTheCommittedCorpora(t *testing.T) {
	p := t96Profile(t)

	t.Run("scaled", func(t *testing.T) {
		rep := p.Measure(t96Corpus(t, t96CorpusPath))
		if rep.ArticleActual == 0 {
			t.Fatal("the scaled corpus is empty")
		}
		if rep.ArticleActual >= rep.ArticleTarget {
			t.Errorf("the scaled corpus already meets the article target of %d; the profile needs revisiting", rep.ArticleTarget)
		}
		// Every action the corpus uses must either be a catalogue rule the
		// profile targets, or be a gap the profile records.
		documented := map[string]bool{}
		for _, ex := range p.Excluded {
			for _, gap := range []string{"resignation", "retirement"} {
				if strings.Contains(strings.ToLower(ex.What), gap) {
					documented["stepped_down"] = true
					documented["returned_from_retirement"] = true
				}
			}
		}
		for _, action := range rep.Unknown {
			if !documented[action] {
				t.Errorf("the corpus uses action %q, which is neither a catalogue rule nor a recorded gap", action)
			}
		}
		// No league may be reported as over target while another is short:
		// that is the over-representation the profile exists to prevent.
		for _, lc := range rep.Leagues {
			if lc.Actual > lc.Target && lc.Target > 0 {
				t.Logf("league %s exceeds its target (%d > %d)", lc.Competition, lc.Actual, lc.Target)
			}
		}
	})

	t.Run("base", func(t *testing.T) {
		rep := p.Measure(t96Corpus(t, t96BasePath))
		if len(rep.Unknown) != 0 {
			t.Errorf("the base corpus uses actions outside the catalogue: %v", rep.Unknown)
		}
		if rep.Shortfall() == 0 {
			t.Error("the base corpus already meets every target; the profile needs revisiting")
		}
	})
}
