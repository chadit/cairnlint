package analyzers

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/packages"
)

type declaredInterface struct {
	iface *types.Interface
	self  types.Type
	name  string
	pos   token.Pos
}

// agentLoneImplAnalyzer flags an interface that exactly one type in its module
// implements, when that type is in the interface's own package. The concrete
// type can go straight into the signature, removing the interface and its
// call-site indirection. It is agent-only because types outside the module are
// not counted, so an interface written for a standard library type is still
// flagged.
func agentLoneImplAnalyzer() *analysis.Analyzer {
	loads := &treeLoads{trees: map[string]func() ([]*packages.Package, error){}}

	return &analysis.Analyzer{
		Name: "agentloneimpl",
		Doc:  "[agent] flags interfaces with exactly one implementing type in their module",
		Run:  loads.runAgentLoneImpl,
	}
}

// runAgentLoneImpl looks for an implementer elsewhere in the module only
// after this package shows a single one, because that search loads other
// packages.
func (loads *treeLoads) runAgentLoneImpl(pass *analysis.Pass) (any, error) {
	tree, found := treeOf(pass)
	if !found || skipUncountablePass(pass) {
		return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
	}

	decls := declaredInterfaces(pass)
	if len(decls) == 0 {
		return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
	}

	implementers := namedTypes(pass.Pkg)
	doubles := externalTestTypes(pass)

	for _, decl := range decls {
		sole, lone := soleImplementer(decl, implementers)
		if !lone || doubles.covers(decl.iface) {
			continue
		}

		elsewhere, err := loads.implementedElsewhere(tree, pass.Pkg.Path(), decl.name)
		if err != nil {
			return nil, err
		}

		if !elsewhere {
			pass.Reportf(decl.pos, "[agent] interface %s has exactly one implementing type in its module (%s); no other package of the module, test files included, declares a type that implements it under this build's GOOS, GOARCH, and tags, so %s can take its place", decl.name, sole, sole)
		}
	}

	return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
}

// skipUncountablePass drops passes whose per-package use count would be wrong
// or duplicated. An external test package declares nothing worth counting.
// With in-package _test.go files the plain variant is skipped, since the
// augmented variant also counts those files. External test files make no
// augmented variant, so the plain variant must report.
func skipUncountablePass(pass *analysis.Pass) bool {
	if pass.Pkg == nil || strings.HasSuffix(pass.Pkg.Name(), "_test") {
		return true
	}

	if hasTestFiles(pass) {
		return false
	}

	return packageDirHasInternalTests(pass)
}

// siblingTestFiles returns the _test.go files in the package's directory that
// the build includes, whichever package they declare. A file the build leaves
// out by tag or GOOS makes no test variant and holds no double that runs.
func siblingTestFiles(pass *analysis.Pass) []string {
	dir, found := packageDir(pass)
	if !found {
		return nil
	}

	matches, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
	if err != nil {
		return nil
	}

	return slices.DeleteFunc(matches, func(path string) bool {
		return slices.Contains(pass.IgnoredFiles, path)
	})
}

// packageDirHasInternalTests reports whether the package's directory holds a
// _test.go file that belongs to the package itself rather than to its
// external _test package.
func packageDirHasInternalTests(pass *analysis.Pass) bool {
	return slices.ContainsFunc(siblingTestFiles(pass), func(path string) bool {
		return testFilePackage(path) == pass.Pkg.Name()
	})
}

// testFilePackage returns the package name a test file declares, or "" when
// its package clause cannot be read.
func testFilePackage(path string) string {
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.PackageClauseOnly)
	if err != nil {
		return ""
	}

	return file.Name.Name
}

// declaredInterfaces keeps file order, so reports come out in the order the
// source declares the interfaces.
func declaredInterfaces(pass *analysis.Pass) []declaredInterface {
	found := make([]declaredInterface, 0, len(pass.Files))

	for _, file := range pass.Files {
		found = append(found, fileInterfaces(pass, file)...)
	}

	return found
}

// fileInterfaces reads only top-level declarations, so an interface declared
// inside a function body is never counted.
func fileInterfaces(pass *analysis.Pass, file *ast.File) []declaredInterface {
	var found []declaredInterface

	for _, decl := range file.Decls {
		genDecl, isGen := decl.(*ast.GenDecl)
		if !isGen || genDecl.Tok != token.TYPE {
			continue
		}

		found = append(found, specInterfaces(pass, genDecl)...)
	}

	return found
}

// specInterfaces drops the types interfaceDecl rejects, so its result can be
// shorter than the declaration's spec list.
func specInterfaces(pass *analysis.Pass, genDecl *ast.GenDecl) []declaredInterface {
	var found []declaredInterface

	for _, spec := range genDecl.Specs {
		typeSpec, isType := spec.(*ast.TypeSpec)
		if !isType {
			continue
		}

		decl, usable := interfaceDecl(pass, typeSpec)
		if usable {
			found = append(found, decl)
		}
	}

	return found
}

// interfaceDecl returns the interface typeSpec declares, and false when it
// declares another kind of type, an empty interface, or a type-set
// constraint. An empty interface constrains nothing and ordinary types do not
// implement a type-set constraint, so neither is countable.
func interfaceDecl(pass *analysis.Pass, typeSpec *ast.TypeSpec) (declaredInterface, bool) {
	if _, isIface := typeSpec.Type.(*ast.InterfaceType); !isIface {
		return declaredInterface{}, false
	}

	obj, defined := pass.TypesInfo.Defs[typeSpec.Name].(*types.TypeName)
	if !defined {
		return declaredInterface{}, false
	}

	iface, isIface := obj.Type().Underlying().(*types.Interface)
	if !isIface || iface.NumMethods() == 0 || !iface.IsMethodSet() {
		return declaredInterface{}, false
	}

	return declaredInterface{name: typeSpec.Name.Name, iface: iface, self: obj.Type(), pos: typeSpec.Name.Pos()}, true
}

// namedTypes returns the package-level types that can count as an
// implementer, in the sorted order scope names have.
func namedTypes(pkg *types.Package) []*types.TypeName {
	scope := pkg.Scope()

	out := make([]*types.TypeName, 0, len(scope.Names()))

	for _, name := range scope.Names() {
		typeName, isType := scope.Lookup(name).(*types.TypeName)
		if isType && countableType(typeName) {
			out = append(out, typeName)
		}
	}

	return out
}

// countableType reports whether a named type can stand as an implementation.
// Interfaces are excluded because embedding is not implementing, and generic
// types are excluded because an uninstantiated one has no settled method set.
func countableType(typeName *types.TypeName) bool {
	named, isNamed := typeName.Type().(*types.Named)
	if !isNamed || named.TypeParams().Len() > 0 {
		return false
	}

	_, isIface := named.Underlying().(*types.Interface)

	return !isIface
}

// soleImplementer returns the name of the one type in this package that
// implements decl, and false when none or several do. With none here there is
// no concrete type to put in the interface's place, so the interface is not
// reported even when one other package implements it.
func soleImplementer(decl declaredInterface, implementers []*types.TypeName) (string, bool) {
	var (
		count int
		sole  string
	)

	for _, typeName := range implementers {
		if !implementsInterface(typeName, decl) {
			continue
		}

		count++
		sole = typeName.Name()
	}

	return sole, count == 1
}

// implementsInterface reports whether typeName implements decl, never
// counting the interface itself. A type satisfying the interface both as a
// value and through its pointer is still one implementation, so either match
// counts once.
func implementsInterface(typeName *types.TypeName, decl declaredInterface) bool {
	if types.Identical(typeName.Type(), decl.self) {
		return false
	}

	return implementsByValueOrPointer(typeName.Type(), decl.iface)
}

// implementsByValueOrPointer reports whether typ or a pointer to it
// implements iface. Methods declared on *T count, since a caller holding the
// address of a T value can use it wherever the interface is wanted.
func implementsByValueOrPointer(typ types.Type, iface *types.Interface) bool {
	return types.Implements(typ, iface) || types.Implements(types.NewPointer(typ), iface)
}
