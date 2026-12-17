// Command gridiron-intelligence is the reference CLI adapter for the library
// (ticket #38). It is a thin wrapper over the public API: every decision is
// made by the engine, and this command only moves JSON in and out.
//
// Usage:
//
//	gridiron-intelligence <command> [flags]
//	gridiron-intelligence -mode extract [flags]   (deprecated alias, see below)
//
// Commands:
//
//	extract    Extract events from a batch of articles.
//	match      Compare exactly two articles pairwise.
//	cluster    Group a batch of articles into same-story clusters.
//	evaluate   Run the offline evaluation corpus and report metrics.
//	version    Print the CLI, taxonomy, fingerprint and configuration versions.
//
// Every command reads a JSON array of articles from stdin (or -input <file>)
// and writes machine-readable JSON to stdout. Diagnostics never mix with data:
// stdout carries exactly one JSON document on success, and on failure stdout is
// empty and stderr carries one JSON error document. The process exit code is
// the machine-readable form of the same failure (see ExitCodes below).
//
// Exit codes:
//
//	0  success
//	1  usage      unknown command, bad flag, missing required flag
//	2  input      article JSON malformed, rejected by validation or over a limit
//	3  config     configuration file unreadable, malformed, invalid or unsupported
//	4  corpus     evaluation corpus unreadable, malformed or invalid
//	5  output     the result could not be written
//
// A failing run produces no partial output: an invalid article yields no
// features at all rather than features for the articles before it.
//
// The command never opens a network connection, never reads the wall clock and
// holds no state between runs, so identical input and configuration always
// produce byte-identical output.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	gridironintelligence "github.com/javiyt/gridiron-intelligence"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
	"github.com/javiyt/gridiron-intelligence/internal/pipeline"
	"github.com/javiyt/gridiron-intelligence/internal/taxonomy"
)

// SchemaVersion is the version of the CLI's JSON contracts. It is recorded in
// every envelope and error document so a consumer can detect a shape change
// instead of guessing at one. Bumping it is a deliberate, documented change.
const SchemaVersion = "1"

// CLIVersion identifies the CLI contract: its commands, flags, exit codes and
// output envelopes. It is versioned like every other contract in this
// repository (configuration, corpus, fingerprint and taxonomy are all "1"), so
// a bump here means a contract change, not a rebuild. It is reported by the
// version command and recorded in every output envelope; it carries no
// timestamp and no build path, so output stays reproducible.
const CLIVersion = "1"

// Exit codes (see the package documentation).
const (
	exitUsage  = 1
	exitInput  = 2
	exitConfig = 3
	exitCorpus = 4
	exitOutput = 5
)

// failure is an error carrying the exit code it maps to. Every error this
// command reports on purpose is a failure; anything else is an output error.
type failure struct {
	exit int
	err  error
}

func (f failure) Error() string { return f.err.Error() }
func (f failure) Unwrap() error { return f.err }

// fail returns a failure with the given exit code.
func fail(exit int, format string, args ...any) error {
	return failure{exit: exit, err: fmt.Errorf(format, args...)}
}

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run is main in a testable form: it takes its arguments and streams and
// returns the exit code instead of calling os.Exit.
func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if err := execute(ctx, args, stdin, stdout); err != nil {
		writeError(stderr, err)
		return exitCode(err)
	}
	return 0
}

// exitCode maps an error to its documented exit code. An error that is not an
// intentional failure is reported as an output error rather than silently
// becoming a usage error.
func exitCode(err error) int {
	var f failure
	if errors.As(err, &f) {
		return f.exit
	}
	return exitOutput
}

func writeError(w io.Writer, err error) {
	doc := struct {
		SchemaVersion string `json:"schema_version"`
		OK            bool   `json:"ok"`
		ExitCode      int    `json:"exit_code"`
		Error         string `json:"error"`
	}{SchemaVersion: SchemaVersion, OK: false, ExitCode: exitCode(err), Error: err.Error()}
	b, merr := json.Marshal(doc)
	if merr != nil {
		// Best effort: a stderr write cannot be reported anywhere else.
		_, _ = fmt.Fprintf(w, "gridiron-intelligence: %v\n", err)
		return
	}
	_, _ = fmt.Fprintf(w, "%s\n", b)
}

// commands lists the supported subcommands. Anything else is a usage error
// that names them, so a typo cannot be mistaken for a mode that exists.
var commands = []string{"extract", "match", "cluster", "evaluate", "version", "help"}

func execute(ctx context.Context, args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		return fail(exitUsage, "no command given; expected one of %s", strings.Join(commands, ", "))
	}
	// Deprecated form: `gridiron-intelligence -mode extract`. It is kept so
	// scripts written against the pre-ticket-#38 CLI keep working, and it is
	// translated into the equivalent subcommand invocation.
	if strings.HasPrefix(args[0], "-") {
		return legacy(ctx, args, stdin, stdout)
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "extract", "match", "cluster":
		return decisionCommand(ctx, cmd, rest, stdin, stdout)
	case "evaluate":
		return evaluateCommand(ctx, rest, stdout)
	case "version":
		return versionCommand(rest, stdout)
	case "help":
		return usage(stdout)
	default:
		return fail(exitUsage, "unknown command %q; expected one of %s", cmd, strings.Join(commands, ", "))
	}
}

// legacy handles the deprecated `-mode <name>` invocation by lifting the mode
// out of the argument list and re-dispatching to the equivalent subcommand, so
// every other flag keeps its meaning and the two forms cannot drift apart.
func legacy(ctx context.Context, args []string, stdin io.Reader, stdout io.Writer) error {
	mode, rest, ok := extractMode(args)
	if !ok {
		return fail(exitUsage, "no -mode flag; expected one of %s as a subcommand", strings.Join(commands, ", "))
	}
	switch mode {
	case "extract", "match", "cluster":
	case "evaluate":
		return fail(exitUsage, "-mode evaluate is deprecated; use `gridiron-intelligence evaluate -corpus <file>`")
	default:
		return fail(exitUsage, "unknown mode %q; expected extract, match, cluster or evaluate", mode)
	}
	return execute(ctx, append([]string{mode}, rest...), stdin, stdout)
}

// extractMode removes a -mode/--mode flag (in `-mode value` or `-mode=value`
// form) from args and reports the remaining arguments.
func extractMode(args []string) (string, []string, bool) {
	rest := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		var mode string
		switch {
		case a == "-mode" || a == "--mode":
			if i+1 >= len(args) {
				return "", nil, false
			}
			mode = args[i+1]
			i++
		case strings.HasPrefix(a, "-mode="), strings.HasPrefix(a, "--mode="):
			mode = a[strings.Index(a, "=")+1:]
		default:
			rest = append(rest, a)
			continue
		}
		return mode, append(rest, args[i+1:]...), true
	}
	return "", nil, false
}

// options are the flags shared by the article-based commands.
type options struct {
	input     string
	out       string
	raw       bool
	config    string
	window    int
	threshold float64
	maxArt    int
	maxDiag   int
}

func (o *options) register(fs *flag.FlagSet) {
	fs.StringVar(&o.input, "input", "-", `JSON array of articles ("-": stdin)`)
	fs.StringVar(&o.out, "out", "", "write the result to this file instead of stdout")
	fs.BoolVar(&o.raw, "raw", false, "write the bare result instead of the versioned envelope")
	fs.StringVar(&o.config, "config", "", "path to a full JSON configuration")
	fs.IntVar(&o.window, "window-hours", 0, "override the publication window in hours")
	fs.Float64Var(&o.threshold, "text-threshold", 0, "override the text similarity threshold (0-1)")
	fs.IntVar(&o.maxArt, "max-articles", 0, "override the maximum batch size")
	fs.IntVar(&o.maxDiag, "max-diagnostics", 0, "override the maximum diagnostics per result")
}

func decisionCommand(ctx context.Context, cmd string, args []string, stdin io.Reader, stdout io.Writer) error {
	var o options
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	o.register(fs)
	if err := fs.Parse(args); err != nil {
		return fail(exitUsage, "%v", err)
	}
	if fs.NArg() != 0 {
		return fail(exitUsage, "%s takes no positional arguments (got %q)", cmd, fs.Arg(0))
	}
	cfg, err := o.configuration()
	if err != nil {
		return err
	}
	articles, err := readArticles(o.input, stdin)
	if err != nil {
		return err
	}
	if cmd == "match" && len(articles) != 2 {
		return fail(exitInput, "match requires exactly two articles; got %d", len(articles))
	}
	e, err := gridironintelligence.New(cfg)
	if err != nil {
		return fail(exitConfig, "configuration: %v", err)
	}
	// Extraction is all-or-nothing: one rejected article fails the whole run
	// before any output is written, so a caller can never read a partial result.
	features := make([]gridironintelligence.Features, 0, len(articles))
	for _, a := range articles {
		f, err := e.ExtractContext(ctx, a)
		if err != nil {
			return fail(exitInput, "article %q: %v", a.ID, err)
		}
		features = append(features, f)
	}
	var result any
	switch cmd {
	case "extract":
		result = features
	case "match":
		result = e.Match(features[0], features[1])
	case "cluster":
		g, err := e.GroupContext(ctx, features)
		if err != nil {
			return fail(exitInput, "clustering: %v", err)
		}
		result = g
	}
	return emit(o, cmd, e, result, stdout)
}

// configuration resolves the configuration: the default, optionally replaced
// wholesale by -config and then narrowed by the individual overrides. Overrides
// are applied last so a config file plus one override is unambiguous.
func (o options) configuration() (gridironintelligence.Config, error) {
	cfg := gridironintelligence.DefaultConfig()
	if o.config != "" {
		b, err := os.ReadFile(o.config) // #nosec G304 -- CLI flag, operator-supplied config path
		if err != nil {
			return cfg, fail(exitConfig, "config: %v", err)
		}
		if err := json.Unmarshal(b, &cfg); err != nil {
			return cfg, fail(exitConfig, "config: %v", err)
		}
	}
	if o.window != 0 {
		if o.window < 0 {
			return cfg, fail(exitConfig, "-window-hours must not be negative")
		}
		cfg.WindowHours = o.window
	}
	if o.threshold != 0 {
		if o.threshold < 0 || o.threshold > 1 {
			return cfg, fail(exitConfig, "-text-threshold must be between 0 and 1")
		}
		cfg.TextThreshold = o.threshold
	}
	if o.maxArt != 0 {
		if o.maxArt < 0 {
			return cfg, fail(exitConfig, "-max-articles must not be negative")
		}
		cfg.Limits.MaxBatchArticles = o.maxArt
	}
	if o.maxDiag != 0 {
		if o.maxDiag < 0 {
			return cfg, fail(exitConfig, "-max-diagnostics must not be negative")
		}
		cfg.Limits.MaxDiagnostics = o.maxDiag
	}
	return cfg, nil
}

// readArticles reads a JSON array of articles from path, or from r when path is
// "-" or empty. An envelope object with an "articles" member is also accepted,
// so a caller can pin the schema version alongside the data.
func readArticles(path string, r io.Reader) ([]gridironintelligence.Article, error) {
	b, err := readAll(path, r)
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(string(b))
	if trimmed == "" {
		return nil, fail(exitInput, "no articles: %s is empty", sourceName(path))
	}
	if strings.HasPrefix(trimmed, "[") {
		var arts []gridironintelligence.Article
		if err := json.Unmarshal([]byte(trimmed), &arts); err != nil {
			return nil, fail(exitInput, "articles: %v", err)
		}
		if err := gridironintelligence.ValidateArticles(arts); err != nil {
			return nil, fail(exitInput, "articles: %v", err)
		}
		return arts, nil
	}
	var env struct {
		SchemaVersion string                         `json:"schema_version"`
		Articles      []gridironintelligence.Article `json:"articles"`
	}
	if err := json.Unmarshal([]byte(trimmed), &env); err != nil {
		return nil, fail(exitInput, "articles: %v", err)
	}
	if env.Articles == nil {
		return nil, fail(exitInput, "articles: %s holds neither an array of articles nor an \"articles\" member", sourceName(path))
	}
	if err := gridironintelligence.ValidateArticles(env.Articles); err != nil {
		return nil, fail(exitInput, "articles: %v", err)
	}
	return env.Articles, nil
}

func sourceName(path string) string {
	if path == "" || path == "-" {
		return "stdin"
	}
	return path
}

func readAll(path string, r io.Reader) ([]byte, error) {
	if path == "" || path == "-" {
		b, err := io.ReadAll(r)
		if err != nil {
			return nil, fail(exitInput, "reading stdin: %v", err)
		}
		return b, nil
	}
	b, err := os.ReadFile(path) // #nosec G304 -- CLI flag, operator-supplied input path
	if err != nil {
		return nil, fail(exitInput, "reading %s: %v", path, err)
	}
	return b, nil
}

// envelope is the versioned shape every command writes to stdout.
type envelope struct {
	SchemaVersion   string                                `json:"schema_version"`
	Mode            string                                `json:"mode"`
	CLIVersion      string                                `json:"cli_version"`
	ConfigVersion   string                                `json:"config_version"`
	Provenance      gridironintelligence.ConfigProvenance `json:"provenance"`
	TaxonomyVersion string                                `json:"taxonomy_version"`
	Result          any                                   `json:"result"`
}

func emit(o options, mode string, e *gridironintelligence.Engine, result any, stdout io.Writer) error {
	var data []byte
	if o.raw {
		b, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			return fmt.Errorf("encoding result: %w", err)
		}
		data = append(b, '\n')
	} else {
		doc := envelope{
			SchemaVersion: SchemaVersion,
			Mode:          mode,
			CLIVersion:    CLIVersion,
			Provenance:    e.Provenance(),
			Result:        result,
		}
		b, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return fmt.Errorf("encoding result: %w", err)
		}
		data = append(b, '\n')
	}
	if o.out != "" {
		if err := os.WriteFile(o.out, data, 0o600); err != nil { // #nosec G304 -- CLI flag, operator-supplied output path
			return fail(exitOutput, "writing %s: %v", o.out, err)
		}
		return nil
	}
	if _, err := stdout.Write(data); err != nil {
		return fail(exitOutput, "writing stdout: %v", err)
	}
	return nil
}

// evaluateCommand runs the offline evaluation over a labeled corpus. It reports
// metrics only and applies no release thresholds, so a poor score still exits
// 0: inventing a threshold would be a policy the library does not own.
func evaluateCommand(ctx context.Context, args []string, stdout io.Writer) error {
	var (
		corpusPath, split, out, configPath string
	)
	fs := flag.NewFlagSet("evaluate", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.StringVar(&corpusPath, "corpus", "", "path to the evaluation corpus JSON (required)")
	fs.StringVar(&split, "split", "all", "evaluation split: all, train, dev or test")
	fs.StringVar(&out, "out", "", "write the report to this file instead of stdout")
	fs.StringVar(&configPath, "config", "", "path to a full JSON configuration")
	if err := fs.Parse(args); err != nil {
		return fail(exitUsage, "%v", err)
	}
	if corpusPath == "" {
		return fail(exitUsage, "-corpus is required")
	}
	cfg := gridironintelligence.DefaultConfig()
	if configPath != "" {
		b, err := os.ReadFile(configPath) // #nosec G304 -- CLI flag, operator-supplied config path
		if err != nil {
			return fail(exitConfig, "config: %v", err)
		}
		if err := json.Unmarshal(b, &cfg); err != nil {
			return fail(exitConfig, "config: %v", err)
		}
	}
	cb, err := os.ReadFile(corpusPath) // #nosec G304 -- CLI flag, operator-supplied corpus path
	if err != nil {
		return fail(exitCorpus, "corpus: %v", err)
	}
	var corpus evalcorpus.Corpus
	if err := json.Unmarshal(cb, &corpus); err != nil {
		return fail(exitCorpus, "corpus: %v", err)
	}
	if err := evalcorpus.Validate(corpus, cfg); err != nil {
		return fail(exitCorpus, "corpus: %v", err)
	}
	res, err := pipeline.Run(pipeline.Options{Corpus: corpus, Config: cfg, Split: split, Ctx: ctx})
	if err != nil {
		return fail(exitInput, "evaluation: %v", err)
	}
	b, err := json.MarshalIndent(envelope{
		SchemaVersion:   SchemaVersion,
		Mode:            "evaluate",
		CLIVersion:      CLIVersion,
		ConfigVersion:   res.Engine.ConfigVersion(),
		Provenance:      res.Engine.Provenance(),
		TaxonomyVersion: taxonomy.Version,
		Result:          res.Report,
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding report: %w", err)
	}
	data := append(b, '\n')
	if out != "" {
		if err := os.WriteFile(out, data, 0o600); err != nil { // #nosec G304 -- CLI flag, operator-supplied output path
			return fail(exitOutput, "writing %s: %v", out, err)
		}
		return nil
	}
	if _, err := stdout.Write(data); err != nil {
		return fail(exitOutput, "writing stdout: %v", err)
	}
	return nil
}

func versionCommand(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	asJSON := fs.Bool("json", false, "emit the version document as JSON")
	if err := fs.Parse(args); err != nil {
		return fail(exitUsage, "%v", err)
	}
	cfg := gridironintelligence.DefaultConfig()
	e, err := gridironintelligence.New(cfg)
	if err != nil {
		return fail(exitConfig, "configuration: %v", err)
	}
	if !*asJSON {
		var out strings.Builder
		fmt.Fprintf(&out, "gridiron-intelligence %s\n", CLIVersion)
		fmt.Fprintf(&out, "json schema      %s\n", SchemaVersion)
		fmt.Fprintf(&out, "config version   %s\n", e.ConfigVersion())
		fmt.Fprintf(&out, "taxonomy         %s\n", taxonomy.Version)
		fmt.Fprintf(&out, "fingerprint      %s\n", gridironintelligence.FingerprintVersion())
		_, err := io.WriteString(stdout, out.String())
		return err
	}
	doc := struct {
		SchemaVersion      string                          `json:"schema_version"`
		CLIVersion         string                          `json:"cli_version"`
		TaxonomyVersion    string                          `json:"taxonomy_version"`
		FingerprintVersion string                          `json:"fingerprint_version"`
		ConfigVersion      string                          `json:"config_version"`
		Catalogue          gridironintelligence.Provenance `json:"catalogue_provenance"`
	}{
		SchemaVersion:      SchemaVersion,
		CLIVersion:         CLIVersion,
		TaxonomyVersion:    taxonomy.Version,
		FingerprintVersion: gridironintelligence.FingerprintVersion(),
		ConfigVersion:      e.ConfigVersion(),
	}
	cat, err := gridironintelligence.CatalogProvenance()
	if err != nil {
		return fmt.Errorf("catalogue provenance: %w", err)
	}
	doc.Catalogue = cat
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding version: %w", err)
	}
	_, err = stdout.Write(append(b, '\n'))
	return err
}

func usage(w io.Writer) error {
	_, err := io.WriteString(w, `gridiron-intelligence - deterministic football news event pipeline

Usage:
  gridiron-intelligence <command> [flags]

Commands:
  extract    Extract events from a batch of articles
  match      Compare exactly two articles pairwise
  cluster    Group a batch of articles into same-story clusters
  evaluate   Run the offline evaluation corpus and report metrics
  version    Print the CLI, taxonomy, fingerprint and configuration versions
  help       Show this message

Common flags:
  -input string        JSON array of articles, or an {"articles":[...]} envelope ("-" = stdin)
  -out string          write the result to a file instead of stdout
  -raw                 write the bare result instead of the versioned envelope
  -config string       path to a full JSON configuration
  -window-hours int    override the publication window in hours
  -text-threshold f    override the text similarity threshold (0-1)
  -max-articles int    override the maximum batch size
  -max-diagnostics n   override the maximum diagnostics per result

evaluate flags:
  -corpus string       path to the evaluation corpus JSON (required)
  -split string        all, train, dev or test (default all)

version flags:
  -json                emit the version document as JSON

Exit codes:
  0 success            1 usage              2 input
  3 config             4 corpus             5 output

Examples:
  gridiron-intelligence extract < testdata/dolphins-ir.json
  gridiron-intelligence extract -input testdata/batch.json -raw
  gridiron-intelligence match -input testdata/dolphins-ir.json
  gridiron-intelligence cluster -input testdata/batch.json -out clusters.json
  gridiron-intelligence evaluate -corpus testdata/corpus/corpus.json -split dev
  gridiron-intelligence version -json
`)
	return err
}
