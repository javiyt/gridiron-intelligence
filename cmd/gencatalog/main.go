// Command gencatalog is the deterministic catalogue generator for the
// gridiron-intelligence library. It parses the official NCAA FBS/FCS
// standings HTML (fetched live from ncaa.com with -live, or read from local
// snapshots otherwise), merges the parsed teams with the verified metadata
// table in internal/cataloggen and emits the per-league / per-conference
// JSON team files embedded by internal/catalog.
//
// Usage:
//
//	gencatalog                 # regenerate from snapshots
//	gencatalog -live           # fetch live standings, refresh snapshots, regenerate
//	gencatalog -out DIR        # write team files to DIR (default: internal/catalog)
//	gencatalog -validate       # offline: validate all catalogue documents
//	                           # against the schemas (internal/catalogcheck)
//	gencatalog -root DIR -validate  # validate the tree at DIR (default ".")
//	gencatalog -check DIR      # offline: regenerate from snapshots and compare
//	                           # DIR's committed team files id-by-id
//	                           # (default internal/catalog)
//
// With identical inputs (snapshot HTML + metadata table) the tool writes
// byte-identical files.
package main

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/javiyt/gridiron-intelligence/internal/catalogcheck"
	"github.com/javiyt/gridiron-intelligence/internal/cataloggen"
)

var (
	fbsURL = "https://www.ncaa.com/standings/football/fbs"
	fcsURL = "https://www.ncaa.com/standings/football/fcs"
)

func main() {
	var (
		live     = flag.Bool("live", false, "fetch live standings from ncaa.com and refresh the snapshots")
		out      = flag.String("out", "internal/catalog", "output directory for the team JSON files")
		snapDir  = flag.String("snap", "internal/catalog/snapshots", "directory holding the standings HTML snapshots")
		validate = flag.Bool("validate", false, "offline: validate every catalogue document (team, rules, roles, provenance, taxonomy) against the schemas via internal/catalogcheck and exit")
		root     = flag.String("root", ".", "repository root for -validate (must contain internal/catalog and internal/taxonomy)")
		check    = flag.Bool("check", false, "offline: regenerate from the committed snapshots and compare the committed team files id-by-id, reporting affected ids")
		checkDir = flag.String("check-dir", "internal/catalog", "directory of committed team files for -check")
	)
	flag.Parse()

	if *validate {
		if err := catalogcheck.Validate(*root); err != nil {
			fatal("%v", err)
		}
		fmt.Println("catalogue documents valid (schemas v1: strict JSON, canonical form, ordering, cross-file contracts)")
		return
	}

	if *check {
		files, err := regenerateFromSnapshots(*snapDir)
		if err != nil {
			fatal("regenerating from snapshots: %v", err)
		}
		if err := cataloggen.Compare(*checkDir, files); err != nil {
			fatal("%v", err)
		}
		fmt.Println("committed team files match the regenerated snapshot output (byte-identical, no id-level drift)")
		return
	}

	fbsHTML, fcsHTML, err := loadStandings(*live, *snapDir)
	if err != nil {
		fatal("loading standings: %v", err)
	}
	fbsBlocks, err := cataloggen.ParseStandingsHTML(fbsHTML)
	if err != nil {
		fatal("parsing FBS standings: %v", err)
	}
	fcsBlocks, err := cataloggen.ParseStandingsHTML(fcsHTML)
	if err != nil {
		fatal("parsing FCS standings: %v", err)
	}

	files, err := cataloggen.Generate(fbsBlocks, fcsBlocks)
	if err != nil {
		fatal("generating catalogue: %v", err)
	}

	if err := os.MkdirAll(*out, 0o750); err != nil {
		fatal("creating output dir: %v", err)
	}
	for _, name := range cataloggen.SortedNames(files) {
		// G306: generated catalogue source files; written owner-only.
		if err := os.WriteFile(filepath.Join(*out, name), files[name], 0o600); err != nil {
			fatal("writing %s: %v", name, err)
		}
		fmt.Printf("wrote %-24s %6d bytes\n", name, len(files[name]))
	}
	total := 0
	for _, b := range files {
		total += len(b)
	}
	fmt.Printf("total: %d files, %d bytes\n", len(files), total)
}

func regenerateFromSnapshots(snapDir string) (cataloggen.Files, error) {
	fbsHTML, fcsHTML, err := loadStandings(false, snapDir)
	if err != nil {
		return nil, err
	}
	fbsBlocks, err := cataloggen.ParseStandingsHTML(fbsHTML)
	if err != nil {
		return nil, fmt.Errorf("parsing FBS standings: %w", err)
	}
	fcsBlocks, err := cataloggen.ParseStandingsHTML(fcsHTML)
	if err != nil {
		return nil, fmt.Errorf("parsing FCS standings: %w", err)
	}
	return cataloggen.Generate(fbsBlocks, fcsBlocks)
}

func loadStandings(live bool, snapDir string) (fbs, fcs string, err error) {
	if live {
		fbs, err = fetch(fbsURL)
		if err != nil {
			return "", "", fmt.Errorf("fetching FBS: %w", err)
		}
		fcs, err = fetch(fcsURL)
		if err != nil {
			return "", "", fmt.Errorf("fetching FCS: %w", err)
		}
		// G301/G306: local developer-tool snapshot data; owner-only access.
		if err := os.MkdirAll(snapDir, 0o750); err != nil {
			return "", "", err
		}
		if err := os.WriteFile(filepath.Join(snapDir, "fbs.html"), []byte(fbs), 0o600); err != nil {
			return "", "", err
		}
		if err := os.WriteFile(filepath.Join(snapDir, "fcs.html"), []byte(fcs), 0o600); err != nil {
			return "", "", err
		}
		return fbs, fcs, nil
	}
	// G304: developer tool reading a local snapshot directory supplied by
	// the operator, not network input.
	fbsB, err := os.ReadFile(filepath.Join(snapDir, "fbs.html")) // #nosec G304
	if err != nil {
		return "", "", fmt.Errorf("reading FBS snapshot (run with -live to create it): %w", err)
	}
	fcsB, err := os.ReadFile(filepath.Join(snapDir, "fcs.html")) // #nosec G304
	if err != nil {
		return "", "", fmt.Errorf("reading FCS snapshot (run with -live to create it): %w", err)
	}
	return string(fbsB), string(fcsB), nil
}

func fetch(url string) (string, error) {
	client := &http.Client{Timeout: 60 * time.Second}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Safari/537.36 gridiron-intelligence-cataloggen/1.0")
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		if err := resp.Body.Close(); err != nil {
			return "", fmt.Errorf("closing %s: %w", url, err)
		}
		return "", fmt.Errorf("%s returned HTTP %d", url, resp.StatusCode)
	}
	b, err := io.ReadAll(resp.Body)
	closeErr := resp.Body.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", fmt.Errorf("closing %s: %w", url, closeErr)
	}
	if len(b) < 10000 {
		return "", fmt.Errorf("%s returned suspiciously small body (%d bytes)", url, len(b))
	}
	return string(b), nil
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "gencatalog: "+format+"\n", args...)
	os.Exit(1)
}
