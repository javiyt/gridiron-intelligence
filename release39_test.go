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

	"github.com/javiyt/gridiron-intelligence/internal/release"
)

// The maintainer release tooling (cmd/girelease) is a documented entry point
// with its own exit-code contract, so it is verified the way a maintainer
// invokes it: as a built binary, on a temporary working tree, with no network
// access at any point.
//
// The binary is built per invocation rather than in TestMain, for two reasons:
// cli38_test.go already owns TestMain for this package, and a process-level
// build cache would have to live in a temporary directory that some test would
// eventually delete. The build cache makes each build cheap.

// t39Result is one invocation of the tool.
type t39Result struct {
	code   int
	stdout string
	stderr string
}

// t39Run builds cmd/girelease and invokes it in dir with args.
func t39Run(t *testing.T, dir string, args ...string) t39Result {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "girelease")
	build := exec.Command("go", "build", "-o", bin, "./cmd/girelease")
	build.Dir = repo39Root(t)
	var buildErr bytes.Buffer
	build.Stderr = &buildErr
	if err := build.Run(); err != nil {
		t.Fatalf("building cmd/girelease: %v\n%s", err, buildErr.String())
	}

	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	code := 0
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("running girelease %v: %v", args, err)
		}
		code = exitErr.ExitCode()
	}
	return t39Result{code: code, stdout: out.String(), stderr: errOut.String()}
}

// t39Stage builds a complete stage directory under dir: one sub-directory per
// supported platform, each holding a recognisable executable and a license.
func t39Stage(t *testing.T, dir string) string {
	t.Helper()
	for _, p := range release.Platforms() {
		t39StagePlatform(t, dir, p.Label)
	}
	return dir
}

// t39StagePlatform stages one platform under dir.
func t39StagePlatform(t *testing.T, dir, label string) {
	t.Helper()
	d := filepath.Join(dir, label)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatalf("creating %s: %v", d, err)
	}
	if err := os.WriteFile(filepath.Join(d, release.BinaryName), []byte("test binary for "+label), 0o755); err != nil {
		t.Fatalf("writing the binary: %v", err)
	}
	if err := os.WriteFile(filepath.Join(d, "LICENSE"), []byte("MIT\n"), 0o644); err != nil {
		t.Fatalf("writing the license: %v", err)
	}
}

// t39Changelog writes a changelog carrying a section for the version under test,
// which is what the release process requires before a tag exists.
func t39Changelog(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "CHANGELOG.md")
	body := "# Changelog\n\n" + release.Unreleased + "\n\n### Added\n\n- pending work\n\n" +
		"## [1.4.2] - 2026-12-15\n\n### Added\n\n- the release contract\n\n" +
		"### Fixed\n\n- a matching bug\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("writing the changelog: %v", err)
	}
	return path
}

// repo39Root returns the repository root, which is the working directory for
// this package.
func repo39Root(t *testing.T) string {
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

// ---------------------------------------------------------------------------
// The exit-code contract
// ---------------------------------------------------------------------------

func TestT39GireleaseExitCodesIdentifyTheFailureClass(t *testing.T) {
	// One case per documented exit code. The code is the machine-readable part
	// of the contract, so a change to it breaks scripts that branch on it.
	cases := []struct {
		name   string
		setup  func(t *testing.T, dir string)
		args   func(dir string) []string
		want   int
		detail string
	}{
		// Exit 1: the invocation itself is wrong.
		{name: "no command", args: func(string) []string { return nil }, want: 1},
		{name: "unknown command", args: func(string) []string { return []string{"frobnicate"} }, want: 1},
		{name: "extra arguments", args: func(string) []string { return []string{"version", "extra"} }, want: 1},
		{name: "missing required flag", args: func(string) []string { return []string{"package"} }, want: 1},
		// Exit 2: the version does not parse as a semantic version.
		{name: "unparsable version", args: func(string) []string { return []string{"package", "-version", "1.4"} }, want: 2},
		{name: "bare tag prefix", args: func(string) []string { return []string{"notes", "-version", "v1", "-changelog", "CHANGELOG.md"} }, want: 2},
		// Exit 3: something staged or published is missing.
		{name: "unreadable stage", args: func(dir string) []string {
			return []string{"package", "-version", "v1.4.2", "-stage", filepath.Join(dir, "absent")}
		}, want: 3},
		{name: "incomplete stage", setup: func(t *testing.T, dir string) {
			// Three of the four supported platforms.
			for _, p := range release.Platforms()[:3] {
				t39StagePlatform(t, filepath.Join(dir, "partial"), p.Label)
			}
		}, args: func(dir string) []string {
			return []string{"package", "-version", "v1.4.2", "-stage", filepath.Join(dir, "partial")}
		}, want: 3},
		{name: "missing manifest", args: func(dir string) []string {
			return []string{"verify", "-version", "v1.4.2", "-dist", dir}
		}, want: 3},
		// Exit 4: something published does not satisfy the contract.
		{name: "tampered bundle", setup: func(t *testing.T, dir string) {
			t39Stage(t, filepath.Join(dir, "stage"))
			if got := t39Run(t, dir, "package", "-version", "v1.4.2",
				"-stage", filepath.Join(dir, "stage"), "-dist", filepath.Join(dir, "broken")); got.code != 0 {
				t.Fatalf("packaging the fixture: %s", got.stderr)
			}
			target := filepath.Join(dir, "broken", release.Bundle("1.4.2")[0])
			f, err := os.OpenFile(target, os.O_APPEND|os.O_WRONLY, 0o644)
			if err != nil {
				t.Fatalf("opening the bundle: %v", err)
			}
			if _, err := f.WriteString("tampered"); err != nil {
				t.Fatalf("tampering: %v", err)
			}
			if err := f.Close(); err != nil {
				t.Fatalf("closing: %v", err)
			}
		}, args: func(dir string) []string {
			return []string{"verify", "-version", "v1.4.2", "-dist", filepath.Join(dir, "broken")}
		}, want: 4},
		// Exit 5: the changelog does not cover the version.
		{name: "unreadable changelog", args: func(dir string) []string {
			return []string{"notes", "-version", "v1.4.2", "-changelog", filepath.Join(dir, "absent.md")}
		}, want: 5},
		{name: "unreleased version", args: func(dir string) []string {
			return []string{"notes", "-version", "9.9.9", "-changelog", filepath.Join(dir, "CHANGELOG.md")}
		}, want: 5, detail: "9.9.9"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			t39Changelog(t, dir)
			if c.setup != nil {
				c.setup(t, dir)
			}
			got := t39Run(t, dir, c.args(dir)...)
			if got.code != c.want {
				t.Errorf("girelease %v exited %d, want %d\nstderr: %s", c.args(dir), got.code, c.want, got.stderr)
			}
			// Every failure is one machine-readable document on stderr and
			// nothing on stdout, so a script can never parse a partial result.
			if got.stdout != "" {
				t.Errorf("girelease %v wrote %q to stdout, want nothing", c.args(dir), got.stdout)
			}
			var doc struct {
				SchemaVersion string         `json:"schema_version"`
				OK            *bool          `json:"ok"`
				ExitCode      int            `json:"exit_code"`
				Error         string         `json:"error"`
				Extra         map[string]any `json:"-"`
			}
			dec := json.NewDecoder(strings.NewReader(got.stderr))
			if err := dec.Decode(&doc); err != nil {
				t.Fatalf("stderr is not one JSON document (%q): %v", got.stderr, err)
			}
			if dec.More() {
				t.Errorf("stderr holds more than one JSON document: %q", got.stderr)
			}
			if doc.OK == nil || *doc.OK {
				t.Errorf("the failure document does not say ok=false: %q", got.stderr)
			}
			if doc.ExitCode != c.want {
				t.Errorf("the document reports exit_code %d, want %d", doc.ExitCode, c.want)
			}
			if doc.SchemaVersion != release.SchemaVersion {
				t.Errorf("the document schema_version is %q, want %q", doc.SchemaVersion, release.SchemaVersion)
			}
			if doc.Error == "" {
				t.Error("the failure document carries no error message")
			}
			if c.detail != "" && !strings.Contains(doc.Error, c.detail) {
				t.Errorf("the error %q does not mention %q", doc.Error, c.detail)
			}
		})
	}
}

func TestT39GireleaseNeverWritesToStdoutOnFailure(t *testing.T) {
	// A half-written document on stdout would be indistinguishable from a
	// successful one to a consumer reading the stream.
	dir := t.TempDir()
	t39Stage(t, filepath.Join(dir, "stage"))
	t39Changelog(t, dir)
	// An incomplete stage alongside the complete one.
	if err := os.MkdirAll(filepath.Join(dir, "halfway", "linux-amd64"), 0o755); err != nil {
		t.Fatalf("creating: %v", err)
	}
	t39StagePlatform(t, filepath.Join(dir, "halfway"), "linux-amd64")

	for _, args := range [][]string{
		{"package", "-version", "1.4", "-stage", filepath.Join(dir, "stage")},
		{"check", "-version", "v1.4.2", "-stage", filepath.Join(dir, "stage"), "-changelog", filepath.Join(dir, "absent.md")},
		{"check", "-version", "v1.4.2", "-stage", filepath.Join(dir, "halfway"), "-changelog", filepath.Join(dir, "CHANGELOG.md")},
		{"notes", "-version", "v9.9.9", "-changelog", filepath.Join(dir, "CHANGELOG.md")},
		{"verify", "-version", "v1.4.2", "-dist", filepath.Join(dir, "absent")},
	} {
		got := t39Run(t, dir, args...)
		if got.code == 0 {
			t.Fatalf("girelease %v unexpectedly succeeded", args)
		}
		if got.stdout != "" {
			t.Errorf("girelease %v wrote to stdout on failure: %q", args, got.stdout)
		}
	}
}

// ---------------------------------------------------------------------------
// The commands a maintainer actually runs
// ---------------------------------------------------------------------------

func TestT39GireleaseCheckAndPackageProduceAVerifiableDistribution(t *testing.T) {
	dir := t.TempDir()
	t39Stage(t, filepath.Join(dir, "stage"))
	t39Changelog(t, dir)

	// check writes nothing: it proves the release is cuttable.
	check := t39Run(t, dir, "check", "-version", "v1.4.2", "-stage", filepath.Join(dir, "stage"),
		"-changelog", filepath.Join(dir, "CHANGELOG.md"))
	if check.code != 0 {
		t.Fatalf("check failed: %s", check.stderr)
	}
	if !strings.Contains(check.stdout, "OK v1.4.2") {
		t.Errorf("check output does not report a pass for the version:\n%s", check.stdout)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("reading the working directory: %v", err)
	}
	for _, e := range entries {
		if e.Name() != "stage" && e.Name() != "CHANGELOG.md" {
			t.Errorf("check left %s behind", e.Name())
		}
	}

	pkg := t39Run(t, dir, "package", "-version", "v1.4.2", "-stage", filepath.Join(dir, "stage"),
		"-dist", filepath.Join(dir, "dist"))
	if pkg.code != 0 {
		t.Fatalf("package failed: %s", pkg.stderr)
	}
	for _, name := range append(release.Bundle("1.4.2"), release.ManifestName, release.SumsName) {
		if _, err := os.Stat(filepath.Join(dir, "dist", name)); err != nil {
			t.Errorf("the distribution is missing %s", name)
		}
	}
	if !strings.Contains(pkg.stdout, "packaged v1.4.2") {
		t.Errorf("package output does not name the version:\n%s", pkg.stdout)
	}

	// The distribution verifies offline, and the verification is stated.
	ver := t39Run(t, dir, "verify", "-version", "v1.4.2", "-dist", filepath.Join(dir, "dist"))
	if ver.code != 0 {
		t.Fatalf("verify failed: %s", ver.stderr)
	}
	if !strings.Contains(ver.stdout, "OK v1.4.2") || !strings.Contains(ver.stdout, "artifacts verified") {
		t.Errorf("verify output does not say what was verified:\n%s", ver.stdout)
	}

	// Packaging the same stage twice into the same directory yields identical
	// bytes, which is what makes a published digest meaningful. The second run
	// compares against the manifest the first one left behind.
	again := t39Run(t, dir, "package", "-version", "v1.4.2", "-stage", filepath.Join(dir, "stage"),
		"-dist", filepath.Join(dir, "dist"))
	if again.code != 0 {
		t.Fatalf("repackaging failed: %s", again.stderr)
	}
	// Repackaging over the same stage must state that the bytes matched. This
	// is the invariant that makes a published digest worth checking.
	if !strings.Contains(again.stdout, "reproduced 4/4 bundles match") {
		t.Errorf("repackaging the same stage did not report reproducibility:\n%s", again.stdout)
	}
	// And when the input changes, the tool says so rather than pretending.
	changed := filepath.Join(dir, "stage", "linux-amd64", release.BinaryName)
	if err := os.WriteFile(changed, []byte("a different build"), 0o755); err != nil {
		t.Fatalf("changing the staged binary: %v", err)
	}
	drift := t39Run(t, dir, "package", "-version", "v1.4.2", "-stage", filepath.Join(dir, "stage"),
		"-dist", filepath.Join(dir, "dist"))
	if drift.code != 0 {
		t.Fatalf("repackaging a changed stage failed: %s", drift.stderr)
	}
	if !strings.Contains(drift.stdout, "WARNING") || !strings.Contains(drift.stdout, "3/4") {
		t.Errorf("a changed stage was not reported as non-reproducible:\n%s", drift.stdout)
	}

	// The notes are the changelog section for that version, verbatim.
	notes := t39Run(t, dir, "notes", "-version", "v1.4.2", "-changelog", filepath.Join(dir, "CHANGELOG.md"))
	if notes.code != 0 {
		t.Fatalf("notes failed: %s", notes.stderr)
	}
	if !strings.Contains(notes.stdout, "the release contract") || !strings.Contains(notes.stdout, "a matching bug") {
		t.Errorf("the notes are not the changelog section:\n%s", notes.stdout)
	}
	if strings.Contains(notes.stdout, "pending work") {
		t.Errorf("the notes include unreleased work:\n%s", notes.stdout)
	}

	// The manifest records the versions the binaries were built against, taken
	// from the packages themselves rather than from a hand-maintained list.
	raw, err := os.ReadFile(filepath.Join(dir, "dist", release.ManifestName))
	if err != nil {
		t.Fatalf("reading the manifest: %v", err)
	}
	var m release.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("decoding the manifest: %v", err)
	}
	if m.Version != "1.4.2" || m.Tag != "v1.4.2" {
		t.Errorf("manifest version/tag = %q/%q", m.Version, m.Tag)
	}
	if m.Module != "github.com/javiyt/gridiron-intelligence" {
		t.Errorf("manifest module = %q", m.Module)
	}
	if m.Contracts.ConfigVersion != SupportedConfigVersion {
		t.Errorf("manifest config contract = %q, want %q", m.Contracts.ConfigVersion, SupportedConfigVersion)
	}
	if len(m.Artifacts) != len(release.Platforms()) {
		t.Errorf("manifest holds %d artifacts, want one per supported platform", len(m.Artifacts))
	}
}

func TestT39GireleaseCheckRefusesAVersionTheChangelogDoesNotCover(t *testing.T) {
	// A release with no notes must not be cuttable, which is the rule the
	// release process enforces and the check the workflow runs.
	dir := t.TempDir()
	t39Stage(t, filepath.Join(dir, "stage"))
	t39Changelog(t, dir)

	got := t39Run(t, dir, "check", "-version", "v1.5.0", "-stage", filepath.Join(dir, "stage"),
		"-changelog", filepath.Join(dir, "CHANGELOG.md"))
	if got.code != 5 {
		t.Errorf("check on an undocumented version exited %d, want 5\nstderr: %s", got.code, got.stderr)
	}
	if !strings.Contains(got.stderr, "1.5.0") {
		t.Errorf("the failure does not name the version: %s", got.stderr)
	}
}

func TestT39GireleaseVersionReportsTheContractsTheBinariesImplement(t *testing.T) {
	got := t39Run(t, t.TempDir(), "version")
	if got.code != 0 {
		t.Fatalf("version failed: %s", got.stderr)
	}
	for _, want := range []string{
		"girelease " + release.SchemaVersion,
		"config version   " + SupportedConfigVersion,
		"catalogue schema " + release.ContractSchemaVersion,
		"platforms        ",
	} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("version output does not contain %q:\n%s", want, got.stdout)
		}
	}
	// Every supported platform is listed, so a maintainer can see the matrix
	// without reading the source.
	for _, p := range release.Platforms() {
		if !strings.Contains(got.stdout, p.Label) {
			t.Errorf("version output does not list the %s target", p.Label)
		}
	}

	// The machine-readable form carries the same contracts, and describes the
	// embedded catalogue the binaries ship.
	js := t39Run(t, t.TempDir(), "version", "-json")
	if js.code != 0 {
		t.Fatalf("version -json failed: %s", js.stderr)
	}
	var doc struct {
		SchemaVersion  string `json:"schema_version"`
		ManifestSchema string `json:"manifest_schema_version"`
		CLIVersion     string `json:"cli_version"`
		Contracts      struct {
			ConfigVersion      string `json:"config_version"`
			TaxonomyVersion    string `json:"taxonomy_version"`
			FingerprintVersion string `json:"fingerprint_version"`
			CorpusVersion      string `json:"corpus_version"`
			CatalogueSchema    string `json:"catalogue_schema_version"`
		} `json:"contracts"`
		Platforms []struct {
			Label      string `json:"label"`
			GOOS       string `json:"goos"`
			GOARCH     string `json:"goarch"`
			Runner     string `json:"runner"`
			CGOEnabled bool   `json:"cgo_enabled"`
		} `json:"platforms"`
		Library struct {
			Teams   int      `json:"teams"`
			Rules   int      `json:"rules"`
			Roles   int      `json:"roles"`
			Seasons []string `json:"seasons"`
		} `json:"library"`
	}
	if err := json.Unmarshal([]byte(js.stdout), &doc); err != nil {
		t.Fatalf("decoding version -json (%q): %v", js.stdout, err)
	}
	if doc.SchemaVersion != release.SchemaVersion || doc.ManifestSchema != release.SchemaVersion {
		t.Errorf("version -json reports %+v", doc)
	}
	// The CLI contract version lives in cmd/gridiron-intelligence, not in this
	// package, so the check here is that it is reported at all: a consumer that
	// pins the CLI needs to see it.
	if doc.CLIVersion == "" {
		t.Error("version -json does not report the CLI contract version")
	}
	if doc.Contracts.ConfigVersion != SupportedConfigVersion {
		t.Errorf("version -json config contract = %q, want %q", doc.Contracts.ConfigVersion, SupportedConfigVersion)
	}
	if doc.Contracts.TaxonomyVersion == "" || doc.Contracts.FingerprintVersion == "" ||
		doc.Contracts.CorpusVersion == "" || doc.Contracts.CatalogueSchema != release.ContractSchemaVersion {
		t.Errorf("version -json left a contract version empty: %+v", doc.Contracts)
	}
	if doc.Library.Teams == 0 || doc.Library.Rules == 0 || doc.Library.Roles == 0 {
		t.Errorf("version -json does not describe the embedded catalogue: %+v", doc.Library)
	}
	if len(doc.Platforms) != len(release.Platforms()) {
		t.Errorf("version -json lists %d platforms, want %d", len(doc.Platforms), len(release.Platforms()))
	}
	for _, p := range doc.Platforms {
		if p.Runner == "" {
			t.Errorf("platform %s has no runner", p.Label)
		}
		if p.CGOEnabled {
			t.Errorf("platform %s enables cgo", p.Label)
		}
	}
}

func TestT39GireleaseHelpDocumentsEveryCommand(t *testing.T) {
	got := t39Run(t, t.TempDir(), "help")
	if got.code != 0 {
		t.Fatalf("help failed: %s", got.stderr)
	}
	for _, cmd := range []string{"package", "verify", "check", "notes", "version"} {
		if !strings.Contains(got.stdout, cmd) {
			t.Errorf("help does not document %q:\n%s", cmd, got.stdout)
		}
	}
	// Every documented exit class appears, with the name the tool prints.
	for _, line := range []string{"1  usage", "2  version", "3  stage", "4  dist", "5  changelog", "6  output"} {
		if !strings.Contains(got.stdout, line) {
			t.Errorf("help does not document the exit class %q:\n%s", line, got.stdout)
		}
	}
}

func TestT39GireleaseAcceptsBothTagAndBareVersionForms(t *testing.T) {
	dir := t.TempDir()
	t39Stage(t, filepath.Join(dir, "stage"))
	t39Changelog(t, dir)
	for _, v := range []string{"v1.4.2", "1.4.2"} {
		got := t39Run(t, dir, "notes", "-version", v, "-changelog", filepath.Join(dir, "CHANGELOG.md"))
		if got.code != 0 {
			t.Errorf("notes -version %s failed: %s", v, got.stderr)
		}
		if !strings.Contains(got.stdout, "the release contract") {
			t.Errorf("notes -version %s produced:\n%s", v, got.stdout)
		}
	}
}

// ---------------------------------------------------------------------------
// The tool must stay honest about what it is
// ---------------------------------------------------------------------------

func TestT39GireleaseNeverPublishesAndNeverTouchesTheNetwork(t *testing.T) {
	// The tool runs on a maintainer's machine and in CI. It must have no way to
	// create a tag, push or upload anything: releasing is a human decision and
	// the workflow owns publication. This asserts on imports and call sites, not
	// on prose: the tool's own help says it never creates a git tag.
	root := repo39Root(t)
	for _, f := range []string{
		filepath.Join("cmd", "girelease", "main.go"),
		filepath.Join("internal", "release", "release.go"),
	} {
		body, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			t.Fatalf("reading %s: %v", f, err)
		}
		src := string(body)
		for _, forbidden := range []string{`"net/http"`, `"net/url"`, `"os/exec"`, `"net"`, "exec.Command"} {
			if strings.Contains(src, forbidden) {
				t.Errorf("%s imports or calls %s; the release path must not shell out or reach the network", f, forbidden)
			}
		}
	}
}

func TestT39TheModulePathInTheToolMatchesGoMod(t *testing.T) {
	// The manifest records a module path that consumers type. If it drifts from
	// go.mod, every published manifest would be wrong.
	root := repo39Root(t)
	goMod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatalf("reading go.mod: %v", err)
	}
	module := ""
	for _, line := range strings.Split(string(goMod), "\n") {
		name, path, ok := strings.Cut(line, " ")
		if ok && strings.TrimSpace(name) == "module" {
			module = strings.Trim(strings.TrimSpace(path), "`\"")
		}
	}
	if module == "" {
		t.Fatal("go.mod has no module line")
	}
	src, err := os.ReadFile(filepath.Join(root, "cmd", "girelease", "main.go"))
	if err != nil {
		t.Fatalf("reading cmd/girelease/main.go: %v", err)
	}
	if !strings.Contains(string(src), `modulePath = "`+module+`"`) {
		t.Errorf("cmd/girelease does not record the module path %q", module)
	}
}
