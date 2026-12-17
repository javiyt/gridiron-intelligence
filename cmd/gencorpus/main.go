// Command gencorpus writes the synthetic evaluation corpus.
//
// It is build-time tooling, like genscaled and gencatalog: continuous
// integration never runs it to produce artifacts, only to check that a committed
// corpus is still the one the templates and catalogues produce. It performs no
// network access and reads nothing but the flags and the embedded catalogues.
//
//	go run ./cmd/gencorpus -seed gridiron-synthetic-v1 -out testdata/corpus/synthetic-v1.json
//	go run ./cmd/gencorpus -check testdata/corpus/synthetic-v1.json
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/javiyt/gridiron-intelligence/internal/catalog"
	"github.com/javiyt/gridiron-intelligence/internal/corpusgen"
	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
	"github.com/javiyt/gridiron-intelligence/internal/scaledcoverage"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "gencorpus:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr *os.File) error {
	fs := flag.NewFlagSet("gencorpus", flag.ContinueOnError)
	fs.SetOutput(stderr)
	seed := fs.String("seed", "", "seed for the synthetic name, team and slot draws; required to write")
	out := fs.String("out", "", "path to write the corpus to")
	check := fs.String("check", "", "regenerate and compare against this corpus; exit 1 on any difference")
	profile := fs.String("profile", "testdata/corpus/coverage.json", "coverage profile (#96) driving the league targets")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, err := catalog.DefaultConfig()
	if err != nil {
		return fmt.Errorf("load catalog: %w", err)
	}

	if *check != "" {
		return doCheck(*check, cfg, *profile, stdout)
	}
	if *seed == "" || *out == "" {
		return fmt.Errorf("-seed and -out are required (or -check)")
	}
	p, err := loadProfile(*profile)
	if err != nil {
		return err
	}
	c, err := corpusgen.Generate(cfg, corpusgen.Options{Seed: *seed, Profile: p})
	if err != nil {
		return err
	}
	if err := evalcorpus.Validate(c, cfg); err != nil {
		return fmt.Errorf("generated corpus is invalid: %w", err)
	}
	doc, err := encode(c)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o750); err != nil {
		return fmt.Errorf("create directory: %w", err)
	}
	if err := os.WriteFile(*out, doc, 0o600); err != nil { // #nosec G304 -- CLI flag, operator-supplied output path
		return fmt.Errorf("write corpus: %w", err)
	}
	report, err := c.Report(cfg)
	if err != nil {
		return fmt.Errorf("report: %w", err)
	}
	if err := say(stdout, "wrote %s: %d articles, %d events, %d stories\n", *out,
		report.TotalArticles, countEvents(c), report.Stories); err != nil {
		return err
	}
	// Leagues are reported in catalogue order, not map order: the report is a
	// document two operators may diff, and Go randomises map iteration.
	for _, league := range evalcorpus.Leagues() {
		n := report.ArticlesByLeague[string(league)]
		if n == 0 {
			continue
		}
		if err := say(stdout, "  %-5s %d\n", league, n); err != nil {
			return err
		}
	}
	return nil
}

// say writes one line of the report. The report is the command's whole output,
// so a writer that fails has lost the result rather than decorated it.
func say(w *os.File, format string, args ...any) error {
	_, err := fmt.Fprintf(w, format, args...)
	return err
}

// doCheck regenerates the corpus and compares it to the committed one.
//
// It compares the rendered documents rather than the decoded structures: a
// hand edit that reorders keys or renames a field is still a drift, and a
// structural comparison would wave it through.
func doCheck(path string, cfg domain.Config, profilePath string, stdout *os.File) error {
	p, err := loadProfile(profilePath)
	if err != nil {
		return err
	}
	c, err := corpusgen.Generate(cfg, corpusgen.Options{Seed: Seed, Profile: p})
	if err != nil {
		return err
	}
	want, err := encode(c)
	if err != nil {
		return err
	}
	have, err := os.ReadFile(path) // #nosec G304 -- CLI flag, operator-supplied path
	if err != nil {
		return fmt.Errorf("read committed corpus: %w", err)
	}
	if !bytes.Equal(have, want) {
		return fmt.Errorf("%s is not what the generator produces: regenerate with\n  go run ./cmd/gencorpus -seed %q -out %s",
			path, Seed, path)
	}
	if err := say(stdout, "%s matches the generator: %d articles, %d events\n", path,
		len(c.Articles), countEvents(c)); err != nil {
		return err
	}
	return nil
}

// Seed is the corpus seed. It is a constant rather than a flag so that -check
// has nothing to be given wrong: the committed corpus is reproducible by anyone
// running the command with no arguments at all.
const Seed = "gridiron-synthetic-v1"

func loadProfile(path string) (scaledcoverage.Profile, error) {
	raw, err := os.ReadFile(path) // #nosec G304 -- CLI flag, operator-supplied path
	if err != nil {
		return scaledcoverage.Profile{}, fmt.Errorf("read profile: %w", err)
	}
	var p scaledcoverage.Profile
	if err := json.Unmarshal(raw, &p); err != nil {
		return scaledcoverage.Profile{}, fmt.Errorf("parse profile: %w", err)
	}
	return p, nil
}

// encode renders the corpus the way the committed corpora are rendered: two
// space indentation, HTML unescaped, one trailing newline. Whitespace is part of
// what -check compares, so the rendering is stated once and reused.
func encode(c evalcorpus.Corpus) ([]byte, error) {
	out, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode corpus: %w", err)
	}
	return append(out, '\n'), nil
}

func countEvents(c evalcorpus.Corpus) int {
	n := 0
	for _, a := range c.Articles {
		n += len(a.Annotation.Events)
	}
	return n
}
