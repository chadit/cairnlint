package analyzers

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/tools/go/analysis"
)

// asmConstRef matches a constant that a .s file reads through go_asm.h. The
// compiler writes `#define const_<name>` there for every package constant
// that is not a float or complex.
var asmConstRef = regexp.MustCompile(`\bconst_(\w+)`)

// The kinds a test-file diagnostic names, spelled as the declaring keyword.
const (
	constKind = "const"
	varKind   = "var"
	funcKind  = "func"
	typeKind  = "type"
)

// unreadNameAnalyzer flags package-level names nothing reads that
// golangci-lint's unused leaves alone. unused marks a whole const group used
// once one member is, and golangci-lint's ExportedIsUsed setting makes it
// treat every exported name as used, even one in a _test.go file that
// nothing reads.
func unreadNameAnalyzer() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "unreadname",
		Doc:  "flags an unexported constant nothing reads that unused keeps because another constant in its run of consecutive const lines is read or exported, and a package-level name in a _test.go file that no test reads; delete the name",
		Run:  runUnreadName,
	}
}

// declaredName is one package-level name. A reference from inside own, such
// as a recursive call or a method of the type, does not make it read.
type declaredName struct {
	obj   types.Object
	ident *ast.Ident
	kind  string
	own   []ast.Node
}

// nameReads answers whether a pass reads a package-level name. external
// stays nil until an exported test-file name is found unread, because
// filling it parses the external test package's files.
type nameReads struct {
	pass     *analysis.Pass
	uses     map[types.Object][]token.Pos
	asm      map[string]bool
	methods  map[string][]ast.Node
	external map[string]bool
}

func runUnreadName(pass *analysis.Pass) (any, error) {
	if skipUnreadNamePass(pass) {
		return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
	}

	reads := &nameReads{
		pass:    pass,
		uses:    packageUses(pass),
		asm:     asmConstReads(pass),
		methods: methodsByReceiver(pass.Files),
	}

	for _, file := range pass.Files {
		check := reads.checkConstGroup
		if isRealTestFile(pass, file) {
			check = reads.checkTestDecl
		}

		for _, decl := range file.Decls {
			check(decl)
		}
	}

	return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
}

// skipUnreadNamePass drops the plain variant of a package that has
// same-package _test.go files, since the test variant reads those files too
// and reports the same constants. An external _test package is kept, because
// its own files can hold names nothing reads.
func skipUnreadNamePass(pass *analysis.Pass) bool {
	if pass.Pkg == nil {
		return true
	}

	return !hasTestFiles(pass) && packageDirHasInternalTests(pass)
}

// isRealTestFile reads the unadjusted name, because a //line directive can
// point a generated file at a source with another name.
func isRealTestFile(pass *analysis.Pass, file *ast.File) bool {
	return strings.HasSuffix(pass.Fset.File(file.FileStart).Name(), "_test.go")
}

// Only package-level objects become keys, so the package scope's size bounds
// the map, where the size of Uses would count every identifier.
func packageUses(pass *analysis.Pass) map[types.Object][]token.Pos {
	scope := pass.Pkg.Scope()
	uses := make(map[types.Object][]token.Pos, scope.Len())

	for ident, obj := range pass.TypesInfo.Uses {
		if obj.Parent() == scope {
			uses[obj] = append(uses[obj], ident.Pos())
		}
	}

	return uses
}

// A .s file the pass cannot read counts as reading nothing, so the constants
// it names stay reported.
func asmConstReads(pass *analysis.Pass) map[string]bool {
	names := make(map[string]bool)

	for _, path := range pass.OtherFiles {
		if !strings.HasSuffix(path, ".s") {
			continue
		}

		content, err := pass.ReadFile(path)
		if err != nil {
			continue
		}

		for _, match := range asmConstRef.FindAllSubmatch(content, -1) {
			names[string(match[1])] = true
		}
	}

	return names
}

func methodsByReceiver(files []*ast.File) map[string][]ast.Node {
	methods := make(map[string][]ast.Node)

	for _, file := range files {
		addMethods(methods, file)
	}

	return methods
}

func addMethods(methods map[string][]ast.Node, file *ast.File) {
	for _, decl := range file.Decls {
		funcDecl, isFunc := decl.(*ast.FuncDecl)
		if !isFunc || funcDecl.Recv == nil {
			continue
		}

		if name, named := receiverTypeName(funcDecl); named {
			methods[name] = append(methods[name], funcDecl)
		}
	}
}

func (reads *nameReads) checkConstGroup(decl ast.Decl) {
	genDecl, isGen := decl.(*ast.GenDecl)
	if !isGen || genDecl.Tok != token.CONST || reads.repeatsValues(genDecl) {
		return
	}

	for _, group := range unusedConstGroups(reads.pass.Fset, genDecl.Specs) {
		reads.checkConstRun(group)
	}
}

// unusedConstGroups splits a const declaration the way staticcheck's unused
// does before it marks a group used as a whole: specs on consecutive lines
// form one group, and a blank or comment line between two specs starts the
// next.
func unusedConstGroups(fset *token.FileSet, specs []ast.Spec) [][]ast.Spec {
	var (
		groups  [][]ast.Spec
		lastEnd int
	)

	for _, spec := range specs {
		if len(groups) == 0 || fset.PositionFor(spec.Pos(), false).Line-1 != lastEnd {
			groups = append(groups, nil)
		}

		groups[len(groups)-1] = append(groups[len(groups)-1], spec)
		lastEnd = fset.PositionFor(spec.End(), false).Line
	}

	return groups
}

// checkConstRun reports the unexported constants of one unused group that
// nothing reads, once another member is read or exported. A group with
// neither is unused's to report.
func (reads *nameReads) checkConstRun(specs []ast.Spec) {
	consts := reads.valueNames(specs, constKind)
	if !slices.ContainsFunc(consts, reads.keptByUnused) {
		return
	}

	for _, name := range consts {
		if !reads.keptByUnused(name) {
			reads.pass.Reportf(name.ident.Pos(), "constant %s is never read; staticcheck's unused keeps it because another constant in its group is used, so delete it", name.ident.Name)
		}
	}
}

// keptByUnused counts an exported name as used, as golangci-lint's
// ExportedIsUsed setting makes unused do.
func (reads *nameReads) keptByUnused(name declaredName) bool {
	return name.ident.IsExported() || reads.isRead(name)
}

func (reads *nameReads) checkTestDecl(decl ast.Decl) {
	for _, name := range reads.testFileNames(decl) {
		if reads.isRead(name) || reads.readByExternalTests(name) {
			continue
		}

		reads.pass.Reportf(name.ident.Pos(), "%s %s in a _test.go file is never read by the package's tests; delete it", name.kind, name.ident.Name)
	}
}

func (reads *nameReads) testFileNames(decl ast.Decl) []declaredName {
	switch typed := decl.(type) {
	case *ast.FuncDecl:
		return reads.funcName(typed)
	case *ast.GenDecl:
		return reads.genDeclNames(typed)
	default:
		return nil
	}
}

// Methods are left out, since a method can satisfy an interface without
// being called by name, and so are the functions go runs by name.
func (reads *nameReads) funcName(funcDecl *ast.FuncDecl) []declaredName {
	if funcDecl.Recv != nil || calledByGo(funcDecl.Name.Name) {
		return nil
	}

	obj := reads.packageObject(funcDecl.Name)
	if obj == nil {
		return nil
	}

	return []declaredName{{obj: obj, ident: funcDecl.Name, kind: funcKind, own: []ast.Node{funcDecl}}}
}

func (reads *nameReads) genDeclNames(genDecl *ast.GenDecl) []declaredName {
	if genDecl.Tok == token.TYPE {
		return reads.typeNames(genDecl)
	}

	if genDecl.Tok == token.VAR {
		return reads.valueNames(genDecl.Specs, varKind)
	}

	if genDecl.Tok != token.CONST || reads.repeatsValues(genDecl) {
		return nil
	}

	return reads.valueNames(genDecl.Specs, constKind)
}

func (reads *nameReads) valueNames(specs []ast.Spec, kind string) []declaredName {
	var names []declaredName

	for _, spec := range specs {
		if valueSpec, isValue := spec.(*ast.ValueSpec); isValue {
			names = append(names, reads.specNames(valueSpec, kind)...)
		}
	}

	return names
}

func (reads *nameReads) specNames(valueSpec *ast.ValueSpec, kind string) []declaredName {
	names := make([]declaredName, 0, len(valueSpec.Names))

	for _, ident := range valueSpec.Names {
		if obj := reads.packageObject(ident); obj != nil {
			names = append(names, declaredName{obj: obj, ident: ident, kind: kind, own: []ast.Node{valueSpec}})
		}
	}

	return names
}

// A type's methods name it in their receivers, so they count as part of its
// declaration, and a type only its own methods name is still reported.
func (reads *nameReads) typeNames(genDecl *ast.GenDecl) []declaredName {
	var names []declaredName

	for _, spec := range genDecl.Specs {
		typeSpec, isType := spec.(*ast.TypeSpec)
		if !isType {
			continue
		}

		obj := reads.packageObject(typeSpec.Name)
		if obj == nil {
			continue
		}

		own := slices.Concat([]ast.Node{typeSpec}, reads.methods[typeSpec.Name.Name])
		names = append(names, declaredName{obj: obj, ident: typeSpec.Name, kind: typeKind, own: own})
	}

	return names
}

// A blank name joins no scope, so it is never a candidate, and unused does
// not count it toward its group either.
func (reads *nameReads) packageObject(ident *ast.Ident) types.Object {
	obj := reads.pass.TypesInfo.Defs[ident]
	if obj == nil || obj.Parent() != reads.pass.Pkg.Scope() {
		return nil
	}

	return obj
}

// repeatsValues reports whether a const group uses iota or repeats a value
// implicitly. Such a group enumerates a sequence, and deleting an unread
// member would shift or change the values of the members after it.
func (reads *nameReads) repeatsValues(genDecl *ast.GenDecl) bool {
	return slices.ContainsFunc(genDecl.Specs, func(spec ast.Spec) bool {
		valueSpec, isValue := spec.(*ast.ValueSpec)

		return isValue && (len(valueSpec.Values) == 0 || slices.ContainsFunc(valueSpec.Values, reads.usesIota))
	})
}

func (reads *nameReads) usesIota(expr ast.Expr) bool {
	universeIota := types.Universe.Lookup("iota")

	for node := range ast.Preorder(expr) {
		if ident, isIdent := node.(*ast.Ident); isIdent && reads.pass.TypesInfo.Uses[ident] == universeIota {
			return true
		}
	}

	return false
}

// isRead reports whether the pass refers to name outside its own
// declaration, or a .s file reads it when it is a constant.
func (reads *nameReads) isRead(name declaredName) bool {
	if _, isConst := name.obj.(*types.Const); isConst && reads.asm[name.obj.Name()] {
		return true
	}

	return slices.ContainsFunc(reads.uses[name.obj], func(pos token.Pos) bool {
		return !name.inOwnDecl(pos)
	})
}

func (name declaredName) inOwnDecl(pos token.Pos) bool {
	return slices.ContainsFunc(name.own, func(node ast.Node) bool {
		return node.Pos() <= pos && pos < node.End()
	})
}

// readByExternalTests reports whether the directory's external _test package
// reads an exported name. The driver checks that package in a pass of its
// own, so this pass parses its files, and only when a name is still unread.
func (reads *nameReads) readByExternalTests(name declaredName) bool {
	if !name.ident.IsExported() || strings.HasSuffix(reads.pass.Pkg.Name(), "_test") {
		return false
	}

	if reads.external == nil {
		reads.external = externalTestReads(reads.pass)
	}

	return reads.external[name.ident.Name]
}

func externalTestReads(pass *analysis.Pass) map[string]bool {
	names := make(map[string]bool)
	external := pass.Pkg.Name() + "_test"

	for _, path := range siblingTestFiles(pass) {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil || file.Name.Name != external {
			continue
		}

		addImportReads(names, file, pass.Pkg)
	}

	return names
}

// addImportReads adds the names file reads from pkg. Under a dot import any
// identifier may be one of them, so every identifier counts, which can keep a
// name quiet but never reports one.
func addImportReads(names map[string]bool, file *ast.File, pkg *types.Package) {
	dotted := dotImports(file, pkg)
	alias := importAlias(file, pkg)

	if !dotted && alias == "" {
		return
	}

	for node := range ast.Preorder(file) {
		if name, read := importedRead(node, alias, dotted); read {
			names[name] = true
		}
	}
}

// dotImports covers the case importAlias leaves out, since a dot import gives
// no selector to match.
func dotImports(file *ast.File, pkg *types.Package) bool {
	return slices.ContainsFunc(file.Imports, func(spec *ast.ImportSpec) bool {
		return spec.Name != nil && spec.Name.Name == "." && strings.Trim(spec.Path.Value, "`\"") == pkg.Path()
	})
}

func importedRead(node ast.Node, alias string, dotted bool) (string, bool) {
	switch typed := node.(type) {
	case *ast.Ident:
		return typed.Name, dotted
	case *ast.SelectorExpr:
		pkgIdent, isIdent := typed.X.(*ast.Ident)

		return typed.Sel.Name, isIdent && alias != "" && pkgIdent.Name == alias
	default:
		return "", false
	}
}

// calledByGo reports whether the toolchain calls a function by its name:
// init, TestMain, and the Test, Benchmark, Fuzz, and Example functions that
// go test finds. Like cmd/go, it takes TestFoo, Test, Test_foo, and Test386
// as tests, and not Testfoo.
func calledByGo(name string) bool {
	if name == "init" || name == testMainName {
		return true
	}

	return slices.ContainsFunc([]string{testPrefix, benchmarkPrefix, fuzzPrefix, examplePrefix}, func(prefix string) bool {
		suffix, found := strings.CutPrefix(name, prefix)
		first, _ := utf8.DecodeRuneInString(suffix)

		return found && !unicode.IsLower(first)
	})
}
