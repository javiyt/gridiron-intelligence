package release

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// t39Version is the version the fixture release is cut at.
const t39Version = "1.4.2"

// t39Contracts is the contract set a fixture release records.
func t39Contracts() Contracts {
	return Contracts{
		ConfigVersion:      "1",
		TaxonomyVersion:    "1.6.0",
		FingerprintVersion: "1",
		CorpusVersion:      "1",
		SchemaVersion:      ContractSchemaVersion,
	}
}

// t39Stage builds a complete stage directory: one sub-directory per supported
// platform, each holding a recognisable executable and a license. The contents
// are deliberately small and deterministic.
func t39Stage(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, p := range Platforms() {
		dir := filepath.Join(root, p.Label)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("creating %s: %v", dir, err)
		}
		body := "fake binary for " + p.Label + "\n"
		if err := os.WriteFile(filepath.Join(dir, BinaryName), []byte(body), 0o755); err != nil {
			t.Fatalf("writing %s: %v", dir, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "LICENSE"), []byte("MIT\n"), 0o644); err != nil {
			t.Fatalf("writing license: %v", err)
		}
	}
	return root
}

// t39Package packages a fixture stage into a fresh dist directory.
func t39Package(t *testing.T, stage string) (Manifest, string) {
	t.Helper()
	v, err := ParseVersion(t39Version)
	if err != nil {
		t.Fatalf("parsing fixture version: %v", err)
	}
	dist := t.TempDir()
	m, err := Package(stage, dist, v, t39Contracts(), "github.com/javiyt/gridiron-intelligence", "go1.23.0")
	if err != nil {
		t.Fatalf("packaging fixture: %v", err)
	}
	return m, dist
}

// ---------------------------------------------------------------------------
// Version parsing and ordering
// ---------------------------------------------------------------------------

func TestT39ParseVersionAcceptsTheGrammarGoModulesRequire(t *testing.T) {
	cases := []struct {
		in   string
		want Version
	}{
		{"1.2.3", Version{Major: 1, Minor: 2, Patch: 3}},
		{"v1.2.3", Version{Major: 1, Minor: 2, Patch: 3}},
		{"v0.0.0", Version{}},
		{"v10.20.30", Version{Major: 10, Minor: 20, Patch: 30}},
		{"v1.0.0-rc.1", Version{Major: 1, PreRelease: "rc.1"}},
		{"v1.0.0-alpha", Version{Major: 1, PreRelease: "alpha"}},
		{"v1.0.0-0.3.7", Version{Major: 1, PreRelease: "0.3.7"}},
		{"  v2.0.0  ", Version{Major: 2}},
	}
	// wantStr is the document form, which is the input without the tag prefix
	// and without surrounding space.
	wantStr := map[string]string{
		"1.2.3": "1.2.3", "v1.2.3": "1.2.3", "v0.0.0": "0.0.0",
		"v10.20.30": "10.20.30", "v1.0.0-rc.1": "1.0.0-rc.1",
		"v1.0.0-alpha": "1.0.0-alpha", "v1.0.0-0.3.7": "1.0.0-0.3.7",
		"  v2.0.0  ": "2.0.0",
	}
	for _, c := range cases {
		got, err := ParseVersion(c.in)
		if err != nil {
			t.Errorf("ParseVersion(%q): unexpected error %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("ParseVersion(%q) = %+v, want %+v", c.in, got, c.want)
		}
		if s := got.String(); s != wantStr[c.in] {
			t.Errorf("ParseVersion(%q).String() = %q, want %q", c.in, s, wantStr[c.in])
		}
	}
}

func TestT39ParseVersionRejectsWhatCannotBeFetchedByTag(t *testing.T) {
	// Each case names the defect, so a failure says which rule broke.
	cases := []struct{ name, in, want string }{
		{"empty", "", "empty"},
		{"tag prefix only", "v", "empty"},
		{"two components", "1.2", "MAJOR.MINOR.PATCH"},
		{"four components", "1.2.3.4", "MAJOR.MINOR.PATCH"},
		{"non numeric", "1.2.x", "not a number"},
		{"negative", "-1.2.3", "MAJOR.MINOR.PATCH"},
		{"leading zero", "01.2.3", "leading zero"},
		{"build suffix", "1.2.3+build", "build suffix"},
		{"empty pre-release", "1.2.3-", "invalid pre-release"},
		{"pre-release leading zero", "1.2.3-01", "invalid pre-release"},
		{"pre-release underscore", "1.2.3-a_b", "invalid pre-release"},
		{"oversized component", "1234567890.2.3", "not a number"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ParseVersion(c.in)
			if err == nil {
				t.Fatalf("ParseVersion(%q) succeeded, want a failure mentioning %q", c.in, c.want)
			}
			if !errors.Is(err, ErrInvalidVersion) {
				t.Errorf("ParseVersion(%q) error %v does not satisfy ErrInvalidVersion", c.in, err)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("ParseVersion(%q) error %q does not mention %q", c.in, err, c.want)
			}
		})
	}
}

func TestT39VersionTagRoundTrips(t *testing.T) {
	v, err := ParseVersion("v1.4.2-rc.1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := v.Tag(); got != "v1.4.2-rc.1" {
		t.Errorf("Tag() = %q, want %q", got, "v1.4.2-rc.1")
	}
	again, err := ParseVersion(v.Tag())
	if err != nil {
		t.Fatalf("re-parsing the tag: %v", err)
	}
	if again != v {
		t.Errorf("tag round trip changed the version: %+v -> %+v", v, again)
	}
}

func TestT39VersionOrderingPutsPreReleasesBeforeTheirRelease(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.1", -1},
		{"1.0.1", "1.0.0", 1},
		{"1.0.0", "1.0.0", 0},
		{"2.0.0", "10.0.0", -1}, // numeric, not lexicographic
		{"1.10.0", "1.9.0", 1},
		{"1.0.0", "1.0.0-rc.1", 1},
		{"1.0.0-rc.1", "1.0.0", -1},
		{"1.0.0-alpha.1", "1.0.0-alpha.2", -1},
		{"1.0.0-rc.1", "1.0.0-beta.1", 1},
		{"1.0.0-rc.1", "1.0.0-rc.1", 0},
	}
	for _, c := range cases {
		a, err := ParseVersion(c.a)
		if err != nil {
			t.Fatalf("parsing %q: %v", c.a, err)
		}
		b, err := ParseVersion(c.b)
		if err != nil {
			t.Fatalf("parsing %q: %v", c.b, err)
		}
		if got := a.Compare(b); got != c.want {
			t.Errorf("%q.Compare(%q) = %d, want %d", c.a, c.b, got, c.want)
		}
		// Ordering is antisymmetric.
		if got := b.Compare(a); got != -c.want {
			t.Errorf("%q.Compare(%q) = %d, want %d (antisymmetry)", c.b, c.a, got, -c.want)
		}
	}
}

// ---------------------------------------------------------------------------
// The supported build matrix and artifact naming
// ---------------------------------------------------------------------------

func TestT39SupportedMatrixIsLinuxAndMacOSOnBothArchitectures(t *testing.T) {
	got := Platforms()
	if len(got) != 4 {
		t.Fatalf("Platforms() returned %d targets, want 4", len(got))
	}
	seen := map[string]Platform{}
	for _, p := range got {
		key := p.GOOS + "/" + p.GOARCH
		if _, dup := seen[key]; dup {
			t.Errorf("platform %s appears twice", key)
		}
		seen[key] = p
		if p.Label != p.GOOS+"-"+p.GOARCH {
			t.Errorf("platform %s has label %q, want %q", key, p.Label, p.GOOS+"-"+p.GOARCH)
		}
		if p.CGONEnabled {
			t.Errorf("platform %s enables cgo; released bundles must be portable", key)
		}
		if p.Runner == "" {
			t.Errorf("platform %s has no runner label", key)
		}
	}
	for _, want := range []string{"linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64"} {
		if _, ok := seen[want]; !ok {
			t.Errorf("the matrix is missing %s", want)
		}
	}
	// Anything outside the matrix is refused.
	for _, bad := range [][2]string{{"windows", "amd64"}, {"linux", "386"}, {"freebsd", "arm64"}} {
		if _, ok := FindPlatform(bad[0], bad[1]); ok {
			t.Errorf("FindPlatform(%q, %q) reported support", bad[0], bad[1])
		}
	}
}

func TestT39PlatformsReturnsACopy(t *testing.T) {
	got := Platforms()
	got[0].GOOS = "tampered"
	if Platforms()[0].GOOS == "tampered" {
		t.Error("Platforms() exposed its internal slice; mutating the result changed the package state")
	}
}

func TestT39ArtifactNamesAreStableAndParseable(t *testing.T) {
	want := []string{
		"gridiron-intelligence_1.4.2_linux_amd64.tar.gz",
		"gridiron-intelligence_1.4.2_linux_arm64.tar.gz",
		"gridiron-intelligence_1.4.2_darwin_amd64.tar.gz",
		"gridiron-intelligence_1.4.2_darwin_arm64.tar.gz",
	}
	got := Bundle(t39Version)
	if len(got) != 8 {
		t.Fatalf("Bundle(%q) returned %d files, want 8 (bundle plus checksum per platform)", t39Version, len(got))
	}
	for i, name := range want {
		if got[2*i] != name {
			t.Errorf("Bundle()[%d] = %q, want %q", 2*i, got[2*i], name)
		}
		if got[2*i+1] != name+".sha256" {
			t.Errorf("Bundle()[%d] = %q, want %q", 2*i+1, got[2*i+1], name+".sha256")
		}
		version, goos, goarch, ok := ParseArtifactName(name)
		if !ok {
			t.Fatalf("ParseArtifactName(%q) refused a name this package produces", name)
		}
		if version != t39Version || goos != strings.SplitN(name, "_", 4)[2] || goarch == "" {
			t.Errorf("ParseArtifactName(%q) = %q/%q/%q", name, version, goos, goarch)
		}
	}
}

func TestT39ParseArtifactNameRefusesAnythingElse(t *testing.T) {
	for _, name := range []string{
		"",
		"gridiron-intelligence.tar.gz",
		"other-project_1.4.2_linux_amd64.tar.gz",
		"gridiron-intelligence_1.4.2_linux_amd64.zip",
		"gridiron-intelligence_notaversion_linux_amd64.tar.gz",
		"gridiron-intelligence_1.4.2_windows_amd64.tar.gz",
		"gridiron-intelligence_1.4.2_linux_386.tar.gz",
		"gridiron-intelligence_1.4.2_linux_amd64",
	} {
		if _, _, _, ok := ParseArtifactName(name); ok {
			t.Errorf("ParseArtifactName(%q) accepted a name outside the contract", name)
		}
	}
}

// ---------------------------------------------------------------------------
// Packaging, checksums and the manifest
// ---------------------------------------------------------------------------

func TestT39PackageWritesEveryBundleItsChecksumAndTheManifest(t *testing.T) {
	m, dist := t39Package(t, t39Stage(t))

	if err := m.Validate(); err != nil {
		t.Fatalf("the packaged manifest does not satisfy the contract: %v", err)
	}
	entries, err := os.ReadDir(dist)
	if err != nil {
		t.Fatalf("reading the dist directory: %v", err)
	}
	have := map[string]bool{}
	for _, e := range entries {
		have[e.Name()] = true
	}
	for _, name := range append(Bundle(t39Version), ManifestName, SumsName) {
		if !have[name] {
			t.Errorf("the dist directory is missing %s", name)
		}
	}
	if len(entries) != 10 {
		t.Errorf("the dist directory holds %d files, want 10 (4 bundles + 4 checksums + sums + manifest)", len(entries))
	}
	// Every artifact records the platform it was built for and a real digest.
	for _, a := range m.Artifacts {
		if a.SHA256 == "" || len(a.SHA256) != 64 {
			t.Errorf("artifact %s has digest %q", a.File, a.SHA256)
		}
		if a.Size <= 0 {
			t.Errorf("artifact %s reports size %d", a.File, a.Size)
		}
		if a.Checksum != a.File+SumsSuffix {
			t.Errorf("artifact %s names its checksum file %q", a.File, a.Checksum)
		}
	}
	// The manifest records the contracts the binaries were built against.
	if m.Contracts != t39Contracts() {
		t.Errorf("manifest contracts = %+v, want %+v", m.Contracts, t39Contracts())
	}
	if m.Version != t39Version || m.Tag != "v"+t39Version {
		t.Errorf("manifest version/tag = %q/%q", m.Version, m.Tag)
	}
	if m.SchemaVersion != SchemaVersion || m.Project != Project {
		t.Errorf("manifest identity = %q/%q", m.SchemaVersion, m.Project)
	}
	if m.GoVersion != "go1.23.0" || m.Module != "github.com/javiyt/gridiron-intelligence" {
		t.Errorf("manifest build record = %q/%q", m.GoVersion, m.Module)
	}
}

func TestT39PackageIsByteReproducible(t *testing.T) {
	stage := t39Stage(t)
	first, distA := t39Package(t, stage)
	second, distB := t39Package(t, stage)

	for _, a := range first.Artifacts {
		ab, err := os.ReadFile(filepath.Join(distA, a.File)) // #nosec G304 -- test fixture
		if err != nil {
			t.Fatalf("reading %s: %v", a.File, err)
		}
		_bb, err := os.ReadFile(filepath.Join(distB, a.File)) // #nosec G304 -- test fixture
		if err != nil {
			t.Fatalf("reading %s: %v", a.File, err)
		}
		if !bytes.Equal(ab, _bb) {
			t.Errorf("packaging the same stage twice produced different bytes for %s", a.File)
		}
	}
	for _, a := range first.Artifacts {
		var found *Artifact
		for i := range second.Artifacts {
			if second.Artifacts[i].File == a.File {
				found = &second.Artifacts[i]
			}
		}
		if found == nil {
			t.Fatalf("the second run did not produce %s", a.File)
		}
		if found.SHA256 != a.SHA256 || found.Size != a.Size {
			t.Errorf("%s: digest %q/%d differs from %q/%d", a.File, found.SHA256, found.Size, a.SHA256, a.Size)
		}
	}
}

func TestT39BundleContainsTheBinaryAndTheLicense(t *testing.T) {
	m, dist := t39Package(t, t39Stage(t))
	a := m.Artifacts[0]

	f, err := os.Open(filepath.Join(dist, a.File)) // #nosec G304 -- test fixture
	if err != nil {
		t.Fatalf("opening the bundle: %v", err)
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("the bundle is not gzip: %v", err)
	}
	tr := tar.NewReader(gz)
	seen := map[string]int64{}
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("reading the bundle: %v", err)
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			t.Fatalf("reading %s: %v", hdr.Name, err)
		}
		seen[hdr.Name] = int64(len(body))
		// Fixed ownership and no timestamps keep the archive reproducible.
		if hdr.ModTime.IsZero() {
			t.Errorf("%s carries a timestamp", hdr.Name)
		}
		if hdr.Uid != 0 || hdr.Gid != 0 {
			t.Errorf("%s records uid=%d gid=%d", hdr.Name, hdr.Uid, hdr.Gid)
		}
	}
	if seen[BinaryName] == 0 {
		t.Errorf("the bundle does not carry %s", BinaryName)
	}
	if seen["LICENSE"] == 0 {
		t.Error("the bundle does not carry LICENSE")
	}
	if len(seen) != 2 {
		t.Errorf("the bundle holds %d entries (%v), want 2", len(seen), seen)
	}
}

func TestT39VerifyAcceptsWhatPackageWrote(t *testing.T) {
	m, dist := t39Package(t, t39Stage(t))
	if err := Verify(dist, m); err != nil {
		t.Fatalf("Verify refused a freshly packaged distribution: %v", err)
	}
	// The manifest on disk must decode to the same document.
	onDisk, err := ReadManifest(dist)
	if err != nil {
		t.Fatalf("reading the manifest: %v", err)
	}
	if err := onDisk.Validate(); err != nil {
		t.Fatalf("the manifest on disk is invalid: %v", err)
	}
	if len(onDisk.Artifacts) != len(m.Artifacts) {
		t.Fatalf("the manifest on disk holds %d artifacts, want %d", len(onDisk.Artifacts), len(m.Artifacts))
	}
	// The published document is ordered by platform, and so is the returned
	// one: they are the same document, not two orderings of it.
	byFile := map[string]Artifact{}
	for _, a := range m.Artifacts {
		byFile[a.File] = a
	}
	for _, a := range onDisk.Artifacts {
		want, ok := byFile[a.File]
		if !ok {
			t.Errorf("the manifest on disk names %s, which the package did not report", a.File)
			continue
		}
		if a != want {
			t.Errorf("artifact %s differs: %+v vs %+v", a.File, a, want)
		}
	}
	for i := range onDisk.Artifacts {
		if i > 0 && onDisk.Artifacts[i-1].File > onDisk.Artifacts[i].File {
			t.Errorf("the manifest on disk is not ordered by file name: %s then %s",
				onDisk.Artifacts[i-1].File, onDisk.Artifacts[i].File)
		}
	}
}

func TestT39VerifyCatchesEveryWayADistributionCanDrift(t *testing.T) {
	cases := []struct {
		name   string
		break_ func(t *testing.T, dist string, m Manifest)
		want   error
	}{
		{
			name: "bundle bytes changed",
			break_: func(t *testing.T, dist string, m Manifest) {
				t39Append(t, filepath.Join(dist, m.Artifacts[0].File), "tampered")
			},
			want: ErrChecksumMismatch,
		},
		{
			name: "bundle removed",
			break_: func(t *testing.T, dist string, m Manifest) {
				if err := os.Remove(filepath.Join(dist, m.Artifacts[1].File)); err != nil {
					t.Fatalf("removing: %v", err)
				}
			},
			want: ErrMissingArtifact,
		},
		{
			name: "bundle checksum file lies",
			break_: func(t *testing.T, dist string, m Manifest) {
				t39Write(t, filepath.Join(dist, m.Artifacts[2].Checksum), strings.Repeat("0", 64)+"  "+m.Artifacts[2].File+"\n")
			},
			want: ErrChecksumMismatch,
		},
		{
			name: "combined sums file lies",
			break_: func(t *testing.T, dist string, m Manifest) {
				t39Write(t, filepath.Join(dist, SumsName), strings.Replace(m.Sums(), m.Artifacts[0].SHA256, strings.Repeat("0", 64), 1))
			},
			want: ErrChecksumMismatch,
		},
		{
			name: "combined sums file removed",
			break_: func(t *testing.T, dist string, m Manifest) {
				if err := os.Remove(filepath.Join(dist, SumsName)); err != nil {
					t.Fatalf("removing: %v", err)
				}
			},
			want: ErrMissingArtifact,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, dist := t39Package(t, t39Stage(t))
			c.break_(t, dist, m)
			err := Verify(dist, m)
			if err == nil {
				t.Fatal("Verify accepted a tampered distribution")
			}
			if !errors.Is(err, c.want) {
				t.Errorf("Verify error %v does not satisfy %v", err, c.want)
			}
			// The message names what broke, without quoting the bytes.
			var fe *FieldError
			if !errors.As(err, &fe) {
				t.Fatalf("Verify error %v is not a *FieldError", err)
			}
			if fe.Field == "" {
				t.Error("the error does not name the field it is about")
			}
		})
	}
}

func TestT39VerifyRefusesAManifestThatDoesNotSatisfyTheContract(t *testing.T) {
	m, dist := t39Package(t, t39Stage(t))
	// A manifest from a future schema version must not be trusted.
	m.SchemaVersion = "99"
	if err := Verify(dist, m); !errors.Is(err, ErrUnsupportedSchema) {
		t.Errorf("Verify on a future manifest returned %v, want ErrUnsupportedSchema", err)
	}
}

func TestT39ManifestValidateRejectsEveryBrokenField(t *testing.T) {
	good, _ := t39Package(t, t39Stage(t))
	if err := good.Validate(); err != nil {
		t.Fatalf("the fixture manifest is invalid: %v", err)
	}
	cases := []struct {
		name   string
		mutate func(m *Manifest)
		want   error
	}{
		{"wrong schema", func(m *Manifest) { m.SchemaVersion = "0" }, ErrUnsupportedSchema},
		{"wrong project", func(m *Manifest) { m.Project = "something-else" }, ErrInvalidVersion},
		{"version is not semantic", func(m *Manifest) { m.Version = "1.4" }, ErrInvalidVersion},
		{"tag does not match", func(m *Manifest) { m.Tag = "v9.9.9" }, ErrInvalidVersion},
		{"no module", func(m *Manifest) { m.Module = "  " }, ErrInvalidVersion},
		{"no config contract", func(m *Manifest) { m.Contracts.ConfigVersion = "" }, ErrInvalidVersion},
		{"no taxonomy contract", func(m *Manifest) { m.Contracts.TaxonomyVersion = "" }, ErrInvalidVersion},
		{"no fingerprint contract", func(m *Manifest) { m.Contracts.FingerprintVersion = "" }, ErrInvalidVersion},
		{"no corpus contract", func(m *Manifest) { m.Contracts.CorpusVersion = "" }, ErrInvalidVersion},
		{"no schema contract", func(m *Manifest) { m.Contracts.SchemaVersion = "" }, ErrInvalidVersion},
		{"too few artifacts", func(m *Manifest) { m.Artifacts = m.Artifacts[:2] }, ErrMissingArtifact},
		{"unsupported platform", func(m *Manifest) { m.Artifacts[0].GOOS = "windows" }, ErrUnknownPlatform},
		{"duplicate platform", func(m *Manifest) { m.Artifacts[1] = m.Artifacts[0] }, ErrDuplicateArtifact},
		{"bundle misnamed", func(m *Manifest) { m.Artifacts[0].File = "gridiron-intelligence_1.4.2_linux_amd64.zip" }, ErrInvalidVersion},
		{"checksum misnamed", func(m *Manifest) { m.Artifacts[0].Checksum = "sums.txt" }, ErrInvalidVersion},
		{"digest too short", func(m *Manifest) { m.Artifacts[0].SHA256 = "abc123" }, ErrChecksumMismatch},
		{"digest not hexadecimal", func(m *Manifest) { m.Artifacts[0].SHA256 = strings.Repeat("z", 64) }, ErrChecksumMismatch},
		{"empty bundle", func(m *Manifest) { m.Artifacts[0].Size = 0 }, ErrMissingArtifact},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// Copy the artifact slice too: the cases are independent, and a
			// shared backing array would let one mutation poison the next.
			m := good
			m.Artifacts = append([]Artifact(nil), good.Artifacts...)
			c.mutate(&m)
			err := m.Validate()
			if err == nil {
				t.Fatal("Validate accepted a broken manifest")
			}
			if !errors.Is(err, c.want) {
				t.Errorf("Validate error %v does not satisfy %v", err, c.want)
			}
		})
	}
}

func TestT39PackageRefusesAnIncompleteStage(t *testing.T) {
	// A partial stage must not produce a partial release: nothing is written.
	stage := t39Stage(t)
	if err := os.RemoveAll(filepath.Join(stage, "darwin-arm64")); err != nil {
		t.Fatalf("removing a staged platform: %v", err)
	}
	v, err := ParseVersion(t39Version)
	if err != nil {
		t.Fatalf("parsing: %v", err)
	}
	dist := filepath.Join(t.TempDir(), "dist")
	_, err = Package(stage, dist, v, t39Contracts(), "github.com/javiyt/gridiron-intelligence", "go1.23.0")
	if !errors.Is(err, ErrMissingArtifact) {
		t.Fatalf("Package on an incomplete stage returned %v, want ErrMissingArtifact", err)
	}
	if _, err := os.Stat(dist); !errors.Is(err, os.ErrNotExist) {
		t.Error("Package created a distribution directory from an incomplete stage")
	}
	// A staged directory without the executable is refused too.
	empty := t.TempDir()
	if err := os.MkdirAll(filepath.Join(empty, "linux-amd64"), 0o755); err != nil {
		t.Fatalf("creating: %v", err)
	}
	if _, err := Package(empty, filepath.Join(t.TempDir(), "dist2"), v, t39Contracts(), "m", "g"); !errors.Is(err, ErrMissingArtifact) {
		t.Errorf("Package on a stage without an executable returned %v, want ErrMissingArtifact", err)
	}
}

func TestT39PackageRefusesBadInputs(t *testing.T) {
	v, err := ParseVersion(t39Version)
	if err != nil {
		t.Fatalf("parsing: %v", err)
	}
	stage := t39Stage(t)
	if _, err := Package(stage, t.TempDir(), v, Contracts{}, "m", "g"); !errors.Is(err, ErrInvalidVersion) {
		t.Errorf("Package with empty contracts returned %v, want ErrInvalidVersion", err)
	}
	if _, err := Package(stage, t.TempDir(), v, t39Contracts(), "  ", "g"); !errors.Is(err, ErrInvalidVersion) {
		t.Errorf("Package with an empty module returned %v, want ErrInvalidVersion", err)
	}
}

func TestT39SumsAreOrderedAndConsumableBySha256sum(t *testing.T) {
	m, _ := t39Package(t, t39Stage(t))
	lines := strings.Split(strings.TrimRight(m.Sums(), "\n"), "\n")
	if len(lines) != len(m.Artifacts) {
		t.Fatalf("Sums() has %d lines, want %d", len(lines), len(m.Artifacts))
	}
	prev := ""
	for _, line := range lines {
		sum, name, ok := strings.Cut(line, "  ")
		if !ok {
			t.Fatalf("line %q is not in \"<digest>  <file>\" form", line)
		}
		if len(sum) != 64 {
			t.Errorf("line %q carries a %d-character digest", line, len(sum))
		}
		if name <= prev {
			t.Errorf("Sums() is not ordered by file name: %q follows %q", name, prev)
		}
		prev = name
		// Every named file must be an artifact of this manifest.
		found := false
		for _, a := range m.Artifacts {
			if a.File == name && a.SHA256 == sum {
				found = true
			}
		}
		if !found {
			t.Errorf("line %q does not match any artifact in the manifest", line)
		}
	}
}

func TestT39EncodeIsCanonicalAndDecodeRoundTrips(t *testing.T) {
	m, _ := t39Package(t, t39Stage(t))
	first, err := m.Encode()
	if err != nil {
		t.Fatalf("encoding: %v", err)
	}
	second, err := m.Encode()
	if err != nil {
		t.Fatalf("encoding again: %v", err)
	}
	if !bytes.Equal(first, second) {
		t.Error("Encode is not deterministic")
	}
	if first[len(first)-1] != '\n' {
		t.Error("the manifest document has no trailing newline")
	}
	if !bytes.Contains(first, []byte(`"schema_version": "1"`)) {
		t.Errorf("the manifest does not record its schema version: %s", first)
	}
	// Artifacts are emitted in GOOS/GOARCH order regardless of input order.
	shuffled := m
	shuffled.Artifacts = append([]Artifact(nil), m.Artifacts...)
	shuffled.Artifacts[0], shuffled.Artifacts[3] = shuffled.Artifacts[3], shuffled.Artifacts[0]
	other, err := shuffled.Encode()
	if err != nil {
		t.Fatalf("encoding the shuffled manifest: %v", err)
	}
	if !bytes.Equal(first, other) {
		t.Error("Encode does not sort artifacts, so the document depends on input order")
	}
	back, err := Decode(first)
	if err != nil {
		t.Fatalf("decoding: %v", err)
	}
	if back.Version != m.Version || len(back.Artifacts) != len(m.Artifacts) {
		t.Errorf("round trip changed the manifest: %+v", back)
	}
}

func TestT39DecodeRejectsADocumentThatIsNotAManifest(t *testing.T) {
	if _, err := Decode([]byte("{not json")); err == nil {
		t.Error("Decode accepted a malformed document")
	}
	if _, err := Decode([]byte(`{"schema_version":"1"}`)); err != nil {
		t.Errorf("Decode refused a well-formed but incomplete document: %v", err)
	}
}

func TestT39ReadManifestReportsAMissingDocument(t *testing.T) {
	if _, err := ReadManifest(t.TempDir()); !errors.Is(err, ErrMissingArtifact) {
		t.Errorf("ReadManifest on an empty directory returned %v, want ErrMissingArtifact", err)
	}
}

// ---------------------------------------------------------------------------
// Release notes from the changelog
// ---------------------------------------------------------------------------

func TestT39NotesExtractTheSectionForOneVersion(t *testing.T) {
	changelog := []byte("# Changelog\n\n" +
		"## [Unreleased]\n\n### Added\n\n- something new\n\n" +
		"## [1.4.2] - 2026-12-15\n\n" +
		"### Added\n\n- release contract\n\n" +
		"### Fixed\n\n- a matching bug\n\n" +
		"## [1.4.1] - 2026-11-01\n\n### Fixed\n\n- an older fix\n")

	got, err := Notes(changelog, mustVersion(t, "1.4.2"))
	if err != nil {
		t.Fatalf("Notes: %v", err)
	}
	for _, want := range []string{"### Added", "- release contract", "### Fixed", "- a matching bug"} {
		if !strings.Contains(got, want) {
			t.Errorf("the notes for 1.4.2 do not contain %q:\n%s", want, got)
		}
	}
	// The section stops at the next release heading and never bleeds upwards.
	if strings.Contains(got, "1.4.1") || strings.Contains(got, "an older fix") {
		t.Errorf("the notes for 1.4.2 include the 1.4.1 section:\n%s", got)
	}
	if strings.Contains(got, "Unreleased") || strings.Contains(got, "something new") {
		t.Errorf("the notes for 1.4.2 include the Unreleased section:\n%s", got)
	}
	if !strings.HasSuffix(got, "\n") {
		t.Error("the notes have no trailing newline")
	}
}

func TestT39NotesMatchTheVersionNotAPrefix(t *testing.T) {
	changelog := []byte("## [1.4.2] - 2026-12-15\n\n- the release\n\n## [1.4.20] - 2026-12-20\n\n- a later one\n")
	got, err := Notes(changelog, mustVersion(t, "1.4.2"))
	if err != nil {
		t.Fatalf("Notes: %v", err)
	}
	if strings.Contains(got, "a later one") {
		t.Errorf("Notes matched 1.4.20 while looking for 1.4.2:\n%s", got)
	}
	if !strings.Contains(got, "the release") {
		t.Errorf("Notes missed the 1.4.2 section:\n%s", got)
	}
}

func TestT39NotesRefuseAVersionThatWasNeverReleased(t *testing.T) {
	changelog := []byte("## [Unreleased]\n\n- pending\n\n## [1.4.1] - 2026-11-01\n\n- shipped\n")
	_, err := Notes(changelog, mustVersion(t, "1.4.2"))
	if !errors.Is(err, ErrVersionNotReleased) {
		t.Fatalf("Notes on an unreleased version returned %v, want ErrVersionNotReleased", err)
	}
	if !strings.Contains(err.Error(), "1.4.2") {
		t.Errorf("the error does not name the version: %v", err)
	}
	// An empty changelog is the same failure, not a crash.
	if _, err := Notes(nil, mustVersion(t, "1.4.2")); !errors.Is(err, ErrVersionNotReleased) {
		t.Errorf("Notes on an empty changelog returned %v, want ErrVersionNotReleased", err)
	}
}

func TestT39TheShippedChangelogHasTheSectionsTheToolingExpects(t *testing.T) {
	// The real changelog must satisfy the tooling: an Unreleased section for
	// pending work, and the Keep a Changelog heading shape Notes parses.
	body, err := os.ReadFile(filepath.Join("..", "..", "CHANGELOG.md")) // #nosec G304 -- repository document
	if err != nil {
		t.Fatalf("reading CHANGELOG.md: %v", err)
	}
	text := string(body)
	if !strings.Contains(text, Unreleased) {
		t.Errorf("CHANGELOG.md has no %q section", Unreleased)
	}
	if !strings.Contains(text, "## [Unreleased]") {
		t.Error("CHANGELOG.md does not follow the Keep a Changelog heading shape")
	}
	// Every released section must name a version the tooling can parse.
	for _, line := range strings.Split(text, "\n") {
		if !strings.HasPrefix(line, "## [") {
			continue
		}
		version := strings.TrimSuffix(strings.TrimPrefix(line, "## ["), "]")
		if version == "Unreleased" {
			continue
		}
		if _, err := ParseVersion(version); err != nil {
			t.Errorf("CHANGELOG.md heading %q is not a parsable version: %v", line, err)
		}
	}
}

// ---------------------------------------------------------------------------
// The contract constants must match the repository they describe
// ---------------------------------------------------------------------------

func TestT39ContractSchemaVersionNamesARealSchemaDirectory(t *testing.T) {
	entries, err := os.ReadDir(filepath.Join("..", "..", "schemas")) // #nosec G304 -- repository document
	if err != nil {
		t.Fatalf("reading schemas/: %v", err)
	}
	found := false
	for _, e := range entries {
		if e.Name() == ContractSchemaVersion {
			found = true
		}
	}
	if !found {
		t.Errorf("ContractSchemaVersion is %q but schemas/ has no such directory", ContractSchemaVersion)
	}
}

func TestT39BinaryNameIsTheCommandTheBundlesShip(t *testing.T) {
	// The bundle carries the CLI under this exact name, and the CLI must exist.
	if _, err := os.Stat(filepath.Join("..", "..", "cmd", BinaryName)); err != nil {
		t.Errorf("cmd/%s does not exist, but bundles ship a binary under that name: %v", BinaryName, err)
	}
}

func TestT39ProjectIsTheLastElementOfTheModulePath(t *testing.T) {
	goMod, err := os.ReadFile(filepath.Join("..", "..", "go.mod")) // #nosec G304 -- repository document
	if err != nil {
		t.Fatalf("reading go.mod: %v", err)
	}
	for _, line := range strings.Split(string(goMod), "\n") {
		name, path, ok := strings.Cut(line, " ")
		if !ok || strings.TrimSpace(name) != "module" {
			continue
		}
		path = strings.Trim(strings.TrimSpace(path), "`\"")
		if !strings.HasSuffix(path, "/"+Project) {
			t.Errorf("go.mod module %q does not end in %q", path, Project)
		}
		return
	}
	t.Error("go.mod has no module line")
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func mustVersion(t *testing.T, s string) Version {
	t.Helper()
	v, err := ParseVersion(s)
	if err != nil {
		t.Fatalf("parsing %q: %v", s, err)
	}
	return v
}

func t39Append(t *testing.T, path, s string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("opening %s: %v", path, err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteString(s); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
}

func t39Write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
}
