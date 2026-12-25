package analyzers

import (
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/tools/go/analysis"
)

// methodShape is what syntax shows of a method's signature without types:
// how many parameters and results it has.
type methodShape struct {
	params  int
	results int
}

// testTypeDecl is one type the external test package declares: the methods
// declared on it, the local types it embeds, the methods it gets by embedding
// a type of the package under test, and whether it is an interface, which can
// lend methods to an embedder but is never a double itself.
type testTypeDecl struct {
	methods  map[string]methodShape
	promoted map[string]methodShape
	embeds   []string
	isIface  bool
}

// externalTestDecls indexes the external test package's types by name.
type externalTestDecls map[string]*testTypeDecl

// underTest is the package being analyzed as one test file sees it: its types
// and the name that file imports it under, "" when the file does not.
type underTest struct {
	pkg   *types.Package
	alias string
}

// externalTestTypes reads the sibling external test package's files for
// syntax only, because this pass has no types for that package, which the
// driver checks as a separate pass.
func externalTestTypes(pass *analysis.Pass) externalTestDecls {
	decls := externalTestDecls{}
	external := pass.Pkg.Name() + "_test"

	for _, path := range siblingTestFiles(pass) {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil || file.Name.Name != external {
			continue
		}

		source := underTest{pkg: pass.Pkg, alias: importAlias(file, pass.Pkg, filepath.Dir(path))}
		for _, decl := range file.Decls {
			decls.add(decl, source)
		}
	}

	return decls
}

// importAlias returns the first name file, which sits in dir, uses for pkg.
// A dot or blank import gives no selector to match.
func importAlias(file *ast.File, pkg *types.Package, dir string) string {
	for _, name := range importNames(file, pkg, dir) {
		if name != "." && name != "_" {
			return name
		}
	}

	return ""
}

// importNames returns every name file imports pkg under, in import order,
// since one file can import a package more than once. Without an explicit
// name that is pkg's own name. dir holds file and is pkg's directory, where a
// local import such as "." can name pkg.
func importNames(file *ast.File, pkg *types.Package, dir string) []string {
	var names []string

	importPath := vendorlessPath(pkg.Path())

	for _, spec := range file.Imports {
		// A path that does not unquote cannot name pkg, and the parser has
		// already reported it.
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil || (path != importPath && !importsDir(path, dir)) {
			continue
		}

		name := pkg.Name()
		if spec.Name != nil {
			name = spec.Name.Name
		}

		names = append(names, name)
	}

	return names
}

// importsDir reports whether path is a local import that resolves to dir.
// In GOPATH mode the go command joins it to the importing directory without
// following symlinks, so a lexical join matches the package it loads.
func importsDir(path, dir string) bool {
	return build.IsLocalImport(path) && filepath.Join(dir, path) == dir
}

// vendorlessPath returns the path an import names pkgPath by. A GOPATH
// package in a vendor directory reports its path as d/vendor/p, and the go
// command rejects any import spelled that way, so imports always name it p.
func vendorlessPath(pkgPath string) string {
	if _, after, found := strings.CutLast(pkgPath, "/vendor/"); found {
		return after
	}

	return strings.TrimPrefix(pkgPath, "vendor/")
}

// add records what decl contributes to a type's method set. Functions
// without a receiver, imports, constants, and variables contribute nothing.
func (decls externalTestDecls) add(decl ast.Decl, source underTest) {
	switch typed := decl.(type) {
	case *ast.FuncDecl:
		decls.addMethod(typed)
	case *ast.GenDecl:
		if typed.Tok == token.TYPE {
			decls.addTypes(typed, source)
		}
	}
}

// entry creates the record on first use, because a method can come before
// its type in the source.
func (decls externalTestDecls) entry(name string) *testTypeDecl {
	if decls[name] == nil {
		decls[name] = &testTypeDecl{methods: map[string]methodShape{}}
	}

	return decls[name]
}

// addMethod files a method under its receiver's type name and ignores plain
// functions.
func (decls externalTestDecls) addMethod(funcDecl *ast.FuncDecl) {
	if funcDecl.Recv == nil {
		return
	}

	receiver, named := receiverTypeName(funcDecl)
	if named {
		decls.entry(receiver).methods[funcDecl.Name.Name] = shapeOf(funcDecl.Type)
	}
}

// addTypes records embedded names next to declared methods, because a test
// double often gets part of its method set by embedding.
func (decls externalTestDecls) addTypes(genDecl *ast.GenDecl, source underTest) {
	for _, spec := range genDecl.Specs {
		typeSpec, isType := spec.(*ast.TypeSpec)
		if !isType {
			continue
		}

		decl := decls.entry(typeSpec.Name.Name)

		switch typed := typeSpec.Type.(type) {
		case *ast.StructType:
			decl.embeds = embeddedNames(typed.Fields)
			decl.promoted = source.embeddedMethods(typed.Fields)
		case *ast.InterfaceType:
			decl.isIface = true
			decl.embeds = embeddedNames(typed.Methods)
			decl.promoted = source.embeddedMethods(typed.Methods)
			addInterfaceShapes(decl, typed.Methods)
		}
	}
}

// embeddedMethods returns the methods promoted from embedded fields written
// alias.T for a type T of the package under test, read from its real types.
// Embedding the interface under test is the usual partial fake. Types from
// any other package have no types here and are not followed.
func (source underTest) embeddedMethods(fields *ast.FieldList) map[string]methodShape {
	promoted := map[string]methodShape{}

	for _, field := range fields.List {
		typ, found := source.embeddedType(field)
		if !found {
			continue
		}

		methods := types.NewMethodSet(typ)
		for method := range methods.Methods() {
			if sig, isSig := method.Type().(*types.Signature); isSig {
				promoted[method.Obj().Name()] = methodShape{params: sig.Params().Len(), results: sig.Results().Len()}
			}
		}
	}

	return promoted
}

// embeddedType resolves an embedded alias.T, *alias.T, or alias.T[A] to T's
// type. A concrete T is taken through its pointer, whose method set is the
// wider one, because a fake is usually used by pointer.
func (source underTest) embeddedType(field *ast.Field) (types.Type, bool) {
	if len(field.Names) > 0 || source.alias == "" {
		return nil, false
	}

	sel, isSel := typeBase(field.Type).(*ast.SelectorExpr)
	if !isSel {
		return nil, false
	}

	pkgIdent, isIdent := sel.X.(*ast.Ident)
	if !isIdent || pkgIdent.Name != source.alias {
		return nil, false
	}

	typeName, isType := source.pkg.Scope().Lookup(sel.Sel.Name).(*types.TypeName)
	if !isType {
		return nil, false
	}

	if types.IsInterface(typeName.Type()) {
		return typeName.Type(), true
	}

	return types.NewPointer(typeName.Type()), true
}

// embeddedNames returns the embedded fields of a struct or interface that name
// a type declared in this package, as T, *T, or a generic T[A]. Embedded types
// of the package under test are resolved by embeddedMethods instead.
func embeddedNames(fields *ast.FieldList) []string {
	var names []string

	for _, field := range fields.List {
		if len(field.Names) > 0 {
			continue
		}

		if name, isLocal := localTypeName(field.Type); isLocal {
			names = append(names, name)
		}
	}

	return names
}

// addInterfaceShapes records the methods an interface declares itself. An
// embedded interface is skipped, because its methods are not entries in this
// list.
func addInterfaceShapes(decl *testTypeDecl, methods *ast.FieldList) {
	for _, field := range methods.List {
		funcType, isFunc := field.Type.(*ast.FuncType)
		if !isFunc {
			continue
		}

		for _, name := range field.Names {
			decl.methods[name.Name] = shapeOf(funcType)
		}
	}
}

// shapeOf reduces a signature to its parameter and result counts, because
// the external test files are parsed without type information.
func shapeOf(funcType *ast.FuncType) methodShape {
	return methodShape{params: funcType.Params.NumFields(), results: funcType.Results.NumFields()}
}

// covers reports whether one non-interface type in the external test package
// has every method of iface with the same name and the same number of
// parameters and results. An interface with an unexported method is never
// covered, since no type outside its package can declare that method.
func (decls externalTestDecls) covers(iface *types.Interface) bool {
	if hasUnexportedMethod(iface) {
		return false
	}

	for name, decl := range decls {
		if !decl.isIface && hasEveryMethod(iface, decls.methodSet(name, map[string]bool{})) {
			return true
		}
	}

	return false
}

// methodSet gathers the methods name declares and those it gets from the
// types it embeds, local or from the package under test. A declared method
// shadows a promoted one, and seen stops a cycle of embeds.
func (decls externalTestDecls) methodSet(name string, seen map[string]bool) map[string]methodShape {
	decl := decls[name]
	if decl == nil || seen[name] {
		return nil
	}

	seen[name] = true
	set := maps.Clone(decl.promoted)

	if set == nil {
		set = map[string]methodShape{}
	}

	for _, embedded := range decl.embeds {
		maps.Copy(set, decls.methodSet(embedded, seen))
	}

	maps.Copy(set, decl.methods)

	return set
}

// hasEveryMethod matches by name and by parameter and result count, so a set
// with the right names and counts but different types still passes.
func hasEveryMethod(iface *types.Interface, set map[string]methodShape) bool {
	for method := range iface.Methods() {
		sig, isSig := method.Type().(*types.Signature)
		if !isSig {
			return false
		}

		shape, found := set[method.Name()]
		if !found || shape != (methodShape{params: sig.Params().Len(), results: sig.Results().Len()}) {
			return false
		}
	}

	return true
}

// hasUnexportedMethod reports whether iface has a method that no type in
// another package can declare.
func hasUnexportedMethod(iface *types.Interface) bool {
	for method := range iface.Methods() {
		if !method.Exported() {
			return true
		}
	}

	return false
}
