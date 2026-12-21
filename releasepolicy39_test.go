package gridironintelligence

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/release"
)

// The release workflow is the enforcement point for the rules the release
// process states: a tag triggers it, nothing else does; required checks run on
// the tagged commit before anything is built; the tag must resolve as a Go
// module; and the result is a draft a human publishes.
//
// These assertions read the workflow as text. The repository has no third-party
// dependencies, so there is no YAML library, and a policy test does not need a
// general parser: it needs to answer a fixed set of questions about a file this
// repository owns. The scanner below is deliberately narrow and the tests below
// it state what each question protects against.

// t39WorkflowLine is one meaningful line of the workflow, with its indentation.
type t39WorkflowLine struct {
	indent int
	text   string
	num    int
}

// t39Workflow is the scanned workflow.
type t39Workflow struct {
	lines []t39WorkflowLine
	raw   string
}

var t39Blank = regexp.MustCompile(`^\s*(#.*)?$`)

// t39LoadWorkflow scans .github/workflows/release.yml.
func t39LoadWorkflow(t *testing.T) t39Workflow {
	t.Helper()
	path := filepath.Join(repo39Root(t), ".github", "workflows", "release.yml")
	body, err := os.ReadFile(path) // #nosec G304 -- repository document
	if err != nil {
		t.Fatalf("reading the release workflow: %v", err)
	}
	raw := string(body)
	w := t39Workflow{raw: raw}
	for i, line := range strings.Split(raw, "\n") {
		if t39Blank.MatchString(line) {
			continue
		}
		trimmed := strings.TrimLeft(line, " ")
		indent := len(line) - len(trimmed)
		// The indentation is carried separately so comparisons against keys are
		// not thrown off by leading space.
		w.lines = append(w.lines, t39WorkflowLine{indent: indent, text: strings.TrimRight(trimmed, " "), num: i + 1})
	}
	if len(w.lines) == 0 {
		t.Fatal("the release workflow has no content")
	}
	return w
}

// t39Keys returns the "key: value" pairs at a given indentation inside a block.
func (w t39Workflow) t39KeysAt(indent int) map[string]string {
	out := map[string]string{}
	for _, l := range w.lines {
		if l.indent != indent {
			continue
		}
		key, value, ok := strings.Cut(l.text, ":")
		if !ok {
			continue
		}
		out[strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	return out
}

// t39JobBlock returns the lines belonging to one job, excluding the job's own
// header line.
func (w t39Workflow) t39JobBlock(name string) []t39WorkflowLine {
	const headerIndent = 2
	start := -1
	for i, l := range w.lines {
		if l.indent == headerIndent && strings.HasPrefix(l.text, name+":") {
			start = i + 1
			break
		}
	}
	if start < 0 {
		return nil
	}
	var block []t39WorkflowLine
	for _, l := range w.lines[start:] {
		if l.indent <= headerIndent {
			break
		}
		block = append(block, l)
	}
	return block
}

// t39JobNames returns the jobs the workflow declares.
func (w t39Workflow) t39JobNames() []string {
	// The jobs: block is the only top-level mapping whose children are at indent
	// 2 and whose grandchildren include "runs-on".
	var names []string
	inJobs := false
	for _, l := range w.lines {
		switch {
		case l.indent == 0 && strings.HasPrefix(l.text, "jobs:"):
			inJobs = true
		case l.indent == 0 && inJobs:
			inJobs = false
		case inJobs && l.indent == 2:
			key, _, ok := strings.Cut(l.text, ":")
			if ok {
				names = append(names, strings.TrimSpace(key))
			}
		}
	}
	return names
}

// t39Uses returns every action reference in the workflow.
func (w t39Workflow) t39Uses() []string {
	var out []string
	for _, l := range w.lines {
		if key, value, ok := strings.Cut(l.text, ":"); ok && strings.TrimSpace(key) == "uses" {
			out = append(out, strings.TrimSpace(value))
		}
	}
	return out
}

// t39JobPermissions returns the permission keys granted to one job.
func (w t39Workflow) t39JobPermissions(name string) map[string]string {
	out := map[string]string{}
	block := w.t39JobBlock(name)
	const keyIndent = 4
	for i, l := range block {
		if l.indent != keyIndent {
			continue
		}
		key, value, ok := strings.Cut(l.text, ":")
		if !ok || strings.TrimSpace(key) != "permissions" {
			continue
		}
		if strings.TrimSpace(value) != "" {
			// Inline form, for example "permissions: read-all".
			out["<inline>"] = strings.TrimSpace(value)
			continue
		}
		for _, child := range block[i+1:] {
			if child.indent <= l.indent {
				break
			}
			k, v, ok := strings.Cut(child.text, ":")
			if !ok {
				continue
			}
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
		break
	}
	return out
}

// t39RunScript returns the concatenated text of every run block in one job.
func (w t39Workflow) t39RunScript(name string) string {
	var b strings.Builder
	block := w.t39JobBlock(name)
	// A step is a list item at indent 6, so its keys sit at indent 8 and a block
	// scalar's lines at 10.
	const keyIndent, scriptIndent = 8, 10
	inRun := false
	for _, l := range block {
		if key, value, ok := strings.Cut(l.text, ":"); ok && l.indent == keyIndent && strings.TrimSpace(key) == "run" {
			inRun = true
			b.WriteString(strings.TrimSpace(value))
			b.WriteString("\n")
			continue
		}
		if inRun {
			if l.indent < scriptIndent {
				inRun = false
				continue
			}
			b.WriteString(l.text)
			b.WriteString("\n")
		}
	}
	return b.String()
}

// t39JobText returns the whole job block as text, including the steps that run
// actions rather than shell commands.
func (w t39Workflow) t39JobText(name string) string {
	var b strings.Builder
	for _, l := range w.t39JobBlock(name) {
		b.WriteString(l.text)
		b.WriteString("\n")
	}
	return b.String()
}

// ---------------------------------------------------------------------------
// What can trigger it
// ---------------------------------------------------------------------------

func TestT39ReleaseWorkflowIsTriggeredByTagsAlone(t *testing.T) {
	w := t39LoadWorkflow(t)
	top := w.t39KeysAt(0)

	on, ok := top["on"]
	if !ok {
		// "on:" may be written as the YAML boolean true when parsed, but this is
		// a text scan, so the literal key must be present.
		t.Fatal("the release workflow declares no trigger")
	}
	_ = on

	triggers := w.t39KeysAt(2)
	if _, ok := triggers["push"]; !ok {
		t.Error("the workflow is not triggered by a push")
	}
	for _, forbidden := range []string{"workflow_dispatch", "schedule", "release", "pull_request", "pull_request_target"} {
		if _, ok := triggers[forbidden]; ok {
			t.Errorf("the workflow is triggered by %q; a release must be cut by a tag a human pushed", forbidden)
		}
	}
	// The push trigger must be restricted to version tags: a branch push must not
	// build a release.
	branchBlock := false
	for i, l := range w.lines {
		if l.indent == 2 && strings.TrimSpace(l.text) == "push:" {
			branchBlock = true
			for _, child := range w.lines[i+1:] {
				if child.indent <= 2 {
					break
				}
				if key, value, ok := strings.Cut(child.text, ":"); ok && strings.TrimSpace(key) == "branches" {
					t.Errorf("the workflow triggers on branch pushes (%s); only tags may cut a release", value)
				}
			}
		}
	}
	if !branchBlock {
		t.Error("the push trigger block was not found")
	}
	if !strings.Contains(w.raw, `- "v*"`) {
		t.Errorf("the push trigger does not restrict to v* tags:\n%s", w.raw)
	}
}

func TestT39ReleaseWorkflowGrantsNoPermissionsByDefault(t *testing.T) {
	w := t39LoadWorkflow(t)
	// A workflow-level empty mapping means every job starts with no permissions
	// and must ask for what it needs.
	found := false
	for i, l := range w.lines {
		if l.indent != 0 {
			continue
		}
		key, value, ok := strings.Cut(l.text, ":")
		if !ok || strings.TrimSpace(key) != "permissions" {
			continue
		}
		found = true
		if strings.TrimSpace(value) != "{}" {
			t.Errorf("the workflow-level permissions are %q, want {} so every job must ask for what it needs",
				strings.TrimSpace(value))
		}
		_ = i // the line number is only useful in the message above
	}
	if !found {
		t.Error("the workflow declares no workflow-level permissions block")
	}
}

func TestT39OnlyTheReleaseJobCanWrite(t *testing.T) {
	w := t39LoadWorkflow(t)
	names := w.t39JobNames()
	if len(names) == 0 {
		t.Fatal("the workflow declares no jobs")
	}
	writers := 0
	for _, name := range names {
		perms := w.t39JobPermissions(name)
		if len(perms) == 0 {
			t.Errorf("job %s declares no permissions block", name)
		}
		for key, value := range perms {
			if value == "write" {
				writers++
				if name != "bundle" {
					t.Errorf("job %s is granted write access to %s; only the job that creates the draft release may write", name, key)
				}
			}
			if key == "packages" || key == "deployments" || key == "id-token" {
				t.Errorf("job %s is granted the %s permission, which a release does not need", name, key)
			}
		}
	}
	if writers != 1 {
		t.Errorf("%d jobs hold a write permission, want exactly 1", writers)
	}
}

func TestT39EveryActionIsPinnedToACommitSHA(t *testing.T) {
	w := t39LoadWorkflow(t)
	uses := w.t39Uses()
	if len(uses) == 0 {
		t.Fatal("the workflow uses no actions")
	}
	sha := regexp.MustCompile(`^([a-z0-9._-]+/[a-z0-9._-]+)@([0-9a-f]{40}) # v[0-9]+(\.[0-9]+)*$`)
	for _, u := range uses {
		m := sha.FindStringSubmatch(u)
		if m == nil {
			t.Errorf("action %q is not pinned to a commit SHA with a version comment", u)
			continue
		}
		// The same action must carry the same pin everywhere it appears, and the
		// pins must match the ones ci.yml already trusts.
		if !t39PinMatchesCI(t, m[1], m[2]) {
			t.Errorf("action %s is pinned to %s, which ci.yml does not use for it", m[1], m[2])
		}
	}
}

// t39PinMatchesCI reports whether ci.yml pins the same action to the same
// commit. Actions shared with ci.yml must not drift between the two workflows.
func t39PinMatchesCI(t *testing.T, action, sha string) bool {
	t.Helper()
	path := filepath.Join(repo39Root(t), ".github", "workflows", "ci.yml")
	body, err := os.ReadFile(path) // #nosec G304 -- repository document
	if err != nil {
		t.Fatalf("reading ci.yml: %v", err)
	}
	pin := action + "@" + sha
	// golangci-lint and the release action are only used by the release
	// workflow, so there is nothing to compare against there.
	switch action {
	case "golangci/golangci-lint-action", "softprops/action-gh-release":
		return true
	}
	if !strings.Contains(string(body), pin) {
		t.Errorf("%s is pinned to %s here but ci.yml does not use that pin", action, sha)
		return false
	}
	return true
}

// ---------------------------------------------------------------------------
// What it must never do
// ---------------------------------------------------------------------------

func TestT39ReleaseWorkflowNeverCreatesAMoveOrPublishesAReleaseItself(t *testing.T) {
	w := t39LoadWorkflow(t)
	// Creating or moving a tag is a maintainer decision; the workflow consumes
	// the tag, it does not produce one.
	for _, forbidden := range []string{"git tag", "git push", "actions/create-release", "release: create"} {
		if strings.Contains(w.raw, forbidden) {
			t.Errorf("the workflow contains %q; it must consume a tag, never create one", forbidden)
		}
	}
	// The release it creates is a draft, and unmatched files are a failure
	// rather than a silently incomplete release.
	if !strings.Contains(w.raw, "draft: true") {
		t.Error("the workflow does not create a draft release; publication must be a human step")
	}
	if !strings.Contains(w.raw, "fail_on_unmatched_files: true") {
		t.Error("the workflow does not fail when an expected file is missing from the release")
	}
	// Nothing may publish automatically: the only action that can is the one
	// carrying draft: true, in the one job that writes.
	if n := strings.Count(w.raw, "softprops/action-gh-release"); n != 1 {
		t.Errorf("the workflow references the release action %d times, want exactly 1", n)
	}
}

func TestT39ReleaseWorkflowRefusesATagThatIsNotOnMain(t *testing.T) {
	w := t39LoadWorkflow(t)
	script := w.t39RunScript("gate")
	// Branch protection already requires every check to pass before a pull
	// request merges, so reachability from main is the proof that the tagged code
	// was reviewed. Without it, any commit could be tagged and released.
	for _, want := range []string{"merge-base --is-ancestor", "origin/main", "::error::"} {
		if !strings.Contains(script, want) {
			t.Errorf("the gate job does not check that the tagged commit is on main (missing %q)", want)
		}
	}
	// Every later job must depend on the gate, or a red gate would not stop it.
	for _, name := range w.t39JobNames() {
		if name == "gate" {
			continue
		}
		block := w.t39JobBlock(name)
		var needs string
		for _, l := range block {
			if key, value, ok := strings.Cut(l.text, ":"); ok && strings.TrimSpace(key) == "needs" {
				needs = strings.TrimSpace(value)
			}
		}
		if !strings.Contains(needs, "gate") {
			t.Errorf("job %s does not depend on the gate: a failed gate would not stop it", name)
		}
	}
}

// ---------------------------------------------------------------------------
// What it must prove before publishing
// ---------------------------------------------------------------------------

func TestT39ReleaseWorkflowReRunsTheRequiredChecks(t *testing.T) {
	w := t39LoadWorkflow(t)
	script := w.t39RunScript("gate")
	// The same gates ci.yml enforces, re-run on the tagged commit. A check that
	// only runs on pull requests says nothing about the commit being tagged.
	for _, want := range []string{
		"gofmt -l",
		"go vet ./...",
		"go test -race",
		"-coverpkg=./internal/...",
		"85",
		"gencatalog -validate",
		"gencatalog -check internal/catalog",
		"go build ./cmd/...",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("the gate job does not run %q", want)
		}
	}
	// Linting runs as an action, so it is checked against the whole job.
	if !strings.Contains(w.t39JobText("gate"), "golangci-lint") {
		t.Error("the gate job does not lint")
	}
	// The race ceiling must match ci.yml, or the release gate is stricter than
	// the check it claims to re-run (ticket #36 set 30m, ticket #103 lifted it
	// to 45m in both workflows).
	if !strings.Contains(script, "-timeout 45m") {
		t.Error("the gate job does not use the 45m race ceiling ci.yml uses")
	}
}

func TestT39ReleaseWorkflowBuildsEverySupportedPlatform(t *testing.T) {
	w := t39LoadWorkflow(t)
	script := w.t39RunScript("bundle")
	// The target list in the workflow and release.Platforms() are two statements
	// of the same fact. If they drift, a platform ships without a bundle or a
	// bundle is expected that nothing builds.
	m := regexp.MustCompile(`for target in ([a-z0-9/ ]+); do`).FindStringSubmatch(script)
	if m == nil {
		t.Fatal("the bundle job does not cross-compile an explicit target list")
	}
	var want []string
	for _, p := range release.Platforms() {
		want = append(want, p.GOOS+"/"+p.GOARCH)
	}
	sort.Strings(want)
	got := strings.Fields(m[1])
	sort.Strings(got)
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("the workflow builds %v, but release.Platforms() is %v", got, want)
	}
	// CGO_ENABLED=0 is what keeps one bundle per platform portable.
	if !strings.Contains(script, "CGO_ENABLED=0") {
		t.Error("the bundle job does not disable cgo")
	}
	if !strings.Contains(script, "-trimpath") {
		t.Error("the bundle job does not build with -trimpath")
	}
	// The packaged binary must be shown to run, not just to exist.
	if !strings.Contains(script, "version") {
		t.Error("the bundle job does not smoke-test the built binary")
	}
}

func TestT39ReleaseWorkflowPackagesVerifiesAndChecksSums(t *testing.T) {
	w := t39LoadWorkflow(t)
	script := w.t39RunScript("bundle")
	for _, want := range []string{
		// The pre-flight refuses a version with no changelog section.
		"girelease check",
		"girelease package",
		// Verification recomputes every digest from the bytes on disk.
		"girelease verify",
		// An independent tool must agree with the manifest.
		"sha256sum -c SHA256SUMS",
		"shasum -a 256 -c SHA256SUMS",
		// The notes come from the changelog, not from the tag name.
		"girelease notes",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("the bundle job does not run %q", want)
		}
	}
	// The published files are exactly the ones the contract names.
	for _, want := range []string{"dist/*.tar.gz", "dist/*.sha256", "dist/SHA256SUMS", "dist/manifest.json"} {
		if !strings.Contains(w.raw, want) {
			t.Errorf("the release does not publish %s", want)
		}
	}
}

func TestT39ReleaseWorkflowProvesTheTagIsFetchableAsAModule(t *testing.T) {
	w := t39LoadWorkflow(t)
	script := w.t39RunScript("module")
	// A consumer types `go get github.com/javiyt/gridiron-intelligence@TAG`. If
	// that fails, the release is unusable no matter how good the binaries are.
	for _, want := range []string{
		"mktemp -d",   // a throwaway module, not this repository
		"go mod init", //
		`go get "github.com/javiyt/gridiron-intelligence@${RELEASE_VERSION}"`,
		"go mod tidy",
		"go run .",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("the module job does not %q", want)
		}
	}
	// The consumer must depend on the released module, not on a local checkout.
	if strings.Contains(script, "checkout") {
		t.Error("the module job checks the repository out; a clean consumer has no local copy")
	}
	if strings.Contains(script, "replace ") {
		t.Error("the module job replaces the module with a local path, so it proves nothing")
	}
	// The job has no checkout, so setup-go cannot read go.mod from the workspace
	// and must state the version. That literal must not drift from go.mod.
	block := w.t39JobBlock("module")
	goVersion := ""
	for _, l := range block {
		if key, value, ok := strings.Cut(l.text, ":"); ok && strings.TrimSpace(key) == "go-version" {
			goVersion = strings.Trim(strings.TrimSpace(value), `"'`)
		}
	}
	if goVersion == "" {
		t.Error("the module job does not state a Go version; setup-go cannot read go.mod without a checkout")
	}
	goMod, err := os.ReadFile(filepath.Join(repo39Root(t), "go.mod")) // #nosec G304 -- repository document
	if err != nil {
		t.Fatalf("reading go.mod: %v", err)
	}
	want := ""
	for _, line := range strings.Split(string(goMod), "\n") {
		if name, v, ok := strings.Cut(line, " "); ok && strings.TrimSpace(name) == "go" {
			want = strings.TrimSpace(v)
		}
	}
	if goVersion != want {
		t.Errorf("the module job builds with Go %q but go.mod requires %q", goVersion, want)
	}
	if strings.Contains(w.t39JobText("module"), "go-version-file") {
		t.Error("the module job reads go-version-file with no checkout, which cannot resolve")
	}

	// The job must run after the gate: an unreleasable commit must not be probed.
	var needs string
	for _, l := range block {
		if key, value, ok := strings.Cut(l.text, ":"); ok && strings.TrimSpace(key) == "needs" {
			needs = strings.TrimSpace(value)
		}
	}
	if !strings.Contains(needs, "gate") {
		t.Error("the module job does not depend on the gate")
	}
}

func TestT39ReleaseWorkflowDerivesEverythingFromTheTag(t *testing.T) {
	w := t39LoadWorkflow(t)
	// The tag is the single input. A workflow that reads the version from
	// anywhere else could publish artifacts for a version it did not test.
	if !strings.Contains(w.raw, "RELEASE_VERSION: ${{ github.ref_name }}") {
		t.Error("the workflow does not derive the release version from the tag")
	}
	if strings.Contains(w.raw, "github.ref_name }}") && !strings.Contains(w.raw, "tag_name: ${{ github.ref_name }}") {
		t.Error("the release is not created against the tag it was triggered by")
	}
	// A tag with a pre-release suffix must be marked as such, so consumers on the
	// default channel do not pick it up.
	if !strings.Contains(w.raw, `prerelease: ${{ contains(github.ref_name, '-') }}`) {
		t.Error("the workflow does not mark pre-release tags as pre-releases")
	}
}
