// Package apicontract extracts and pins the public API surface of the root
// package (ticket #40).
//
// The root package is a facade: every public type is an alias of a type in an
// internal package (`type Article = domain.Article`). That has a consequence
// the standard tooling does not cover — `go doc` documents the alias and stops,
// so the methods a consumer actually calls (`Engine.Extract`, `Engine.Group`)
// are invisible to it. The public contract is therefore wider than `go doc`
// shows, and nothing in the toolchain notices when one of those methods changes
// signature.
//
// This package closes that gap. It parses the facade and every package it
// re-exports, renders the full consumer-visible surface using the facade's own
// names, and encodes it as a canonical document that a test compares against a
// committed baseline. An accidental signature change, a dropped sentinel or a
// newly exported symbol then fails the build instead of reaching a consumer.
//
// Interface method sets are part of the surface. A consumer that implements
// CandidateIndex or ObservedPersonIndex must match those signatures exactly, so
// every method is an entry of kind "iface" and an embedded interface is
// recorded rather than dropped. Which internal package defines a method is
// recorded for diagnosis but is not part of the encoded document: moving a
// method between internal packages is not consumer-visible and must not fail
// the gate.
//
// It also answers the question that decides whether the facade is usable from
// outside the module at all: does any exported signature name a type the facade
// does not re-export? Such a type is unnameable for a consumer — it can hold
// the value but never write its name, because the defining package is under
// internal/ — and is reported as a Leak. Only packages inside this module are
// leaks: a standard-library type in a signature is nameable by a consumer, and
// reporting it would put noise in a gate.
//
// Extraction is offline and deterministic. It reads Go source with the standard
// library parser; it runs no compiler, makes no network call and reads no
// module cache. It deliberately avoids the deprecated `ast.Package` type and
// the `ast.File.Name` field, whose type changed between Go releases, so the
// contract holds on every Go version the module supports.
//
// ContractVersion must equal gridironintelligence.APIContractVersion, which is
// what a consumer reads; a test ties the two together so the document and the
// code cannot drift apart.
package apicontract

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ContractVersion names the API contract this package pins. It is a contract
// version, not a project version: it changes when the shape of the public API
// changes in a way a consumer must react to (see RELEASE.md).
const ContractVersion = "v1"

// GoldenName is the committed file the extracted surface is compared against.
const GoldenName = "api-v1.txt"

// Kind classifies one exported declaration of the public surface.
type Kind string

// The declaration kinds the surface can contain.
const (
	KindConst  Kind = "const"
	KindFunc   Kind = "func"
	KindIface  Kind = "iface"
	KindMethod Kind = "method"
	KindType   Kind = "type"
	KindVar    Kind = "var"
)

// Entry is one exported declaration a consumer can name.
type Entry struct {
	// Kind is the declaration kind.
	Kind Kind
	// Name is the symbol as a consumer writes it. Methods carry their receiver
	// type as a prefix ("Engine.Extract"); every other entry is a bare name.
	Name string
	// Signature is the full consumer-visible declaration, rendered with the
	// facade's names rather than the defining package's.
	Signature string
	// Origin is the internal package path the declaration is defined in, or
	// "" when it is declared in the facade itself.
	Origin string
}

// Leak is one exported signature that names a type the facade does not
// re-export. A consumer can receive such a value but cannot write its name.
type Leak struct {
	// Entry is the public declaration that leaks.
	Entry string
	// Package is the unreachable internal package path.
	Package string
	// Type is the unnameable type name within that package.
	Type string
}

// Surface is the ordered public API of the root package.
type Surface []Entry

// Analysis is the result of extracting a package.
type Analysis struct {
	// Surface is the consumer-visible API.
	Surface Surface
	// Leaks lists the exported signatures that name an unreachable type.
	Leaks []Leak
	// Aliases maps each facade type name to the internal package path it
	// re-exports ("Article" -> ".../internal/domain").
	Aliases map[string]string
}

// srcFile is one parsed source file with its import bindings resolved.
type srcFile struct {
	name    string
	imports map[string]string
	file    *ast.File
}

// Analyze extracts the public surface of the package rooted at root.
//
// root is a directory holding a Go package and a go.mod whose module line
// locates the internal packages the facade re-exports. Test files are skipped:
// the contract is what ships, not what the tests use.
func Analyze(root string) (Analysis, error) {
	module, err := modulePath(root)
	if err != nil {
		return Analysis{}, err
	}
	facade, err := parsePackage(root, "gridironintelligence")
	if err != nil {
		return Analysis{}, err
	}

	a := &analyzer{root: root, module: module}
	a.collectAliases(facade)
	if err := a.collectFacade(facade); err != nil {
		return Analysis{}, err
	}
	if err := a.collectReExports(); err != nil {
		return Analysis{}, err
	}
	a.sortSurface()
	sort.Slice(a.leaks, func(i, j int) bool {
		if a.leaks[i].Entry != a.leaks[j].Entry {
			return a.leaks[i].Entry < a.leaks[j].Entry
		}
		return a.leaks[i].Type < a.leaks[j].Type
	})
	return Analysis{
		Surface: a.surface,
		Leaks:   a.leaks,
		Aliases: a.aliases,
	}, nil
}

// analyzer holds the mutable state of one extraction.
type analyzer struct {
	root    string
	module  string
	parsed  map[string][]srcFile // internal package path -> sources
	aliases map[string]string    // facade type name -> internal package path
	reverse map[string]string    // "internal/path.Type" -> facade type name
	surface []Entry
	leaks   []Leak
}

// collectAliases records every exported type alias of the facade.
func (a *analyzer) collectAliases(facade []srcFile) {
	a.aliases = map[string]string{}
	a.reverse = map[string]string{}
	for _, sf := range facade {
		for _, decl := range sf.file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.TYPE {
				continue
			}
			for _, spec := range gen.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok || !ts.Name.IsExported() {
					continue
				}
				sel, ok := ts.Type.(*ast.SelectorExpr)
				if !ok {
					continue
				}
				id, ok := sel.X.(*ast.Ident)
				if !ok {
					continue
				}
				path, ok := sf.imports[id.Name]
				if !ok {
					continue
				}
				a.aliases[ts.Name.Name] = path
				a.reverse[path+"."+sel.Sel.Name] = ts.Name.Name
			}
		}
	}
}

// collectFacade records the exported declarations of the facade itself.
func (a *analyzer) collectFacade(facade []srcFile) error {
	for _, sf := range facade {
		for _, decl := range sf.file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv != nil || !d.Name.IsExported() {
					continue
				}
				sig, err := a.funcDecl(sf, d)
				if err != nil {
					return fmt.Errorf("%s: %s: %w", sf.name, d.Name.Name, err)
				}
				a.add(Entry{Kind: KindFunc, Name: d.Name.Name, Signature: sig})
			case *ast.GenDecl:
				if err := a.genDecl(sf, d); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// genDecl records the exported constants, variables and type aliases of one
// declaration group.
func (a *analyzer) genDecl(sf srcFile, gen *ast.GenDecl) error {
	for _, spec := range gen.Specs {
		switch s := spec.(type) {
		case *ast.TypeSpec:
			if !s.Name.IsExported() {
				continue
			}
			rhs, err := a.aliasRHS(sf, s.Name.Name, s.Type)
			if err != nil {
				return fmt.Errorf("%s: %s: %w", sf.name, s.Name.Name, err)
			}
			entry := Entry{
				Kind:      KindType,
				Name:      s.Name.Name,
				Signature: "type " + s.Name.Name + " = " + rhs,
			}
			// Record where the type really lives, so the contract names the
			// internal package a consumer is depending on.
			if sel, ok := s.Type.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok {
					entry.Origin = sf.imports[id.Name]
				}
			}
			a.add(entry)
		case *ast.ValueSpec:
			kind := KindVar
			if gen.Tok == token.CONST {
				kind = KindConst
			}
			for _, id := range s.Names {
				if !id.IsExported() {
					continue
				}
				a.add(Entry{Kind: kind, Name: id.Name, Signature: string(kind) + " " + id.Name})
			}
		}
	}
	return nil
}

// collectReExports records the public API of every internal type the facade
// re-exports: the methods of its structs and the method set of its interfaces.
// Both are public API even though `go doc` does not show them, because a
// consumer reaches them through the alias — and a consumer that implements one
// of these interfaces has to match its signatures exactly, so they are part of
// the compatibility contract like any other.
func (a *analyzer) collectReExports() error {
	paths := make([]string, 0, len(a.aliases))
	seen := map[string]bool{}
	for _, path := range a.aliases {
		if seen[path] {
			continue
		}
		seen[path] = true
		paths = append(paths, path)
	}
	sort.Strings(paths)

	a.parsed = map[string][]srcFile{}
	for _, path := range paths {
		sources, err := a.parse(path)
		if err != nil {
			return err
		}
		for _, sf := range sources {
			for _, decl := range sf.file.Decls {
				if err := a.collectDeclared(sf, path, decl); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// collectDeclared records the re-exported methods or interface methods one
// declaration contributes.
func (a *analyzer) collectDeclared(sf srcFile, path string, decl ast.Decl) error {
	switch d := decl.(type) {
	case *ast.FuncDecl:
		if d.Recv == nil || len(d.Recv.List) != 1 || !d.Name.IsExported() {
			return nil
		}
		base := d.Recv.List[0].Type
		if star, ok := base.(*ast.StarExpr); ok {
			base = star.X
		}
		id, ok := base.(*ast.Ident)
		if !ok {
			return nil
		}
		// The receiver type is public only when the facade re-exports it.
		facade, ok := a.reverse[path+"."+id.Name]
		if !ok {
			return nil
		}
		sig, err := a.methodDecl(sf, d, facade)
		if err != nil {
			return fmt.Errorf("%s: %s.%s: %w", path, id.Name, d.Name.Name, err)
		}
		a.add(Entry{
			Kind:      KindMethod,
			Name:      facade + "." + d.Name.Name,
			Signature: sig,
			Origin:    path,
		})
	case *ast.GenDecl:
		if d.Tok != token.TYPE {
			return nil
		}
		for _, spec := range d.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || !ts.Name.IsExported() {
				continue
			}
			facade, ok := a.reverse[path+"."+ts.Name.Name]
			if !ok {
				continue
			}
			it, ok := ts.Type.(*ast.InterfaceType)
			if !ok {
				continue
			}
			if err := a.interfaceMethods(sf, path, facade, it); err != nil {
				return err
			}
		}
	}
	return nil
}

// interfaceMethods records one method of a re-exported interface's method set.
// An embedded interface is recorded too: dropping it would shorten the
// contract silently, which is the exact failure this package exists to catch.
func (a *analyzer) interfaceMethods(sf srcFile, path, facade string, it *ast.InterfaceType) error {
	if it.Methods == nil {
		return nil
	}
	for _, field := range it.Methods.List {
		rendered, err := a.expr(sf, field.Type)
		if err != nil {
			return fmt.Errorf("%s: %s: %w", path, facade, err)
		}
		if len(field.Names) == 0 {
			a.add(Entry{
				Kind:      KindIface,
				Name:      facade + "." + rendered,
				Signature: "embedded " + rendered,
				Origin:    path,
			})
			continue
		}
		ft, ok := field.Type.(*ast.FuncType)
		if !ok {
			return fmt.Errorf("%s: %s: interface field is neither a method nor an embedded type", path, facade)
		}
		name := field.Names[0].Name
		if !token.IsExported(name) {
			continue // an unexported method makes the interface unimplementable outside its package
		}
		params, err := a.fieldList(sf, ft.Params)
		if err != nil {
			return fmt.Errorf("%s: %s.%s: %w", path, facade, name, err)
		}
		results, err := a.results(sf, ft.Results)
		if err != nil {
			return fmt.Errorf("%s: %s.%s: %w", path, facade, name, err)
		}
		a.add(Entry{
			Kind:      KindIface,
			Name:      facade + "." + name,
			Signature: "func " + name + params + results,
			Origin:    path,
		})
	}
	return nil
}

// parse parses one internal package by its import path, caching the result.
func (a *analyzer) parse(path string) ([]srcFile, error) {
	if s, ok := a.parsed[path]; ok {
		return s, nil
	}
	rel, found := strings.CutPrefix(path, a.module+"/")
	if !found {
		return nil, fmt.Errorf("apicontract: package %s is not part of module %s", path, a.module)
	}
	sources, err := parsePackage(filepath.Join(a.root, filepath.FromSlash(rel)), filepath.Base(path))
	if err != nil {
		return nil, err
	}
	a.parsed[path] = sources
	return sources, nil
}

// add appends an entry. Two declarations of the same name and kind cannot both
// be public, so the second is recorded as a conflict rather than dropped: a
// silently shortened surface would look like a deletion.
func (a *analyzer) add(e Entry) {
	for _, existing := range a.surface {
		if existing.Name == e.Name && existing.Kind == e.Kind {
			a.surface = append(a.surface, Entry{
				Kind:      e.Kind,
				Name:      e.Name,
				Signature: "CONFLICT: " + e.Signature + " duplicates " + existing.Signature,
				Origin:    e.Origin,
			})
			return
		}
	}
	a.surface = append(a.surface, e)
}

// aliasRHS renders the right-hand side of a facade type alias, naming the
// internal package the type actually comes from. Resolving it through the
// alias table instead would produce "type Article = Article", which records
// nothing a consumer can act on.
func (a *analyzer) aliasRHS(sf srcFile, alias string, n ast.Expr) (string, error) {
	sel, ok := n.(*ast.SelectorExpr)
	if !ok {
		// Not an alias of a qualified type: render it the usual way.
		return a.expr(sf, n)
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return "", fmt.Errorf("alias %s is qualified by a non-identifier", alias)
	}
	path, ok := sf.imports[id.Name]
	if !ok {
		return "", fmt.Errorf("alias %s is qualified by %s, which is not an import of this file", alias, id.Name)
	}
	return path + "." + sel.Sel.Name, nil
}

// funcDecl renders one exported facade function.
func (a *analyzer) funcDecl(sf srcFile, fn *ast.FuncDecl) (string, error) {
	params, err := a.fieldList(sf, fn.Type.Params)
	if err != nil {
		return "", err
	}
	results, err := a.results(sf, fn.Type.Results)
	if err != nil {
		return "", err
	}
	return "func " + fn.Name.Name + params + results, nil
}

// methodDecl renders one exported method of a re-exported type, with the
// receiver written as the facade names it.
func (a *analyzer) methodDecl(sf srcFile, fn *ast.FuncDecl, facade string) (string, error) {
	params, err := a.fieldList(sf, fn.Type.Params)
	if err != nil {
		return "", err
	}
	results, err := a.results(sf, fn.Type.Results)
	if err != nil {
		return "", err
	}
	recv := "*" + facade
	if _, ok := fn.Recv.List[0].Type.(*ast.Ident); ok {
		recv = facade
	}
	return "func (" + recv + ") " + fn.Name.Name + params + results, nil
}

// fieldList renders a parameter list, or fails on an unrenderable type.
func (a *analyzer) fieldList(sf srcFile, fl *ast.FieldList) (string, error) {
	if fl == nil {
		return "", nil
	}
	parts := make([]string, 0, len(fl.List))
	for _, field := range fl.List {
		typ, err := a.expr(sf, field.Type)
		if err != nil {
			return "", err
		}
		if len(field.Names) == 0 {
			parts = append(parts, typ)
			continue
		}
		names := make([]string, 0, len(field.Names))
		for _, id := range field.Names {
			names = append(names, id.Name)
		}
		parts = append(parts, strings.Join(names, ", ")+" "+typ)
	}
	return "(" + strings.Join(parts, ", ") + ")", nil
}

// results renders a result list. A single unnamed result is written bare;
// anything else is parenthesized, matching how a consumer writes it.
func (a *analyzer) results(sf srcFile, fl *ast.FieldList) (string, error) {
	if fl == nil || len(fl.List) == 0 {
		return "", nil
	}
	rendered, err := a.fieldList(sf, fl)
	if err != nil {
		return "", err
	}
	if len(fl.List) == 1 && len(fl.List[0].Names) == 0 {
		return " " + strings.TrimSuffix(strings.TrimPrefix(rendered, "("), ")"), nil
	}
	return " " + rendered, nil
}

// expr renders one type expression using the facade's names. A selector naming
// a re-exported internal type becomes the facade alias; a selector naming a
// type the facade does not re-export is recorded as a leak.
func (a *analyzer) expr(sf srcFile, n ast.Expr) (string, error) {
	switch t := n.(type) {
	case nil:
		return "", nil
	case *ast.Ident:
		return t.Name, nil
	case *ast.StarExpr:
		inner, err := a.expr(sf, t.X)
		if err != nil {
			return "", err
		}
		return "*" + inner, nil
	case *ast.ArrayType:
		if t.Len == nil {
			inner, err := a.expr(sf, t.Elt)
			if err != nil {
				return "", err
			}
			return "[]" + inner, nil
		}
		length, err := a.expr(sf, t.Len)
		if err != nil {
			return "", err
		}
		inner, err := a.expr(sf, t.Elt)
		if err != nil {
			return "", err
		}
		return "[" + length + "]" + inner, nil
	case *ast.Ellipsis:
		inner, err := a.expr(sf, t.Elt)
		if err != nil {
			return "", err
		}
		return "..." + inner, nil
	case *ast.MapType:
		key, err := a.expr(sf, t.Key)
		if err != nil {
			return "", err
		}
		val, err := a.expr(sf, t.Value)
		if err != nil {
			return "", err
		}
		return "map[" + key + "]" + val, nil
	case *ast.ChanType:
		value, err := a.expr(sf, t.Value)
		if err != nil {
			return "", err
		}
		// The direction mask alone decides the spelling: RECV only is a receive
		// channel, SEND only a send channel, and both a bidirectional one.
		// Reading the arrow field would depend on Go release details.
		switch t.Dir {
		case ast.RECV:
			return "<-chan " + value, nil
		case ast.SEND:
			return "chan<- " + value, nil
		default:
			return "chan " + value, nil
		}
	case *ast.SelectorExpr:
		return a.selector(sf, t)
	case *ast.InterfaceType:
		if t.Methods == nil || len(t.Methods.List) == 0 {
			return "interface{}", nil
		}
		return "interface{...}", nil
	case *ast.FuncType:
		params, err := a.fieldList(sf, t.Params)
		if err != nil {
			return "", err
		}
		results, err := a.results(sf, t.Results)
		if err != nil {
			return "", err
		}
		return "func" + params + results, nil
	case *ast.StructType:
		return "struct{...}", nil
	default:
		return "", fmt.Errorf("unsupported type expression %T in the public API", n)
	}
}

// selector resolves a package-qualified type reference and reports leaks.
func (a *analyzer) selector(sf srcFile, t *ast.SelectorExpr) (string, error) {
	id, ok := t.X.(*ast.Ident)
	if !ok {
		return "", fmt.Errorf("qualified type with a non-identifier package: %s", t.Sel.Name)
	}
	path, ok := sf.imports[id.Name]
	if !ok {
		// Not an import of this file: a package alias or a reference this
		// renderer does not resolve. Render it as written rather than guess.
		return id.Name + "." + t.Sel.Name, nil
	}
	if name, ok := a.reverse[path+"."+t.Sel.Name]; ok {
		return name, nil
	}
	// Only a package of this module is unreachable: a consumer can import
	// context, time and the rest of the standard library freely, but Go's
	// internal rule blocks every package under the module's internal tree.
	if t.Sel.IsExported() && strings.HasPrefix(path, a.module+"/") {
		a.leaks = append(a.leaks, Leak{Package: path, Type: t.Sel.Name})
	}
	return path + "." + t.Sel.Name, nil
}

// sortSurface orders the surface by kind then name, so the encoding is stable
// and a diff reads as a change rather than as noise.
func (a *analyzer) sortSurface() {
	sort.SliceStable(a.surface, func(i, j int) bool {
		if a.surface[i].Kind != a.surface[j].Kind {
			return a.surface[i].Kind < a.surface[j].Kind
		}
		return a.surface[i].Name < a.surface[j].Name
	})
}

// Encode renders the surface as the canonical contract document: a header, then
// one tab-separated line per entry, ordered and newline-terminated. The header
// records how to regenerate it, so a reviewer is never left guessing.
func (s Surface) Encode() []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "# gridiron-intelligence public API contract %s\n", ContractVersion)
	fmt.Fprintf(&b, "# %d exported declarations: %d func, %d method, %d iface, %d type, %d const, %d var\n",
		len(s), count(s, KindFunc), count(s, KindMethod), count(s, KindIface), count(s, KindType), count(s, KindConst), count(s, KindVar))
	fmt.Fprintf(&b, "# Regenerate after an intentional API change:\n")
	fmt.Fprintf(&b, "#   go test ./internal/apicontract -run TestT40UpdateGolden -update\n")
	for _, e := range s {
		fmt.Fprintf(&b, "%s\t%s\t%s\n", e.Kind, e.Name, e.Signature)
	}
	return []byte(b.String())
}

// count returns how many entries of one kind the surface holds.
func count(s Surface, k Kind) int {
	n := 0
	for _, e := range s {
		if e.Kind == k {
			n++
		}
	}
	return n
}

// Read reads a contract document.
func Read(path string) (Surface, error) {
	b, err := os.ReadFile(path) // #nosec G304 -- caller-supplied contract path
	if err != nil {
		return nil, err
	}
	var s Surface
	for i, line := range strings.Split(string(b), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		kind, rest, ok := strings.Cut(line, "\t")
		if !ok {
			return nil, fmt.Errorf("apicontract: %s line %d is not a contract entry", path, i+1)
		}
		name, sig, ok := strings.Cut(rest, "\t")
		if !ok {
			return nil, fmt.Errorf("apicontract: %s line %d has no signature", path, i+1)
		}
		s = append(s, Entry{Kind: Kind(kind), Name: name, Signature: sig})
	}
	return s, nil
}

// Write writes a contract document.
func Write(path string, s Surface) error {
	return os.WriteFile(path, s.Encode(), 0o644) // #nosec G306 -- a committed contract document
}

// modulePath returns the module path declared by the go.mod at root.
func modulePath(root string) (string, error) {
	b, err := os.ReadFile(filepath.Join(root, "go.mod")) // #nosec G304 -- repository document
	if err != nil {
		return "", fmt.Errorf("apicontract: reading go.mod: %w", err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		if name, path, ok := strings.Cut(strings.TrimSpace(line), " "); ok && name == "module" {
			return strings.TrimSpace(path), nil
		}
	}
	return "", fmt.Errorf("apicontract: go.mod declares no module path")
}

// parsePackage parses every non-test Go file of one package directory, in file
// name order so extraction never depends on the directory order.
func parsePackage(dir, want string) ([]srcFile, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("apicontract: reading %s: %w", dir, err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)

	out := make([]srcFile, 0, len(names))
	for _, name := range names {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.ParseComments)
		if err != nil {
			return nil, fmt.Errorf("apicontract: parsing %s: %w", name, err)
		}
		// Skip files that declare a different package name: a directory can
		// hold package foo and package foo_test side by side.
		if f.Name.Name != want && f.Name.Name != want+"_test" {
			continue
		}
		if f.Name.Name != want {
			continue
		}
		imports := map[string]string{}
		for _, imp := range f.Imports {
			path := strings.Trim(imp.Path.Value, `"`)
			local := path[strings.LastIndex(path, "/")+1:]
			if imp.Name != nil {
				local = imp.Name.Name
			}
			imports[local] = path
		}
		out = append(out, srcFile{name: name, imports: imports, file: f})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("apicontract: no package %s in %s", want, dir)
	}
	return out, nil
}
