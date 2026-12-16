// Command girelease is the maintainer release CLI (ticket #39). It packages
// staged build output into a published distribution directory, verifies that
// directory against the release contract, extracts release notes from the
// changelog and pre-flights a version before a tag is cut.
//
// The command is maintainer tooling, not part of the product: it never
// publishes anything, never talks to the network and never creates a git tag.
// Cutting a release stays a human decision — girelease only makes the
// artifacts and the checks behind them reproducible.
//
// stdout carries data, stderr carries diagnostics. A successful run writes one
// JSON document to stdout (or nothing at all for the human-facing commands);
// a failing run writes nothing to stdout and one JSON error document to
// stderr. Exit codes:
//
//	0  success
//	1  usage: bad command, flag or argument count
//	2  version: the version or tag is not a valid semantic version
//	3  stage: staged build output is missing or incomplete
//	4  dist: the distribution directory does not satisfy the contract
//	5  changelog: the changelog has no section for the version
//	6  output: writing the result failed
//	7  gate: the committed evaluation report does not meet the release thresholds
//
// Usage:
//
//	girelease package -version v1.2.3 -stage stage -dist dist
//	girelease verify  -version v1.2.3 -dist dist
//	girelease check   -version v1.2.3 -stage stage -changelog CHANGELOG.md
//	girelease gate    [-baseline testdata/eval/baseline.json]
//	girelease notes   -version v1.2.3 -changelog CHANGELOG.md
//	girelease version [-json]
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"sort"
	"strings"

	gridironintelligence "github.com/javiyt/gridiron-intelligence"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
	"github.com/javiyt/gridiron-intelligence/internal/matching"
	"github.com/javiyt/gridiron-intelligence/internal/release"
	"github.com/javiyt/gridiron-intelligence/internal/taxonomy"
)

// Exit codes, mirroring the classification cmd/gridiron-intelligence uses so
// both CLIs fail the same way.
const (
	exitUsage     = 1
	exitVersion   = 2
	exitStage     = 3
	exitDist      = 4
	exitChangelog = 5
	exitOutput    = 6
	exitGate      = 7
)

// schemaVersion is the version of this command's own JSON documents. It is
// separate from the manifest schema because the two can evolve independently.
const schemaVersion = release.SchemaVersion

// modulePath is the Go module path a consumer fetches by tag. It is a constant
// rather than a go.mod read so the command stays deterministic and offline;
// release39_test.go asserts it still matches the module line in go.mod.
const modulePath = "github.com/javiyt/gridiron-intelligence"

// contracts returns the versions the shipped binaries are built against. They
// come from the same packages the engine reads, so the manifest cannot drift
// from what the binaries actually implement.
func contracts() release.Contracts {
	return release.Contracts{
		ConfigVersion:      gridironintelligence.SupportedConfigVersion,
		TaxonomyVersion:    taxonomy.Version,
		FingerprintVersion: matching.FingerprintVersion,
		CorpusVersion:      evalcorpus.CorpusVersion,
		SchemaVersion:      release.ContractSchemaVersion,
	}
}

// failure carries an exit code alongside a message, so every error path maps to
// exactly one class without the caller guessing from the text.
type failure struct {
	code int
	err  error
}

// Error never dereferences a nil inner error: a wrapper built around nil would
// otherwise panic on the way to reporting a failure.
func (f *failure) Error() string {
	if f.err == nil {
		return "release: unknown failure"
	}
	return f.err.Error()
}
func (f *failure) Unwrap() error { return f.err }

// fail builds a failure from a sentinel and a formatted detail.
func fail(code int, sentinel error, format string, args ...any) error {
	return &failure{code: code, err: fmt.Errorf("%w: %s", sentinel, fmt.Sprintf(format, args...))}
}

// wrapf classifies an error that already carries its own context, adding only
// the exit class. The message is left untouched so it is never duplicated.
func wrapf(code int, err error) error { return &failure{code: code, err: err} }

// exitCode maps an error to its exit class. An unrecognised error is an output
// failure, never a silent usage error: a bug must not look like bad input.
func exitCode(err error) int {
	var f *failure
	if errors.As(err, &f) {
		return f.code
	}
	switch {
	case errors.Is(err, release.ErrInvalidVersion):
		return exitVersion
	case errors.Is(err, release.ErrMissingArtifact), errors.Is(err, release.ErrUnexpectedFile):
		return exitStage
	case errors.Is(err, release.ErrChecksumMismatch), errors.Is(err, release.ErrUnsupportedSchema),
		errors.Is(err, release.ErrDuplicateArtifact), errors.Is(err, release.ErrUnknownPlatform):
		return exitDist
	case errors.Is(err, release.ErrVersionNotReleased):
		return exitChangelog
	case errors.Is(err, release.ErrGateNotMet):
		return exitGate
	}
	return exitOutput
}

// errorDocument is the machine-readable failure record written to stderr.
type errorDocument struct {
	SchemaVersion string `json:"schema_version"`
	OK            bool   `json:"ok"`
	ExitCode      int    `json:"exit_code"`
	Error         string `json:"error"`
}

// writeError writes the failure document to w. A stderr write cannot be
// reported anywhere else, so its own errors are discarded.
func writeError(w io.Writer, err error) {
	code := exitCode(err)
	b, merr := json.Marshal(errorDocument{
		SchemaVersion: schemaVersion,
		OK:            false,
		ExitCode:      code,
		Error:         err.Error(),
	})
	if merr != nil {
		_, _ = fmt.Fprintf(w, "girelease: %v\n", err)
		return
	}
	_, _ = fmt.Fprintf(w, "%s\n", b)
}

func main() {
	code := run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	if code != 0 {
		os.Exit(code)
	}
}

// commands lists the supported subcommands, in the order usage prints them.
var commands = []string{"package", "verify", "check", "gate", "notes", "version", "help"}

// run is the testable entry point: it takes its arguments and its streams and
// returns the exit code instead of calling os.Exit.
func run(_ context.Context, args []string, _ io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		writeError(stderr, fail(exitUsage, errors.New("no command"),
			"expected one of %s; run 'girelease help'", strings.Join(commands, ", ")))
		return exitUsage
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "package":
		return dispatch(packageCommand, rest, stdout, stderr)
	case "verify":
		return dispatch(verifyCommand, rest, stdout, stderr)
	case "check":
		return dispatch(checkCommand, rest, stdout, stderr)
	case "gate":
		return dispatch(gateCommand, rest, stdout, stderr)
	case "notes":
		return dispatch(notesCommand, rest, stdout, stderr)
	case "version":
		return dispatch(versionCommand, rest, stdout, stderr)
	case "help":
		if err := usage(stdout); err != nil {
			writeError(stderr, wrapf(exitOutput, err))
			return exitOutput
		}
		return 0
	default:
		writeError(stderr, fail(exitUsage, errors.New("unknown command"),
			"unknown command %q; expected one of %s", cmd, strings.Join(commands, ", ")))
		return exitUsage
	}
}

func dispatch(fn func([]string, io.Writer) error, args []string, stdout, stderr io.Writer) int {
	if err := fn(args, stdout); err != nil {
		writeError(stderr, err)
		return exitCode(err)
	}
	return 0
}

// packageCommand turns staged build output into a distribution directory.
func packageCommand(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("package", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	version := fs.String("version", "", "release version or tag, for example v1.2.3 (required)")
	stage := fs.String("stage", release.StagedDir, "directory holding one sub-directory per platform label")
	dist := fs.String("dist", "dist", "directory to write the distribution into")
	module := fs.String("module", modulePath, "Go module path consumers fetch by tag")
	asJSON := fs.Bool("json", false, "print the manifest instead of a summary")
	if err := fs.Parse(args); err != nil {
		return wrapf(exitUsage, err)
	}
	if *version == "" {
		return fail(exitUsage, errors.New("-version is required"), "girelease package -version v1.2.3 -stage stage -dist dist")
	}
	if extra := fs.Args(); len(extra) > 0 {
		return fail(exitUsage, errors.New("unexpected argument"), "girelease package takes no positional arguments, got %q", extra[0])
	}
	v, err := release.ParseVersion(*version)
	if err != nil {
		return wrapf(exitVersion, err)
	}
	// Read the previous manifest first: packaging overwrites the distribution,
	// and comparing against it is what proves the build is reproducible.
	previous := priorDigests(*dist)
	m, err := release.Package(*stage, *dist, v, contracts(), *module, goVersion())
	if err != nil {
		return exitMapped(err)
	}
	if err := release.Verify(*dist, m); err != nil {
		return exitMapped(err)
	}
	if *asJSON {
		return emit(stdout, m)
	}
	matched := 0
	for _, a := range m.Artifacts {
		if previous[a.File] == a.SHA256 {
			matched++
		}
	}
	if err := summary(stdout, m, matched, len(m.Artifacts), len(previous) > 0); err != nil {
		return wrapf(exitOutput, err)
	}
	return nil
}

// priorDigests reads the digests recorded in an existing manifest, so a
// re-package can report whether it produced the same bytes. A missing or
// unreadable manifest yields nothing, which the caller reports as a first build.
func priorDigests(dir string) map[string]string {
	m, err := release.ReadManifest(dir)
	if err != nil {
		return nil
	}
	out := make(map[string]string, len(m.Artifacts))
	for _, a := range m.Artifacts {
		out[a.File] = a.SHA256
	}
	return out
}

// verifyCommand checks a distribution directory against the contract.
func verifyCommand(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	version := fs.String("version", "", "release version or tag (required)")
	dist := fs.String("dist", "dist", "directory to verify")
	if err := fs.Parse(args); err != nil {
		return wrapf(exitUsage, err)
	}
	if *version == "" {
		return fail(exitUsage, errors.New("-version is required"), "girelease verify -version v1.2.3 -dist dist")
	}
	if extra := fs.Args(); len(extra) > 0 {
		return fail(exitUsage, errors.New("unexpected argument"), "girelease verify takes no positional arguments, got %q", extra[0])
	}
	v, err := release.ParseVersion(*version)
	if err != nil {
		return wrapf(exitVersion, err)
	}
	m, err := release.ReadManifest(*dist)
	if err != nil {
		return exitMapped(err)
	}
	if m.Version != v.String() {
		return fail(exitDist, release.ErrChecksumMismatch,
			"manifest is for version %q, but -version says %q", m.Version, v.String())
	}
	if err := release.Verify(*dist, m); err != nil {
		return exitMapped(err)
	}
	_, err = fmt.Fprintf(stdout, "OK %s: %d artifacts verified against %s\n", m.Tag, len(m.Artifacts), release.ManifestName)
	return err
}

// checkCommand pre-flights a version before a tag is cut: the version must be
// valid, every platform must be staged and the changelog must already carry a
// section for it. It writes nothing.
func checkCommand(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	version := fs.String("version", "", "release version or tag (required)")
	stage := fs.String("stage", release.StagedDir, "directory holding one sub-directory per platform label")
	changelog := fs.String("changelog", "CHANGELOG.md", "changelog to read the release notes from")
	if err := fs.Parse(args); err != nil {
		return wrapf(exitUsage, err)
	}
	if *version == "" {
		return fail(exitUsage, errors.New("-version is required"), "girelease check -version v1.2.3 -stage stage -changelog CHANGELOG.md")
	}
	if extra := fs.Args(); len(extra) > 0 {
		return fail(exitUsage, errors.New("unexpected argument"), "girelease check takes no positional arguments, got %q", extra[0])
	}
	v, err := release.ParseVersion(*version)
	if err != nil {
		return wrapf(exitVersion, err)
	}
	// Packaging into a throwaway directory proves the stage is complete without
	// leaving a half-built release behind.
	tmp, err := os.MkdirTemp("", "girelease-check")
	if err != nil {
		return wrapf(exitOutput, err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	if _, err := release.Package(*stage, tmp, v, contracts(), modulePath, goVersion()); err != nil {
		return exitMapped(err)
	}
	b, err := os.ReadFile(*changelog) // #nosec G304 -- maintainer-supplied changelog path
	if err != nil {
		return wrapf(exitChangelog, err)
	}
	if _, err := release.Notes(b, v); err != nil {
		return exitMapped(err)
	}
	_, err = fmt.Fprintf(stdout, "OK %s: every platform is staged and %s has a section for it\n", v.Tag(), *changelog)
	return err
}

// gateCommand runs the release evaluation gate: it reads the committed
// evaluation report and checks it against the documented thresholds. It is the
// evidence step before a tag, and it never writes anything.
//
// Unlike the other subcommands, the gate writes its report to stdout whether it
// passes or fails, because the violations are the result a maintainer came to
// read. The exit code and the machine-readable document on stderr still carry
// the verdict, so a script can rely on either.
func gateCommand(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("gate", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	baseline := fs.String("baseline", release.BaselineName, "committed evaluation report to gate on")
	asJSON := fs.Bool("json", false, "emit the gate result as JSON")
	if err := fs.Parse(args); err != nil {
		return wrapf(exitUsage, err)
	}
	if extra := fs.Args(); len(extra) > 0 {
		return fail(exitUsage, errors.New("unexpected argument"), "girelease gate takes no positional arguments, got %q", extra[0])
	}
	result, err := release.CheckBaseline(*baseline)
	if err != nil {
		return exitMapped(err)
	}
	if *asJSON {
		if err := emit(stdout, result); err != nil {
			return err
		}
	} else if _, err := io.WriteString(stdout, result.String()); err != nil {
		return wrapf(exitOutput, err)
	}
	if !result.Passed() {
		return fail(exitGate, release.ErrGateNotMet, "%d of %d thresholds are not met", len(result.Violations), result.Checked)
	}
	return nil
}

// notesCommand prints the changelog section for a version.
func notesCommand(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("notes", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	version := fs.String("version", "", "release version or tag (required)")
	changelog := fs.String("changelog", "CHANGELOG.md", "changelog to read the release notes from")
	if err := fs.Parse(args); err != nil {
		return wrapf(exitUsage, err)
	}
	if *version == "" {
		return fail(exitUsage, errors.New("-version is required"), "girelease notes -version v1.2.3 -changelog CHANGELOG.md")
	}
	if extra := fs.Args(); len(extra) > 0 {
		return fail(exitUsage, errors.New("unexpected argument"), "girelease notes takes no positional arguments, got %q", extra[0])
	}
	v, err := release.ParseVersion(*version)
	if err != nil {
		return wrapf(exitVersion, err)
	}
	b, err := os.ReadFile(*changelog) // #nosec G304 -- maintainer-supplied changelog path
	if err != nil {
		return wrapf(exitChangelog, err)
	}
	notes, err := release.Notes(b, v)
	if err != nil {
		return exitMapped(err)
	}
	_, err = io.WriteString(stdout, notes)
	return err
}

// versionDocument is the version command's output.
type versionDocument struct {
	SchemaVersion string                                `json:"schema_version"`
	CLIVersion    string                                `json:"cli_version"`
	Manifest      string                                `json:"manifest_schema_version"`
	Contracts     release.Contracts                     `json:"contracts"`
	Platforms     []release.Platform                    `json:"platforms"`
	Library       gridironintelligence.ConfigProvenance `json:"library"`
}

func versionCommand(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	asJSON := fs.Bool("json", false, "emit the version document as JSON")
	if err := fs.Parse(args); err != nil {
		return wrapf(exitUsage, err)
	}
	if extra := fs.Args(); len(extra) > 0 {
		return fail(exitUsage, errors.New("unexpected argument"), "girelease version takes no positional arguments, got %q", extra[0])
	}
	doc := versionDocument{
		SchemaVersion: schemaVersion,
		CLIVersion:    schemaVersion,
		Manifest:      release.SchemaVersion,
		Contracts:     contracts(),
		Platforms:     release.Platforms(),
	}
	e, err := gridironintelligence.New(gridironintelligence.DefaultConfig())
	if err != nil {
		return wrapf(exitDist, err)
	}
	doc.Library = e.Provenance()
	if !*asJSON {
		var out strings.Builder
		fmt.Fprintf(&out, "girelease %s\n", schemaVersion)
		fmt.Fprintf(&out, "manifest schema  %s\n", release.SchemaVersion)
		fmt.Fprintf(&out, "config version   %s\n", doc.Contracts.ConfigVersion)
		fmt.Fprintf(&out, "taxonomy         %s\n", doc.Contracts.TaxonomyVersion)
		fmt.Fprintf(&out, "fingerprint      %s\n", doc.Contracts.FingerprintVersion)
		fmt.Fprintf(&out, "corpus           %s\n", doc.Contracts.CorpusVersion)
		fmt.Fprintf(&out, "catalogue schema %s\n", doc.Contracts.SchemaVersion)
		labels := make([]string, 0, len(doc.Platforms))
		for _, p := range doc.Platforms {
			labels = append(labels, p.Label)
		}
		sort.Strings(labels)
		fmt.Fprintf(&out, "platforms        %s\n", strings.Join(labels, " "))
		_, err := io.WriteString(stdout, out.String())
		return err
	}
	return emit(stdout, doc)
}

// goVersion reports the toolchain the binaries were built with.
func goVersion() string { return runtime.Version() }

// exitMapped classifies an error from the release package. It delegates to
// exitCode so there is exactly one table mapping a sentinel to an exit class.
func exitMapped(err error) error {
	if err == nil {
		return nil
	}
	return &failure{code: exitCode(err), err: err}
}

// emit writes one JSON document.
func emit(w io.Writer, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return wrapf(exitOutput, err)
	}
	if _, err := w.Write(append(b, '\n')); err != nil {
		return wrapf(exitOutput, err)
	}
	return nil
}

// summary prints the human-facing packaging summary. The reproducibility line
// is only printed when the distribution directory already held a manifest, so
// a first build says nothing about it and a re-build states whether the bytes
// matched.
func summary(w io.Writer, m release.Manifest, matched, total int, known bool) error {
	var out strings.Builder
	fmt.Fprintf(&out, "packaged %s (%d artifacts)\n", m.Tag, len(m.Artifacts))
	for _, a := range m.Artifacts {
		fmt.Fprintf(&out, "  %-48s %s  %d bytes\n", a.File, a.SHA256, a.Size)
	}
	fmt.Fprintf(&out, "checksums  %s + one %s per bundle\n", release.SumsName, release.SumsSuffix)
	fmt.Fprintf(&out, "manifest   %s\n", release.ManifestName)
	if known {
		if matched == total {
			fmt.Fprintf(&out, "reproduced %d/%d bundles match the previous build\n", matched, total)
		} else {
			fmt.Fprintf(&out, "WARNING      only %d/%d bundles match the previous build; the build is not reproducible\n", matched, total)
		}
	}
	_, err := io.WriteString(w, out.String())
	return err
}

func usage(w io.Writer) error {
	_, err := io.WriteString(w, `girelease - maintainer release tooling

Usage:
  girelease <command> [flags]

Commands:
  package   Package staged build output into a distribution directory
  verify    Verify a distribution directory against the release contract
  check     Pre-flight a version before a tag is cut (writes nothing)
  gate      Check the committed evaluation report against the release thresholds
  notes     Print the changelog section for a version
  version   Print the contract versions and the supported build matrix
  help      Show this usage

Flags:
  -version vX.Y.Z   release version or tag (required for every command but gate, version and help)
  -stage DIR        staged build output, one sub-directory per platform label (default "stage")
  -dist DIR         distribution directory (default "dist")
  -baseline FILE    evaluation report the gate reads (default "testdata/eval/baseline.json")
  -changelog FILE   changelog to read release notes from (default "CHANGELOG.md")
  -module PATH      Go module path consumers fetch by tag
  -json             emit JSON instead of a human summary

Exit codes:
  0  success
  1  usage
  2  version (not a valid semantic version)
  3  stage (staged build output missing or incomplete)
  4  dist (distribution does not satisfy the contract)
  5  changelog (no section for the version)
  6  output (writing the result failed)
  7  gate (the evaluation report does not meet the release thresholds)

Examples:
  # Stage the four platform builds, then package and verify them.
  girelease check   -version v1.2.3 -stage stage -changelog CHANGELOG.md
  girelease package -version v1.2.3 -stage stage -dist dist
  girelease verify  -version v1.2.3 -dist dist

  # Evaluation gate: the committed report must meet every threshold.
  girelease gate

  # Release notes for the tag you are about to cut.
  girelease notes -version v1.2.3 -changelog CHANGELOG.md

The command never publishes anything, never touches the network and never
creates a git tag. Cutting a release is a human decision; see RELEASE.md.
`)
	return err
}
