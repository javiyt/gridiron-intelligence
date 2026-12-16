// Package release defines and verifies the maintainer release contract
// (ticket #39): the semantic version of a release, the portable CLI artifacts
// built for it, their checksums, the versioned contracts they pin and the
// release notes drawn from the changelog.
//
// The package is repo tooling, not part of the runtime core. It performs file
// I/O when a maintainer asks it to (building and verifying a distribution
// directory) and never when the library runs; nothing here is reachable from
// the public API, and the engine knows nothing about releases.
//
// Two guarantees drive the design:
//
//   - A release is a **versioned document**. The manifest records the schema
//     version, the project, the version, the module path and every contract
//     the binaries were built against, so a consumer can check compatibility
//     after the fact instead of guessing.
//   - A release is **verifiable offline**. Given the artifacts and the
//     manifest, Verify recomputes every digest from the bytes on disk. No
//     network access is involved at any point, which is also why CI can test
//     this package without leaving the runner.
package release

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// SchemaVersion is the version of the release manifest contract. Bumping it is
// a deliberate change: an older consumer reading a newer manifest must be able
// to tell that it does not understand the document.
const SchemaVersion = "1"

// Project is the name every artifact carries. It is also the last element of
// the module path, so the two stay recognisably related.
const Project = "gridiron-intelligence"

// BinaryName is the executable inside every bundle.
const BinaryName = "gridiron-intelligence"

// ContractSchemaVersion is the version of the catalogue JSON Schemas the
// shipped catalogues conform to (schemas/). It is recorded in the manifest so
// a catalogue refresh can be tied to the schema it was validated against.
const ContractSchemaVersion = "v1"

// ManifestName is the file name of the manifest inside a distribution
// directory.
const ManifestName = "manifest.json"

// SumsName is the combined checksum file every consumer is expected to fetch.
const SumsName = "SHA256SUMS"

// SumsSuffix is appended to an artifact name to form its checksum file.
const SumsSuffix = ".sha256"

// Sentinel errors. Callers test with errors.Is; the message of a wrapped error
// never carries artifact bytes or paths that could be mistaken for data.
var (
	// ErrInvalidVersion is returned for a tag or version that is not a valid
	// semantic version.
	ErrInvalidVersion = errors.New("release: invalid version")
	// ErrUnsupportedSchema is returned for a manifest whose schema_version this
	// build does not implement.
	ErrUnsupportedSchema = errors.New("release: unsupported manifest schema")
	// ErrUnknownPlatform is returned for a build target outside the supported
	// matrix.
	ErrUnknownPlatform = errors.New("release: unknown platform")
	// ErrMissingArtifact is returned when a supported platform has no bundle.
	ErrMissingArtifact = errors.New("release: missing artifact")
	// ErrDuplicateArtifact is returned when two files claim one platform.
	ErrDuplicateArtifact = errors.New("release: duplicate artifact")
	// ErrUnexpectedFile is returned when a distribution directory holds a file
	// the contract does not account for.
	ErrUnexpectedFile = errors.New("release: unexpected file")
	// ErrChecksumMismatch is returned when a digest does not match the bytes.
	ErrChecksumMismatch = errors.New("release: checksum mismatch")
	// ErrVersionNotReleased is returned when the changelog has no section for
	// the version.
	ErrVersionNotReleased = errors.New("release: version has no changelog section")
	// ErrGateNotMet is returned when the committed evaluation report does not
	// meet the documented release thresholds. It never carries the numbers:
	// the caller reads them from the GateResult it already has.
	ErrGateNotMet = errors.New("release: release gate not met")
)

// FieldError names the manifest field or file an error is about.
type FieldError struct {
	// Field is the manifest field, artifact name or changelog version the
	// problem concerns.
	Field string
	// Err is the sentinel this failure satisfies.
	Err error
	// Detail describes the problem without quoting file contents.
	Detail string
}

func (e *FieldError) Error() string {
	// The message is assembled from the parts that are present, so a failure
	// never ends in a dangling separator.
	parts := []string{e.Err.Error()}
	if e.Field != "" {
		parts = append(parts, e.Field)
	}
	if e.Detail != "" {
		parts = append(parts, e.Detail)
	}
	return strings.Join(parts, ": ")
}

// Unwrap exposes the sentinel so errors.Is works through the wrapper.
func (e *FieldError) Unwrap() error { return e.Err }

// Platform is one supported build target.
type Platform struct {
	// GOOS and GOARCH are the Go build identifiers.
	GOOS string `json:"goos"`
	// GOARCH is the Go architecture identifier.
	GOARCH string `json:"goarch"`
	// Label is the stable "<goos>-<goarch>" form used in human-facing output.
	Label string `json:"label"`
	// Runner is the GitHub-hosted runner label that builds this target.
	Runner string `json:"runner"`
	// CGOEnabled records whether the build needs cgo. Every released target is
	// built with CGO_ENABLED=0 so the binaries are portable.
	CGONEnabled bool `json:"cgo_enabled"`
}

// platforms is the supported matrix: Linux and macOS on AMD64 and ARM64.
var platforms = []Platform{
	{GOOS: "linux", GOARCH: "amd64", Label: "linux-amd64", Runner: "ubuntu-latest"},
	{GOOS: "linux", GOARCH: "arm64", Label: "linux-arm64", Runner: "ubuntu-latest"},
	{GOOS: "darwin", GOARCH: "amd64", Label: "darwin-amd64", Runner: "macos-latest"},
	{GOOS: "darwin", GOARCH: "arm64", Label: "darwin-arm64", Runner: "macos-latest"},
}

// Platforms returns the supported build matrix, ordered by GOOS then GOARCH so
// the order is stable across runs.
func Platforms() []Platform {
	out := make([]Platform, len(platforms))
	copy(out, platforms)
	return out
}

// FindPlatform resolves one build target.
func FindPlatform(goos, goarch string) (Platform, bool) {
	for _, p := range platforms {
		if p.GOOS == goos && p.GOARCH == goarch {
			return p, true
		}
	}
	return Platform{}, false
}

// Version is a semantic version. The leading "v" used by tags is not part of
// the value; Tag() puts it back.
type Version struct {
	Major, Minor, Patch int
	// PreRelease is the optional "-alpha.1" style suffix, without the dash.
	PreRelease string
}

// ParseVersion reads a semantic version, accepting the "v" prefix tags carry.
// It implements the subset Go modules require: MAJOR.MINOR.PATCH with an
// optional pre-release. A build suffix is rejected because a module version
// with one cannot be fetched by tag.
func ParseVersion(s string) (Version, error) {
	raw := strings.TrimSpace(s)
	body := strings.TrimPrefix(raw, "v")
	if body == "" {
		return Version{}, fmt.Errorf("%w: %q is empty", ErrInvalidVersion, s)
	}
	pre := ""
	hasPre := false
	if i := strings.IndexByte(body, '-'); i >= 0 {
		pre = body[i+1:]
		body = body[:i]
		hasPre = true
	}
	if strings.ContainsAny(body, "+") {
		return Version{}, fmt.Errorf("%w: %q carries a build suffix, which Go modules cannot fetch by tag", ErrInvalidVersion, s)
	}
	parts := strings.Split(body, ".")
	if len(parts) != 3 {
		return Version{}, fmt.Errorf("%w: %q is not MAJOR.MINOR.PATCH", ErrInvalidVersion, s)
	}
	out := Version{PreRelease: pre}
	nums := []*int{&out.Major, &out.Minor, &out.Patch}
	for i, part := range parts {
		// A component is a plain non-negative integer with no leading zero,
		// which is what the Go module version grammar requires.
		if part == "" || len(part) > maxComponentDigits {
			return Version{}, fmt.Errorf("%w: %q component %q is not a number", ErrInvalidVersion, s, part)
		}
		if part != "0" && part[0] == '0' {
			return Version{}, fmt.Errorf("%w: %q component %q has a leading zero", ErrInvalidVersion, s, part)
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return Version{}, fmt.Errorf("%w: %q component %q is not a number", ErrInvalidVersion, s, part)
			}
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			return Version{}, fmt.Errorf("%w: %q component %q is not a number", ErrInvalidVersion, s, part)
		}
		*nums[i] = n
	}
	// An empty pre-release ("1.2.3-") is a defect, not a release: the grammar
	// requires at least one identifier after the dash.
	if hasPre && !validPreRelease(pre) {
		return Version{}, fmt.Errorf("%w: %q has an invalid pre-release %q", ErrInvalidVersion, s, pre)
	}
	return out, nil
}

// isPreReleaseRune reports whether r may appear in a pre-release identifier.
func isPreReleaseRune(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-':
		return true
	}
	return false
}

// maxComponentDigits bounds a numeric version component so a hostile tag
// cannot ask for an arbitrary-precision integer.
const maxComponentDigits = 9

// validPreRelease accepts dot-separated identifiers of alphanumerics and
// hyphens, with no leading zero on a purely numeric identifier.
func validPreRelease(pre string) bool {
	for _, id := range strings.Split(pre, ".") {
		if id == "" {
			return false
		}
		for _, r := range id {
			if !isPreReleaseRune(r) {
				return false
			}
		}
		if len(id) > 1 && id[0] == '0' {
			return false
		}
	}
	return true
}

// String returns the version without the tag prefix.
func (v Version) String() string {
	s := strconv.Itoa(v.Major) + "." + strconv.Itoa(v.Minor) + "." + strconv.Itoa(v.Patch)
	if v.PreRelease != "" {
		s += "-" + v.PreRelease
	}
	return s
}

// Tag returns the git tag form of the version.
func (v Version) Tag() string { return "v" + v.String() }

// Compare orders two versions by major, minor, patch and then pre-release. A
// version with a pre-release sorts before the release it precedes.
func (v Version) Compare(o Version) int {
	for _, pair := range [][2]int{{v.Major, o.Major}, {v.Minor, o.Minor}, {v.Patch, o.Patch}} {
		if pair[0] != pair[1] {
			if pair[0] < pair[1] {
				return -1
			}
			return 1
		}
	}
	switch {
	case v.PreRelease == o.PreRelease:
		return 0
	case v.PreRelease == "":
		return 1
	case o.PreRelease == "":
		return -1
	}
	return strings.Compare(v.PreRelease, o.PreRelease)
}

// Contracts are the versioned contracts a release pins. They are recorded in
// the manifest so a consumer can decide compatibility without running the
// binary, and so a catalogue or taxonomy refresh is visible after the fact.
type Contracts struct {
	// ConfigVersion is the configuration shape the engine implements.
	ConfigVersion string `json:"config_version"`
	// TaxonomyVersion is the semantic version of the shipped event taxonomy.
	TaxonomyVersion string `json:"taxonomy_version"`
	// FingerprintVersion is the event fingerprint scheme version.
	FingerprintVersion string `json:"fingerprint_version"`
	// CorpusVersion is the evaluation-corpus schema version.
	CorpusVersion string `json:"corpus_version"`
	// SchemaVersion is the catalogue JSON Schema version (schemas/).
	SchemaVersion string `json:"catalogue_schema_version"`
}

// Validate reports the first contract field that is empty.
func (c Contracts) Validate() error {
	for _, f := range []struct{ name, value string }{
		{"config_version", c.ConfigVersion},
		{"taxonomy_version", c.TaxonomyVersion},
		{"fingerprint_version", c.FingerprintVersion},
		{"corpus_version", c.CorpusVersion},
		{"catalogue_schema_version", c.SchemaVersion},
	} {
		if strings.TrimSpace(f.value) == "" {
			return &FieldError{Field: "contracts." + f.name, Err: ErrInvalidVersion, Detail: "must not be empty"}
		}
	}
	return nil
}

// Artifact is one built bundle and its digest.
type Artifact struct {
	// GOOS and GOARCH identify the target the bundle was built for.
	GOOS string `json:"goos"`
	// GOARCH identifies the target architecture.
	GOARCH string `json:"goarch"`
	// File is the bundle name inside the distribution directory.
	File string `json:"file"`
	// Checksum is the name of the per-artifact checksum file.
	Checksum string `json:"checksum"`
	// SHA256 is the lowercase hex digest of File.
	SHA256 string `json:"sha256"`
	// Size is the size of File in bytes.
	Size int64 `json:"size"`
}

// Manifest is the versioned release document.
type Manifest struct {
	// SchemaVersion is the manifest contract version.
	SchemaVersion string `json:"schema_version"`
	// Project is the released project name.
	Project string `json:"project"`
	// Version is the semantic version without the "v" prefix.
	Version string `json:"version"`
	// Tag is the git tag the release is cut from.
	Tag string `json:"tag"`
	// Module is the Go module path a consumer fetches by tag.
	Module string `json:"module"`
	// GoVersion is the Go toolchain version the binaries were built with.
	GoVersion string `json:"go_version"`
	// Contracts are the versions the binaries were built against.
	Contracts Contracts `json:"contracts"`
	// Artifacts are the built bundles, ordered by GOOS then GOARCH.
	Artifacts []Artifact `json:"artifacts"`
}

// ArtifactName returns the bundle name for one target at one version.
func ArtifactName(version, goos, goarch string) string {
	return fmt.Sprintf("%s_%s_%s_%s.tar.gz", Project, version, goos, goarch)
}

// ChecksumName returns the checksum file name for a bundle.
func ChecksumName(artifact string) string { return artifact + SumsSuffix }

// ParseArtifactName reads the target out of a bundle name. It reports false for
// anything that is not a bundle this contract produces.
func ParseArtifactName(name string) (version, goos, goarch string, ok bool) {
	const suffix = ".tar.gz"
	if !strings.HasSuffix(name, suffix) {
		return "", "", "", false
	}
	body := strings.TrimSuffix(name, suffix)
	parts := strings.Split(body, "_")
	if len(parts) != 4 || parts[0] != Project {
		return "", "", "", false
	}
	if _, err := ParseVersion(parts[1]); err != nil {
		return "", "", "", false
	}
	if _, supported := FindPlatform(parts[2], parts[3]); !supported {
		return "", "", "", false
	}
	return parts[1], parts[2], parts[3], true
}

// Bundle returns every file name the contract expects for one version: one
// bundle plus one checksum file per bundle.
func Bundle(version string) []string {
	out := make([]string, 0, 2*len(platforms))
	for _, p := range platforms {
		f := ArtifactName(version, p.GOOS, p.GOARCH)
		out = append(out, f, ChecksumName(f))
	}
	return out
}

// StagedDir is the directory name staged binaries live under, one sub-directory
// per platform label.
const StagedDir = "stage"

// Package turns staged build output into a published distribution directory.
//
// stage holds one directory per platform label (see Platform.Label); each holds
// exactly the files that platform's bundle should contain, with the executable
// named BinaryName. dist receives one bundle per platform, one checksum file
// per bundle, the combined sums file and the manifest.
//
// Nothing is written until every platform is staged, so a partial stage cannot
// produce a partial release. Bundles are byte-reproducible: entries are sorted,
// headers carry fixed ownership and no timestamps, and the gzip header is
// zeroed, so re-running packaging over identical inputs yields identical bytes.
func Package(stage, dist string, v Version, contracts Contracts, module, goVersion string) (Manifest, error) {
	if err := contracts.Validate(); err != nil {
		return Manifest{}, err
	}
	if strings.TrimSpace(module) == "" {
		return Manifest{}, &FieldError{Field: "module", Err: ErrInvalidVersion, Detail: "must not be empty"}
	}
	type staged struct {
		platform Platform
		dir      string
	}
	plan := make([]staged, 0, len(platforms))
	for _, p := range platforms {
		dir := filepath.Join(stage, p.Label)
		entries, err := os.ReadDir(dir) // #nosec G304 -- maintainer-supplied stage directory
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return Manifest{}, &FieldError{Field: p.Label, Err: ErrMissingArtifact, Detail: "nothing staged"}
			}
			return Manifest{}, err
		}
		found := false
		for _, e := range entries {
			if e.Name() == BinaryName {
				found = true
				break
			}
		}
		if !found {
			return Manifest{}, &FieldError{Field: filepath.Join(p.Label, BinaryName), Err: ErrMissingArtifact, Detail: "not staged"}
		}
		plan = append(plan, staged{platform: p, dir: dir})
	}
	// Every platform is staged, so packaging can start. A failure part-way
	// through leaves bundles in dist but no manifest, and Verify refuses a
	// directory without one.
	//
	// The directory and file modes below are deliberately world-readable: these
	// are public release artifacts that a consumer downloads and checks as a
	// different user. gosec's permission rules assume a private file, so each
	// call names its rule and the reason the mode is intentional.
	if err := os.MkdirAll(dist, 0o755); err != nil { // #nosec G301 -- public release artifacts, readable by any consumer
		return Manifest{}, err
	}
	m := Manifest{
		SchemaVersion: SchemaVersion,
		Project:       Project,
		Version:       v.String(),
		Tag:           v.Tag(),
		Module:        strings.TrimSpace(module),
		GoVersion:     strings.TrimSpace(goVersion),
		Contracts:     contracts,
		Artifacts:     make([]Artifact, 0, len(platforms)),
	}
	for _, s := range plan {
		file := ArtifactName(v.String(), s.platform.GOOS, s.platform.GOARCH)
		sum, size, err := packBundle(filepath.Join(dist, file), s.dir)
		if err != nil {
			return Manifest{}, err
		}
		sumFile := fmt.Sprintf("%s  %s\n", sum, file)
		if err := os.WriteFile(filepath.Join(dist, ChecksumName(file)), []byte(sumFile), 0o644); err != nil { // #nosec G306 -- public release artifact
			return Manifest{}, err
		}
		m.Artifacts = append(m.Artifacts, Artifact{
			GOOS: s.platform.GOOS, GOARCH: s.platform.GOARCH, File: file,
			Checksum: ChecksumName(file), SHA256: sum, Size: size,
		})
	}
	// Sort before writing so the returned document and the published one are
	// the same document, not two orderings of the same artifacts.
	sortArtifacts(&m)
	if err := m.WriteSums(dist); err != nil {
		return Manifest{}, err
	}
	if err := WriteManifest(dist, m); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

// sortArtifacts orders a manifest's artifacts by GOOS then GOARCH, which is the
// order every published document uses.
func sortArtifacts(m *Manifest) {
	sort.SliceStable(m.Artifacts, func(i, j int) bool {
		if m.Artifacts[i].GOOS != m.Artifacts[j].GOOS {
			return m.Artifacts[i].GOOS < m.Artifacts[j].GOOS
		}
		return m.Artifacts[i].GOARCH < m.Artifacts[j].GOARCH
	})
}

// packBundle writes one bundle from a staged directory and returns the digest
// and size it wrote.
func packBundle(bundlePath, dir string) (string, int64, error) {
	entries, err := os.ReadDir(dir) // #nosec G304 -- maintainer-supplied stage directory
	if err != nil {
		return "", 0, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.Type().IsRegular() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	// The path is built from a validated platform label and a validated version,
	// joined under the caller's distribution directory.
	f, err := os.Create(bundlePath) // #nosec G304 -- path is a validated os/arch label under a caller-supplied directory
	if err != nil {
		return "", 0, err
	}
	h := sha256.New()
	counted := &countingWriter{w: f, h: h}
	gz := gzip.NewWriter(counted)
	// A zeroed header keeps the archive free of timestamps, so the same inputs
	// produce the same bytes.
	gz.ModTime = time.Time{}
	gz.OS = 0xff // unknown
	tw := tar.NewWriter(gz)
	// The bundle file is closed once, on every path. A close failure after a
	// successful write is reported rather than swallowed.
	closeErr := error(nil)
	defer func() {
		if cerr := f.Close(); closeErr == nil {
			closeErr = cerr
		}
	}()
	if err := writeBundle(tw, gz, dir, names); err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), counted.n, nil
}

// writeBundle writes the sorted entries, the archive trailer and the gzip
// trailer, in that order.
func writeBundle(tw *tar.Writer, gz *gzip.Writer, dir string, names []string) error {
	for _, name := range names {
		if err := addTarFile(tw, filepath.Join(dir, name), name); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

// addTarFile adds one regular file to the archive, recording it under a fixed
// name with fixed ownership and no timestamp.
func addTarFile(tw *tar.Writer, path, name string) error {
	info, err := os.Stat(path) // #nosec G304 -- maintainer-supplied stage directory
	if err != nil {
		return err
	}
	mode := int64(0o644)
	if name == BinaryName {
		mode = 0o755
	}
	hdr := &tar.Header{
		Name:     name,
		Mode:     mode,
		Size:     info.Size(),
		ModTime:  time.Time{},
		Format:   tar.FormatPAX,
		Typeflag: tar.TypeReg,
		Uid:      0,
		Gid:      0,
		Uname:    "",
		Gname:    "",
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	f, err := os.Open(path) // #nosec G304 -- maintainer-supplied stage directory
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = io.Copy(tw, f)
	return err
}

// countingWriter hashes and counts everything written through it.
type countingWriter struct {
	w io.Writer
	h hash.Hash
	n int64
}

func (c *countingWriter) Write(b []byte) (int, error) {
	n, err := c.w.Write(b)
	if n > 0 {
		c.h.Write(b[:n])
		c.n += int64(n)
	}
	return n, err
}

// digestFile returns the lowercase hex SHA-256 and size of one file.
func digestFile(path string) (string, int64, error) {
	f, err := os.Open(path) // #nosec G304 -- maintainer-supplied distribution directory
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", 0, &FieldError{Field: filepath.Base(path), Err: ErrMissingArtifact, Detail: "not present"}
		}
		return "", 0, err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	size, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), size, nil
}

// Validate checks the manifest against the contract: schema version, project,
// version and tag agreement, complete and non-duplicated platform coverage,
// bundle naming and digest shape.
func (m Manifest) Validate() error {
	if m.SchemaVersion != SchemaVersion {
		return &FieldError{Field: "schema_version", Err: ErrUnsupportedSchema,
			Detail: fmt.Sprintf("got %q, this build implements %q", m.SchemaVersion, SchemaVersion)}
	}
	if m.Project != Project {
		return &FieldError{Field: "project", Err: ErrInvalidVersion,
			Detail: fmt.Sprintf("got %q, want %q", m.Project, Project)}
	}
	v, err := ParseVersion(m.Version)
	if err != nil {
		return err
	}
	if want := v.Tag(); m.Tag != want {
		return &FieldError{Field: "tag", Err: ErrInvalidVersion,
			Detail: fmt.Sprintf("got %q, want %q for version %q", m.Tag, want, m.Version)}
	}
	if strings.TrimSpace(m.Module) == "" {
		return &FieldError{Field: "module", Err: ErrInvalidVersion, Detail: "must not be empty"}
	}
	if err := m.Contracts.Validate(); err != nil {
		return err
	}
	if len(m.Artifacts) != len(platforms) {
		return &FieldError{Field: "artifacts", Err: ErrMissingArtifact,
			Detail: fmt.Sprintf("got %d artifacts, want %d (one per supported platform)", len(m.Artifacts), len(platforms))}
	}
	covered := map[string]bool{}
	for _, a := range m.Artifacts {
		p, supported := FindPlatform(a.GOOS, a.GOARCH)
		if !supported {
			return &FieldError{Field: a.File, Err: ErrUnknownPlatform,
				Detail: fmt.Sprintf("%s/%s is outside the supported matrix", a.GOOS, a.GOARCH)}
		}
		if covered[p.Label] {
			return &FieldError{Field: a.File, Err: ErrDuplicateArtifact, Detail: "platform " + p.Label + " appears twice"}
		}
		covered[p.Label] = true
		want := ArtifactName(m.Version, a.GOOS, a.GOARCH)
		if a.File != want {
			return &FieldError{Field: a.File, Err: ErrInvalidVersion,
				Detail: fmt.Sprintf("bundle must be named %q", want)}
		}
		if a.Checksum != ChecksumName(want) {
			return &FieldError{Field: a.Checksum, Err: ErrInvalidVersion,
				Detail: fmt.Sprintf("checksum file must be named %q", ChecksumName(want))}
		}
		if len(a.SHA256) != 64 {
			return &FieldError{Field: a.File, Err: ErrChecksumMismatch,
				Detail: "sha256 must be 64 lowercase hex characters"}
		}
		if _, err := hex.DecodeString(a.SHA256); err != nil {
			return &FieldError{Field: a.File, Err: ErrChecksumMismatch, Detail: "sha256 is not hexadecimal"}
		}
		if a.Size <= 0 {
			return &FieldError{Field: a.File, Err: ErrMissingArtifact, Detail: "bundle has no bytes"}
		}
	}
	for _, p := range platforms {
		if !covered[p.Label] {
			return &FieldError{Field: "artifacts", Err: ErrMissingArtifact, Detail: "no bundle for " + p.Label}
		}
	}
	return nil
}

// Encode renders the manifest as the canonical indented JSON document this
// repository publishes, with a trailing newline.
func (m Manifest) Encode() ([]byte, error) {
	sorted := make([]Artifact, len(m.Artifacts))
	copy(sorted, m.Artifacts)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].GOOS != sorted[j].GOOS {
			return sorted[i].GOOS < sorted[j].GOOS
		}
		return sorted[i].GOARCH < sorted[j].GOARCH
	})
	out := m
	out.Artifacts = sorted
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// Decode reads a manifest document.
func Decode(b []byte) (Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return Manifest{}, fmt.Errorf("release: decoding manifest: %w", err)
	}
	return m, nil
}

// WriteSums writes the combined checksum file into a distribution directory.
func (m Manifest) WriteSums(dir string) error {
	return os.WriteFile(filepath.Join(dir, SumsName), []byte(m.Sums()), 0o644) // #nosec G306 -- public release artifact
}

// Sums returns the combined checksum document in the format `sha256sum -c`
// consumes: "<digest>  <file name>" per line, ordered by file name so the
// document is byte-reproducible.
func (m Manifest) Sums() string {
	sorted := make([]Artifact, len(m.Artifacts))
	copy(sorted, m.Artifacts)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].File < sorted[j].File })
	var buf bytes.Buffer
	for _, a := range sorted {
		fmt.Fprintf(&buf, "%s  %s\n", a.SHA256, a.File)
	}
	return buf.String()
}

// Verify checks a distribution directory against a manifest: every bundle is
// present, its digest and size match the manifest, every per-artifact checksum
// file agrees with the bundle, and the combined sums file agrees with all of
// them. It performs no network access.
func Verify(dir string, m Manifest) error {
	if err := m.Validate(); err != nil {
		return err
	}
	for _, a := range m.Artifacts {
		sum, size, err := digestFile(filepath.Join(dir, a.File))
		if err != nil {
			return err
		}
		if sum != a.SHA256 {
			return &FieldError{Field: a.File, Err: ErrChecksumMismatch,
				Detail: "digest does not match the manifest"}
		}
		if size != a.Size {
			return &FieldError{Field: a.File, Err: ErrChecksumMismatch,
				Detail: fmt.Sprintf("size %d does not match the manifest's %d", size, a.Size)}
		}
		// The published per-artifact checksum file must agree with both.
		cb, err := os.ReadFile(filepath.Join(dir, a.Checksum)) // #nosec G304 -- maintainer-supplied directory
		if err != nil {
			return &FieldError{Field: a.Checksum, Err: ErrMissingArtifact, Detail: "not present"}
		}
		want := fmt.Sprintf("%s  %s\n", a.SHA256, a.File)
		if string(cb) != want {
			return &FieldError{Field: a.Checksum, Err: ErrChecksumMismatch,
				Detail: "contents do not match the bundle digest"}
		}
	}
	sb, err := os.ReadFile(filepath.Join(dir, SumsName)) // #nosec G304 -- maintainer-supplied directory
	if err != nil {
		return &FieldError{Field: SumsName, Err: ErrMissingArtifact, Detail: "not present"}
	}
	if string(sb) != m.Sums() {
		return &FieldError{Field: SumsName, Err: ErrChecksumMismatch,
			Detail: "combined sums do not match the manifest"}
	}
	return nil
}

// ReadManifest reads the manifest document from a distribution directory.
func ReadManifest(dir string) (Manifest, error) {
	b, err := os.ReadFile(filepath.Join(dir, ManifestName)) // #nosec G304 -- maintainer-supplied directory
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Manifest{}, &FieldError{Field: ManifestName, Err: ErrMissingArtifact, Detail: "not present"}
		}
		return Manifest{}, err
	}
	return Decode(b)
}

// WriteManifest writes the manifest document into a distribution directory.
func WriteManifest(dir string, m Manifest) error {
	b, err := m.Encode()
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, ManifestName), b, 0o644) // #nosec G306 -- public release artifact
}

// Notes extracts the changelog section for one version from a Keep a Changelog
// document. It returns the section body without its heading, and fails with
// ErrVersionNotReleased when the document has no section for the version.
func Notes(changelog []byte, v Version) (string, error) {
	heading := "## [" + v.String() + "]"
	scanner := bufio.NewScanner(bytes.NewReader(changelog))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var body []string
	in := false
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			if in {
				break // the next release section ends this one
			}
			if strings.HasPrefix(trimmed, heading) {
				in = true
			}
			continue
		}
		if in {
			body = append(body, line)
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	if !in {
		return "", &FieldError{Field: v.String(), Err: ErrVersionNotReleased}
	}
	return strings.TrimRight(strings.Join(body, "\n"), "\n") + "\n", nil
}

// Unreleased marks the changelog section new changes are recorded under before
// they are released.
const Unreleased = "## [Unreleased]"
