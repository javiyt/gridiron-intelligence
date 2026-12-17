// Command genscaled builds the scaled evaluation corpus from a news-store
// snapshot and its model-rewritten text.
//
// It is build-time tooling. It reads two files and writes one, and it is
// never run by CI: the snapshot is not committed, and the rewrite step that
// produced the rewrites file is a model pass, not a program.
//
//	genscaled -snapshot snapshot.jsonl -rewrites rewrites.json -seed SEED -out corpus.json
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/javiyt/gridiron-intelligence/internal/catalog"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
	sc "github.com/javiyt/gridiron-intelligence/internal/scaledcorpus"
)

func main() {
	var (
		snapshotPath = flag.String("snapshot", "", "news-store snapshot as JSON lines (required)")
		rewritesPath = flag.String("rewrites", "", "model-rewritten text plus annotation, as one JSON document (required)")
		seed         = flag.String("seed", "", "pseudonym seed; part of the reproducibility contract (required)")
		out          = flag.String("out", "", "path to write the corpus JSON (required)")
	)
	flag.Parse()

	if *snapshotPath == "" || *rewritesPath == "" || *seed == "" || *out == "" {
		fmt.Fprintln(os.Stderr, "genscaled: -snapshot, -rewrites, -seed and -out are all required")
		os.Exit(1)
	}

	stories, err := readSnapshot(*snapshotPath)
	if err != nil {
		exit("snapshot", err)
	}
	var payload struct {
		Rewrites []sc.Rewrite `json:"rewrites"`
	}
	b, err := os.ReadFile(*rewritesPath)
	if err != nil {
		exit("rewrites", err)
	}
	if err := json.Unmarshal(b, &payload); err != nil {
		exit("rewrites", fmt.Errorf("decoding: %w", err))
	}

	cfg, err := catalog.DefaultConfig()
	if err != nil {
		exit("catalogue", err)
	}
	c, err := sc.Build(*seed, stories, payload.Rewrites, cfg)
	if err != nil {
		exit("build", err)
	}
	// Validate before writing. Build returns a draft; a corpus that does not
	// satisfy the library's own contract is worse than no corpus, because it
	// looks finished.
	if err := evalcorpus.Validate(c, cfg); err != nil {
		exit("validate", err)
	}
	outBytes, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		exit("encode", err)
	}
	if err := os.WriteFile(*out, append(outBytes, '\n'), 0o600); err != nil { // #nosec G304 -- CLI flag, operator-supplied output path
		exit("write", err)
	}

	report, err := c.Report(cfg)
	if err != nil {
		exit("report", err)
	}
	fmt.Printf("articles %d  stories %d  pairs %d\n", report.TotalArticles, report.Stories, report.TotalPairs)
	for league, n := range report.ArticlesByLeague {
		fmt.Printf("  %-5s %d\n", league, n)
	}
}

// readSnapshot loads one JSON object per line, skipping any line that is not
// an object, so a shell header or a trailing blank line cannot break the load.
func readSnapshot(path string) ([]sc.Story, error) {
	b, err := os.ReadFile(path) // #nosec G304 -- CLI flag, operator-supplied snapshot path
	if err != nil {
		return nil, err
	}
	var stories []sc.Story
	for i, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] != '{' {
			continue
		}
		var s sc.Story
		if err := json.Unmarshal([]byte(line), &s); err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		stories = append(stories, s)
	}
	if len(stories) == 0 {
		return nil, fmt.Errorf("no stories found in %s", path)
	}
	return stories, nil
}

func exit(what string, err error) {
	fmt.Fprintf(os.Stderr, "genscaled: %s: %v\n", what, err)
	os.Exit(1)
}
