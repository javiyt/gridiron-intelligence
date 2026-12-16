package apicontract_test

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/apicontract"
)

// updateGolden regenerates the committed contract document. It is off by
// default: a contract that updates itself updates with the code, and stops
// meaning anything.
var updateGolden = flag.Bool("update", false, "rewrite the committed API contract document")

// t40RepoRoot returns the repository root as seen from this package.
func t40RepoRoot(t *testing.T) string {
	t.Helper()
	root := filepath.Clean(filepath.Join("..", ".."))
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("no go.mod at %s: %v", root, err)
	}
	return root
}

// t40GoldenPath returns the committed contract document.
func t40GoldenPath() string {
	return filepath.Join("testdata", apicontract.GoldenName)
}

// t40Analyze extracts the real public surface of the root package.
func t40Analyze(t *testing.T) apicontract.Analysis {
	t.Helper()
	a, err := apicontract.Analyze(t40RepoRoot(t))
	if err != nil {
		t.Fatalf("analyzing the public API: %v", err)
	}
	return a
}

// t40Find returns the surface entry with one name, failing if it is missing.
func t40Find(t *testing.T, a apicontract.Analysis, name string) apicontract.Entry {
	t.Helper()
	for _, e := range a.Surface {
		if e.Name == name {
			return e
		}
	}
	t.Fatalf("%q is missing from the public surface; %d entries were extracted", name, len(a.Surface))
	return apicontract.Entry{}
}

// ---------------------------------------------------------------------------
// The contract document
// ---------------------------------------------------------------------------

// TestT40GoldenSurface is the compatibility gate: the consumer-visible API of
// the root package must be byte-identical to the committed document. Any change
// — a renamed method, a narrowed parameter, a dropped sentinel — fails here
// rather than in a consumer's build.
func TestT40GoldenSurface(t *testing.T) {
	golden, err := os.ReadFile(t40GoldenPath()) // #nosec G304 -- committed contract document
	if err != nil {
		t.Fatalf("reading the committed contract: %v", err)
	}
	a := t40Analyze(t)
	got := a.Surface.Encode()

	if !bytes.Equal(got, golden) {
		t.Fatalf("the public API changed; the contract no longer matches\n"+
			"committed document: %s\n"+
			"regenerate it deliberately if the change is intended:\n"+
			"  go test ./internal/apicontract -run TestT40UpdateGolden -update\n"+
			"and review the diff before committing.\n%s",
			t40GoldenPath(), t40Diff(string(golden), string(got)))
	}
}

// TestT40UpdateGolden rewrites the committed document under -update and proves
// it wrote something, so the flag cannot pass silently while the extractor is
// broken.
func TestT40UpdateGolden(t *testing.T) {
	if !*updateGolden {
		t.Skip("pass -update to rewrite the committed contract document")
	}
	before, err := os.ReadFile(t40GoldenPath()) // #nosec G304 -- committed contract document
	if err != nil {
		t.Fatalf("reading the committed contract: %v", err)
	}
	a := t40Analyze(t)
	if err := apicontract.Write(t40GoldenPath(), a.Surface); err != nil {
		t.Fatalf("writing the contract: %v", err)
	}
	after, err := os.ReadFile(t40GoldenPath()) // #nosec G304 -- committed contract document
	if err != nil {
		t.Fatalf("reading back the contract: %v", err)
	}
	if bytes.Equal(before, after) {
		t.Fatal("-update rewrote nothing: the extractor found the surface the document already records")
	}
	t.Logf("the contract changed; review the diff")
}

// TestT40ContractVersionPinned pins the contract identity. The version is a
// contract version, not a project version: it moves when a consumer has to
// react, and only then.
func TestT40ContractVersionPinned(t *testing.T) {
	if apicontract.ContractVersion != "v1" {
		t.Fatalf("contract version = %q, want v1", apicontract.ContractVersion)
	}
	if apicontract.GoldenName != "api-v1.txt" {
		t.Fatalf("golden name = %q, want api-v1.txt", apicontract.GoldenName)
	}
	if !strings.Contains(string(apicontract.Surface(nil).Encode()), "public API contract v1") {
		t.Fatal("the encoded document does not name the contract version")
	}
}

// TestT40EncodeRoundTrip proves the document is a faithful encoding: reading it
// back yields the same surface, so the gate compares data rather than text a
// reader might misread. The origin package is deliberately not encoded: which
// internal package defines a method is not consumer-visible, so moving one is
// not a breaking change and must not fail the gate.
func TestT40EncodeRoundTrip(t *testing.T) {
	a := t40Analyze(t)
	dir := t.TempDir()
	path := filepath.Join(dir, apicontract.GoldenName)
	if err := apicontract.Write(path, a.Surface); err != nil {
		t.Fatalf("writing the contract: %v", err)
	}
	back, err := apicontract.Read(path)
	if err != nil {
		t.Fatalf("reading the contract back: %v", err)
	}
	if len(back) != len(a.Surface) {
		t.Fatalf("round trip lost entries: wrote %d, read %d", len(a.Surface), len(back))
	}
	for i, want := range a.Surface {
		if back[i].Kind != want.Kind || back[i].Name != want.Name || back[i].Signature != want.Signature {
			t.Fatalf("entry %d differs after a round trip:\n want %+v\n  got %+v", i, want, back[i])
		}
		if back[i].Origin != "" {
			t.Fatalf("entry %d carries origin %q, which the document does not encode", i, back[i].Origin)
		}
	}
}

// TestT40Determinism runs the extraction twice and requires identical output.
// A surface whose order depends on directory order would make the gate flaky
// and the diff unreadable.
func TestT40Determinism(t *testing.T) {
	first := t40Analyze(t).Surface.Encode()
	second := t40Analyze(t).Surface.Encode()
	if !bytes.Equal(first, second) {
		t.Fatal("two extractions of the same tree differ; the surface is not deterministic")
	}
}

// ---------------------------------------------------------------------------
// Why this package exists: the surface go doc cannot show
// ---------------------------------------------------------------------------

// TestT40SurfaceIsWiderThanGoDoc pins the premise of the whole package. The
// root package re-exports internal types as aliases, and tooling that stops at
// the alias never sees the methods behind it. These entries are public API a
// consumer calls every day, and they are exactly the ones an accidental change
// would slip through.
func TestT40SurfaceIsWiderThanGoDoc(t *testing.T) {
	a := t40Analyze(t)

	// Methods reached through an alias: invisible to `go doc . Engine`.
	for _, name := range []string{
		"Engine.Extract",
		"Engine.ExtractContext",
		"Engine.Group",
		"Engine.Match",
		"Engine.Provenance",
		"Engine.Limits",
		"Engine.ConfigVersion",
		"Competition.Valid",
		"ValidationError.Error",
	} {
		t40Find(t, a, name)
	}

	// Interface method sets: a consumer that implements one of these has to
	// match the signatures exactly, so they are contract too.
	for _, name := range []string{
		"CandidateIndex.Add",
		"CandidateIndex.Retrieve",
		"CandidateIndex.Len",
		"ObservedPersonIndex.Record",
		"ObservedPersonIndex.Candidates",
		"ObservedPersonIndex.Resolve",
		"ObservedPersonIndex.Prune",
		"ObservedPersonIndex.Size",
	} {
		entry := t40Find(t, a, name)
		if entry.Kind != apicontract.KindIface {
			t.Fatalf("%s has kind %q, want %q", name, entry.Kind, apicontract.KindIface)
		}
	}

	// An alias must record the package the type really comes from, or the
	// document would say "type Article = Article" and mean nothing.
	article := t40Find(t, a, "Article")
	if !strings.HasSuffix(article.Signature, "/internal/domain.Article") {
		t.Fatalf("Article does not record its origin: %q", article.Signature)
	}
	if article.Origin == "" {
		t.Fatal("Article records no origin package")
	}
}

// TestT40NoUnnameableTypesInSignatures is the check that decides whether the
// facade is usable at all. Every exported signature must name a type a consumer
// can write; a type from an internal package can be held but never named, which
// makes the signature unimplementable and un-overridable outside the module.
func TestT40NoUnnameableTypesInSignatures(t *testing.T) {
	a := t40Analyze(t)
	if len(a.Leaks) != 0 {
		var b strings.Builder
		for _, l := range a.Leaks {
			b.WriteString("  " + l.Entry + " names " + l.Package + "." + l.Type + "\n")
		}
		t.Fatalf("%d exported signature(s) name a type the facade does not re-export:\n%s"+
			"a consumer cannot write those names, so the signature is unusable outside the module",
			len(a.Leaks), b.String())
	}
}

// TestT40LeakDetectionFires proves the leak check in the other direction. A
// check that never fails is indistinguishable from a check that never runs, so
// a synthetic module with a genuine leak must be reported.
func TestT40LeakDetectionFires(t *testing.T) {
	root := t40SyntheticModule(t, "example.com/leaky", `
package gridironintelligence

import (
	"context"

	"example.com/leaky/internal/widget"
)

// Widget is the only re-exported type.
type Widget = widget.Widget

// Build returns an unreachable type: the consumer can hold it but cannot name it.
func Build(w Widget) (widget.Gadget, error) { return widget.Gadget{}, nil }

// Query takes a standard-library type, which a consumer CAN name, so this is
// not a leak.
func Query(ctx context.Context) error { return nil }
`)
	t40WriteFile(t, root, "internal/widget/widget.go", `
package widget

type Widget struct{ ID string }

type Gadget struct{ Serial int }
`)

	a, err := apicontract.Analyze(root)
	if err != nil {
		t.Fatalf("analyzing the synthetic module: %v", err)
	}
	if len(a.Leaks) != 1 {
		t.Fatalf("leaks = %d, want 1: %+v", len(a.Leaks), a.Leaks)
	}
	leak := a.Leaks[0]
	if leak.Type != "Gadget" || !strings.HasSuffix(leak.Package, "/internal/widget") {
		t.Fatalf("reported the wrong leak: %+v", leak)
	}
	if !strings.Contains(t40Find(t, a, "Build").Signature, "Gadget") {
		t.Fatalf("Build does not show the leaking type: %q", t40Find(t, a, "Build").Signature)
	}
}

// TestT40SurfaceHasNoPlatformSensitiveTypes pins the portability claim. The
// contract is documented as building and running on every supported platform,
// and that claim only holds if the public API exposes nothing whose layout or
// ABI depends on the machine: no unsafe pointers, no integer-sized handles, no
// channels (which would make the API goroutine-affine), and no anonymous
// structs or interfaces a consumer could not name or implement.
func TestT40SurfaceHasNoPlatformSensitiveTypes(t *testing.T) {
	a := t40Analyze(t)
	for _, e := range a.Surface {
		for _, forbidden := range []string{"unsafe.", "uintptr", "chan ", "<-chan", "interface{", "struct{"} {
			if strings.Contains(e.Signature, forbidden) {
				t.Errorf("%s exposes %q: %s", e.Name, forbidden, e.Signature)
			}
		}
	}
	// Variadic parameters are allowed and one is intentional; this only records
	// that the check above did not accidentally permit the whole signature.
	variadic := 0
	for _, e := range a.Surface {
		if strings.Contains(e.Signature, "...") {
			variadic++
		}
	}
	if variadic != 1 {
		t.Fatalf("%d signatures use a variadic parameter, want exactly 1 (StoryAdd)", variadic)
	}
}

// ---------------------------------------------------------------------------
// Alias resolution and shape
// ---------------------------------------------------------------------------

// TestT40EveryAliasResolves pins the facade policy: every exported type of the
// root package is an alias of a type in this module's internal tree. That is
// what keeps the implementation free to change while the contract holds.
func TestT40EveryAliasResolves(t *testing.T) {
	root := t40RepoRoot(t)
	module := t40ModulePath(t, root)
	a := t40Analyze(t)

	if len(a.Aliases) == 0 {
		t.Fatal("the facade re-exports no types at all")
	}
	for name, path := range a.Aliases {
		if !strings.HasPrefix(path, module+"/internal/") {
			t.Fatalf("alias %s re-exports %s, which is not under %s/internal/", name, path, module)
		}
	}

	// Every type entry of the facade must be an alias, and must say so.
	aliases := 0
	for _, e := range a.Surface {
		if e.Kind != apicontract.KindType {
			continue
		}
		if !strings.Contains(e.Signature, " = ") {
			t.Fatalf("type %s is not an alias: %q", e.Name, e.Signature)
		}
		aliases++
	}
	if aliases != len(a.Aliases) {
		t.Fatalf("%d type entries but %d recorded aliases", aliases, len(a.Aliases))
	}
}

// TestT40InternalPackagesStayInternal confirms the tooling reads the tree it is
// meant to pin and nothing else: no runtime package may depend on the contract
// extractor, or a build-time tool would end up inside a shipped binary.
func TestT40InternalPackagesStayInternal(t *testing.T) {
	root := t40RepoRoot(t)
	entries, err := os.ReadDir(filepath.Join(root, "internal"))
	if err != nil {
		t.Fatalf("reading internal/: %v", err)
	}
	for _, dir := range entries {
		if !dir.IsDir() || dir.Name() == "apicontract" {
			continue
		}
		files, err := filepath.Glob(filepath.Join(root, "internal", dir.Name(), "*.go"))
		if err != nil {
			t.Fatalf("globbing internal/%s: %v", dir.Name(), err)
		}
		for _, file := range files {
			body, err := os.ReadFile(file) // #nosec G304 -- repository source
			if err != nil {
				t.Fatalf("reading %s: %v", file, err)
			}
			if strings.Contains(string(body), "internal/apicontract") {
				t.Fatalf("%s imports the contract extractor; runtime code must not depend on build-time tooling", file)
			}
		}
	}
}

// TestT40SentinelsAndCodesArePinned lists the values a consumer is allowed to
// compare against. Errors are part of the API: a consumer branches on them, so
// dropping or renaming one is a breaking change even though the signature of
// nothing else moves.
func TestT40SentinelsAndCodesArePinned(t *testing.T) {
	a := t40Analyze(t)

	sentinels := []string{
		"ErrInvalidCompetition", "ErrMissingText", "ErrMissingPublishedAt",
		"ErrInvalidEventDate", "ErrInvalidTimezone", "ErrDuplicateID",
		"ErrInvalidConfig", "ErrUnknownTaxonomy", "ErrIncompatibleTaxonomy",
		"ErrLimitExceeded", "ErrUnsupportedConfigVersion", "ErrDuplicateCorpusID",
		"ErrEmptyArticleID", "ErrUnknownArticle",
	}
	for _, name := range sentinels {
		entry := t40Find(t, a, name)
		if entry.Kind != apicontract.KindVar {
			t.Fatalf("%s has kind %q, want var", name, entry.Kind)
		}
	}

	codes := []string{
		"CodeNoStructuredEvent", "CodeMissingEventDate", "CodeMissingPerson",
		"CodeTeamAliasSuppressed", "CodeUnresolvedTeamReference", "CodeAmbiguousTeamAlias",
		"CodeRuleNotActivated", "CodeNoCandidateEvents", "CodeCandidateWindowRejected",
		"CodeEventConflict", "CodeClusterMerged", "CodePartialRelationship",
	}
	for _, name := range codes {
		entry := t40Find(t, a, name)
		if entry.Kind != apicontract.KindConst {
			t.Fatalf("%s has kind %q, want const", name, entry.Kind)
		}
	}

	if entry := t40Find(t, a, "DiagnosticCodes"); !strings.Contains(entry.Signature, "[]DiagnosticCode") {
		t.Fatalf("DiagnosticCodes has an unexpected signature: %q", entry.Signature)
	}
}

// TestT40ConflictingDeclarationIsReported proves a duplicate exported name is
// surfaced rather than collapsed. A silently shortened surface would read as a
// deletion, and a reader would have no way to tell the two apart.
func TestT40ConflictingDeclarationIsReported(t *testing.T) {
	root := t40SyntheticModule(t, "example.com/dup", `
package gridironintelligence

import "example.com/dup/internal"

// Dup is the re-exported type.
type Dup = internal.Dup
`)
	t40WriteFile(t, root, "internal/dup.go", "package internal\n\ntype Dup struct{}\n")
	// The same exported name declared twice, in two facade files.
	t40WriteFile(t, root, "extra.go", "package gridironintelligence\n\nfunc Dup() int { return 1 }\n")
	t40WriteFile(t, root, "extra2.go", "package gridironintelligence\n\nfunc Dup() string { return \"one\" }\n")

	a, err := apicontract.Analyze(root)
	if err != nil {
		t.Fatalf("analyzing the synthetic module: %v", err)
	}
	conflicts := 0
	for _, e := range a.Surface {
		if strings.Contains(e.Signature, "CONFLICT") {
			conflicts++
		}
	}
	if conflicts != 1 {
		t.Fatalf("conflicts = %d, want 1; surface:\n%s", conflicts, a.Surface.Encode())
	}
	if len(a.Surface) != 3 {
		t.Fatalf("surface has %d entries, want 3 (one type plus both conflicting functions)", len(a.Surface))
	}
}

// TestT40LoneDeclarationIsNotAConflict is the other direction: the conflict
// report must not fire on an ordinary surface.
func TestT40LoneDeclarationIsNotAConflict(t *testing.T) {
	root := t40SyntheticModule(t, "example.com/dup", `
package gridironintelligence

import "example.com/dup/internal"

// Dup is the re-exported type.
type Dup = internal.Dup

// Only is declared once.
func Only() int { return 1 }
`)
	t40WriteFile(t, root, "internal/dup.go", "package internal\n\ntype Dup struct{}\n")

	a, err := apicontract.Analyze(root)
	if err != nil {
		t.Fatalf("analyzing the synthetic module: %v", err)
	}
	for _, e := range a.Surface {
		if strings.Contains(e.Signature, "CONFLICT") {
			t.Fatalf("%q reported as a conflict: %q", e.Name, e.Signature)
		}
	}
}

// ---------------------------------------------------------------------------
// Error handling
// ---------------------------------------------------------------------------

// TestT40RejectsATreeWithoutGoMod checks the extractor fails loudly instead of
// reporting an empty surface, which would look like a clean run.
func TestT40RejectsATreeWithoutGoMod(t *testing.T) {
	dir := t.TempDir()
	t40WriteFile(t, dir, "api.go", "package gridironintelligence\n")
	if _, err := apicontract.Analyze(dir); err == nil {
		t.Fatal("analyzing a tree without go.mod succeeded")
	}
}

// TestT40RejectsAMissingModuleLine checks a go.mod without a module directive
// is an error rather than an empty contract.
func TestT40RejectsAMissingModuleLine(t *testing.T) {
	dir := t.TempDir()
	t40WriteFile(t, dir, "go.mod", "go 1.23\n")
	t40WriteFile(t, dir, "api.go", "package gridironintelligence\n")
	if _, err := apicontract.Analyze(dir); err == nil {
		t.Fatal("analyzing a go.mod with no module line succeeded")
	}
}

// TestT40RejectsAFacadeWithoutThePackage checks the extractor does not silently
// accept a directory holding a differently named package.
func TestT40RejectsAFacadeWithoutThePackage(t *testing.T) {
	dir := t.TempDir()
	t40WriteFile(t, dir, "go.mod", "module example.com/other\n\ngo 1.23\n")
	t40WriteFile(t, dir, "other.go", "package other\n")
	if _, err := apicontract.Analyze(dir); err == nil {
		t.Fatal("analyzing a directory with no facade package succeeded")
	}
}

// TestT40ReadRejectsAMalformedLine checks a corrupted contract document fails
// rather than yielding a shorter surface that would compare equal to nothing.
func TestT40ReadRejectsAMalformedLine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "broken.txt")
	t40WriteFile(t, dir, "broken.txt", "# header\nfunc Broken\n")
	if _, err := apicontract.Read(path); err == nil {
		t.Fatal("reading a document with a malformed entry succeeded")
	}
}

// TestT40RejectsAForeignImportPath checks an alias pointing outside the module
// is refused: the extractor would otherwise render a package it cannot read.
func TestT40RejectsAForeignImportPath(t *testing.T) {
	root := t40SyntheticModule(t, "example.com/foreign", `
package gridironintelligence

import "strings"

// Builder is aliased from a package outside this module.
type Builder = strings.Builder
`)
	t40WriteFile(t, root, "internal/x.go", "package internal\n")

	if _, err := apicontract.Analyze(root); err == nil {
		t.Fatal("analyzing an alias outside the module succeeded")
	}
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// t40ModulePath reads the module path of a tree.
func t40ModulePath(t *testing.T, root string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(root, "go.mod")) // #nosec G304 -- repository document
	if err != nil {
		t.Fatalf("reading go.mod: %v", err)
	}
	for _, line := range strings.Split(string(body), "\n") {
		if name, path, ok := strings.Cut(strings.TrimSpace(line), " "); ok && name == "module" {
			return strings.TrimSpace(path)
		}
	}
	t.Fatalf("go.mod declares no module path")
	return ""
}

// t40SyntheticModule writes a throwaway module with the given module path and
// one facade file.
func t40SyntheticModule(t *testing.T, module, facade string) string {
	t.Helper()
	root := t.TempDir()
	t40WriteFile(t, root, "go.mod", "module "+module+"\n\ngo 1.23\n")
	t40WriteFile(t, root, "api.go", facade)
	return root
}

// t40WriteFile writes one file, creating its directory.
func t40WriteFile(t *testing.T, root, rel, body string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("creating %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
}

// t40Diff renders a minimal line diff so a reviewer sees what moved instead of
// reading two long documents side by side.
func t40Diff(golden, got string) string {
	goldenLines := strings.Split(golden, "\n")
	gotLines := strings.Split(got, "\n")
	longest := len(goldenLines)
	if len(gotLines) > longest {
		longest = len(gotLines)
	}
	var b strings.Builder
	shown := 0
	for i := 0; i < longest; i++ {
		var g, n string
		if i < len(goldenLines) {
			g = goldenLines[i]
		}
		if i < len(gotLines) {
			n = gotLines[i]
		}
		if g == n {
			continue
		}
		b.WriteString("  - " + g + "\n  + " + n + "\n")
		shown++
		if shown == 20 {
			b.WriteString("  ... further differences omitted\n")
			break
		}
	}
	return b.String()
}
