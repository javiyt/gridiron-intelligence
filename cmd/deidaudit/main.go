// Command deidaudit audits a committed evaluation corpus for re-identification
// risk.
//
// It performs no network access: the catalogue is embedded, the pseudonym
// pools and the vocabulary are embedded, and the only file it reads is the
// corpus it is pointed at.
//
//	go run ./cmd/deidaudit -corpus testdata/corpus/synthetic-v1.json
//	go run ./cmd/deidaudit -check testdata/corpus/DEIDENTIFIED.json
//
// -check regenerates the recorded findings and compares them to the committed
// record, so a corpus that grows a new finding fails CI and a corpus that
// clears a recorded one is asked to retire the record.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"

	"github.com/javiyt/gridiron-intelligence/internal/catalog"
	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
	"github.com/javiyt/gridiron-intelligence/internal/reidentify"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "deidaudit:", err)
		os.Exit(1)
	}
}

// record is the committed audit record: what each corpus produced, and the
// audit version that produced it.
type record struct {
	Version string         `json:"version"`
	Corpora []corpusRecord `json:"corpora"`
}

type corpusRecord struct {
	Path     string               `json:"path"`
	Audit    string               `json:"audit"`
	Articles int                  `json:"articles"`
	Persons  int                  `json:"persons"`
	Findings []reidentify.Finding `json:"findings,omitempty"`
	Note     string               `json:"note,omitempty"`
	Cleared  string               `json:"cleared_by,omitempty"`
}

// say writes one line of the report. The report is the command's whole output,
// so a writer that fails has lost the result rather than decorated it.
func say(w *os.File, format string, args ...any) error {
	_, err := fmt.Fprintf(w, format, args...)
	return err
}

func run(args []string, stdout, stderr *os.File) error {
	fs := flag.NewFlagSet("deidaudit", flag.ContinueOnError)
	fs.SetOutput(stderr)
	corpus := fs.String("corpus", "", "corpus to audit")
	check := fs.String("check", "", "compare the audit against this recorded findings file")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, err := catalog.DefaultConfig()
	if err != nil {
		return fmt.Errorf("load catalog: %w", err)
	}

	if *check != "" {
		return doCheck(*check, cfg, stdout)
	}
	if *corpus == "" {
		return fmt.Errorf("-corpus is required (or -check)")
	}
	c, err := readCorpus(*corpus)
	if err != nil {
		return err
	}
	rep := reidentify.Audit(c, reidentify.Options{Config: cfg})
	if err := say(stdout, "%s", rep); err != nil {
		return err
	}
	if !rep.OK() {
		return fmt.Errorf("%d findings in %s", len(rep.Findings), *corpus)
	}
	return nil
}

// doCheck audits every corpus in the record and requires the findings to match
// it exactly.
//
// It compares findings rather than counts: a corpus that trades one finding for
// another has not got safer, and a count would wave it through.
func doCheck(path string, cfg domain.Config, stdout *os.File) error {
	raw, err := os.ReadFile(path) // #nosec G304 -- CLI flag, operator-supplied path
	if err != nil {
		return fmt.Errorf("read record: %w", err)
	}
	var rec record
	if err := json.Unmarshal(raw, &rec); err != nil {
		return fmt.Errorf("parse record: %w", err)
	}
	if rec.Version != reidentify.Version {
		return fmt.Errorf("record was written by audit v%s, this build is v%s",
			rec.Version, reidentify.Version)
	}
	bad := 0
	for _, cr := range rec.Corpora {
		c, err := readCorpus(cr.Path)
		if err != nil {
			return err
		}
		rep := reidentify.Audit(c, reidentify.Options{Config: cfg})
		// Counts are compared as well as findings: a corpus that lost an
		// article has lost the audit's reach over it, and a finding count
		// alone would not notice.
		if rep.Articles != cr.Articles || rep.Persons != cr.Persons {
			bad++
			if err := say(stdout, "DRIFT %s: recorded %d articles / %d persons, audit says %d / %d\n",
				cr.Path, cr.Articles, cr.Persons, rep.Articles, rep.Persons); err != nil {
				return err
			}
			continue
		}
		if !sameFindings(rep.Findings, cr.Findings) {
			bad++
			if err := say(stdout, "DRIFT %s: recorded %d findings, audit found %d\n",
				cr.Path, len(cr.Findings), len(rep.Findings)); err != nil {
				return err
			}
			for _, f := range only(rep.Findings, cr.Findings) {
				if err := say(stdout, "  new:     %s\n", f); err != nil {
					return err
				}
			}
			for _, f := range only(cr.Findings, rep.Findings) {
				if err := say(stdout, "  gone:    %s\n", f); err != nil {
					return err
				}
			}
			continue
		}
		note := ""
		if len(rep.Findings) > 0 {
			note = fmt.Sprintf(" (%d recorded: %s)", len(rep.Findings), clearedOr(cr))
		}
		if err := say(stdout, "  ok   %s: %d articles, %d persons%s\n",
			cr.Path, rep.Articles, rep.Persons, note); err != nil {
			return err
		}
	}
	if bad > 0 {
		return fmt.Errorf("%d corpora disagree with %s", bad, path)
	}
	return nil
}

// clearedOr is the reason a recorded finding is allowed to stand. A finding
// with no reason is a finding nobody has decided about.
func clearedOr(cr corpusRecord) string {
	if cr.Cleared != "" {
		return cr.Cleared
	}
	return "no reason recorded"
}

func only(a, b []reidentify.Finding) []reidentify.Finding {
	in := map[string]bool{}
	for _, f := range b {
		in[f.String()] = true
	}
	var out []reidentify.Finding
	for _, f := range a {
		if !in[f.String()] {
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}

func sameFindings(a, b []reidentify.Finding) bool {
	if len(a) != len(b) {
		return false
	}
	as, bs := keys(a), keys(b)
	sort.Strings(as)
	sort.Strings(bs)
	for i := range as {
		if as[i] != bs[i] {
			return false
		}
	}
	return true
}

func keys(fs []reidentify.Finding) []string {
	out := make([]string, 0, len(fs))
	for _, f := range fs {
		out = append(out, f.String())
	}
	return out
}

func readCorpus(path string) (evalcorpus.Corpus, error) {
	raw, err := os.ReadFile(path) // #nosec G304 -- CLI flag, operator-supplied path
	if err != nil {
		return evalcorpus.Corpus{}, fmt.Errorf("read corpus: %w", err)
	}
	var c evalcorpus.Corpus
	if err := json.Unmarshal(raw, &c); err != nil {
		return evalcorpus.Corpus{}, fmt.Errorf("parse corpus: %w", err)
	}
	return c, nil
}
