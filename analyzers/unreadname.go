package analyzers

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/build"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/scanner"
	"unicode"

	"golang.org/x/tools/go/analysis"
)

// asmConstPrefix starts the name a .s file reads a constant by. The compiler
// writes `#define const_<name>` into go_asm.h for every package constant that
// is not a float or complex.
const asmConstPrefix = "const_"

// These constants spell each kind a diagnostic names as its declaring keyword.
const (
	constKind = "const"
	varKind   = "var"
	funcKind  = "func"
	typeKind  = "type"
)

// unreadNameAnalyzer flags package-level names nothing reads. It covers two
// gaps in golangci-lint's unused: unused marks a whole const group used once
// one member is, and golangci-lint's ExportedIsUsed setting makes it treat
// every exported name as used, even one in a _test.go file that nothing
// reads. The test-file check reports unread unexported names too, which
// unused also catches.
func unreadNameAnalyzer() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "unreadname",
		Doc:  "flags an unread unexported constant in a used const group or a package-level test declaration that no test reads",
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

// nameReads answers whether a pass reads a package-level name. The unloaded
// and external maps also keep possible reads in Go files outside the pass.
type nameReads struct {
	pass      *analysis.Pass
	uses      map[types.Object][]token.Pos
	asm       map[string]bool
	unloaded  map[string]bool
	external  map[string]bool
	methods   map[string][]ast.Node
	linknamed map[string]bool
	asmHidden bool
}

// nameGroup holds the names one check decides together: a run of constants
// unused keeps or drops as a whole, or the names of one test-file
// declaration.
type nameGroup struct {
	check func([]declaredName)
	names []declaredName
}

// runUnreadName checks the non-test files in the plain variant and in
// the test variant alike, because a driver run with -test=false, or
// golangci-lint with run.tests: false, loads only the plain one. Where both
// run, plain-text output prints a diagnostic reported at the same position
// once, but -json lists it under each package.
func runUnreadName(pass *analysis.Pass) (any, error) {
	dir := unreadPackageDir(pass)
	// A run on named files loads only those files, as command-line-arguments
	// and its external test package command-line-arguments_test, so a reader
	// in a sibling file never reaches the pass.
	if pass.Pkg == nil || dir == "" || strings.TrimSuffix(pass.Pkg.Path(), "_test") == "command-line-arguments" {
		return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
	}

	reads := &nameReads{
		pass:      pass,
		uses:      packageUses(pass),
		methods:   methodsByReceiver(pass.Files),
		linknamed: make(map[string]bool),
	}

	for _, file := range pass.Files {
		reads.addLinknameLocals(file)
		reads.addLinknameTargets(file)
	}

	// A sibling test that does not parse fails the scan below, so a package
	// with nothing to report skips it.
	groups := reads.candidates(dir)
	if len(groups) == 0 {
		return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
	}

	if err := reads.readOtherFiles(dir); err != nil {
		return nil, err
	}

	for _, group := range groups {
		group.check(group.names)
	}

	return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
}

// candidates lists, in file order, the names a check could report.
func (reads *nameReads) candidates(dir string) []nameGroup {
	var groups []nameGroup

	for _, file := range reads.pass.Files {
		groupsOf := reads.constRuns
		if isRealTestFile(reads.pass, file, dir) {
			exported := wasmExports(file)
			groupsOf = func(decl ast.Decl) []nameGroup { return reads.testDeclGroup(exported, decl) }
		}

		for _, decl := range file.Decls {
			groups = append(groups, groupsOf(decl)...)
		}
	}

	return groups
}

// readOtherFiles collects the reads in files the pass does not type-check:
// assembly, other build variants, and sibling tests.
func (reads *nameReads) readOtherFiles(dir string) error {
	asm, complete, err := asmReads(reads.pass, dir)
	if err != nil {
		return err
	}

	reads.asm = asm
	reads.asmHidden = !complete
	reads.unloaded = make(map[string]bool)
	reads.external = make(map[string]bool)

	return reads.scanUnloadedGoFiles(dir)
}

// isRealTestFile reads the unadjusted name, because a //line directive can
// point a generated file at a source with another name.
func isRealTestFile(pass *analysis.Pass, file *ast.File, dir string) bool {
	path := pass.Fset.File(file.FileStart).Name()

	return !overlayReplacement(path, dir) && strings.HasSuffix(path, "_test.go")
}

// overlayReplacement reports whether go vet listed path as an -overlay
// replacement, whose name says nothing about the file it replaces: a file
// outside dir, or one Go never loads because its name starts with _ or .
func overlayReplacement(path, dir string) bool {
	base := filepath.Base(path)

	return vetToolMode() && (filepath.Dir(path) != dir || strings.HasPrefix(base, "_") || strings.HasPrefix(base, "."))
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

// asmReads reads the .s files of every build variant and the headers they
// include. An unreadable file is an error, since skipping it would report
// the names it reads. It reports false for a file that may hide a .s file,
// or for an include outside dir and the toolchain's headers, which an -I
// in -asmflags can reach.
func asmReads(pass *analysis.Pass, dir string) (map[string]bool, bool, error) {
	names := make(map[string]bool)
	listed := slices.Concat(pass.OtherFiles, pass.IgnoredFiles)
	pending := slices.DeleteFunc(slices.Clone(listed), func(path string) bool { return filepath.Ext(path) != ".s" })
	seen := make(map[string]bool)
	complete := !slices.ContainsFunc(listed, func(path string) bool { return mayHideAsm(path, dir) })

	for len(pending) > 0 {
		path := pending[len(pending)-1]
		pending = pending[:len(pending)-1]

		// Headers can include each other, so a cycle would never drain.
		if seen[path] {
			continue
		}

		seen[path] = true

		content, err := readAsmFile(pass, listed, path)
		if err != nil {
			return nil, false, err
		}

		found, hidden := resolveAsmIncludes(dir, listed, addAsmIdents(names, content))
		pending = append(pending, found...)
		complete = complete && !hidden
	}

	return names, complete, nil
}

// mayHideAsm reports whether path may be a .s file that vet lists under an
// -overlay replacement's own path, which go build assembles. The go command
// lists only .go files and the kinds go/build sorts by extension, so any
// other kind is a replacement, and a known non-Go kind is one only when
// overlayReplacement says so.
func mayHideAsm(path, dir string) bool {
	switch filepath.Ext(path) {
	case ".go", ".s":
		return false
	case ".c", ".cc", ".cpp", ".cxx", ".m", ".h", ".hh", ".hpp", ".hxx",
		".f", ".F", ".for", ".f90", ".S", ".sx", ".swig", ".swigcxx", ".syso":
		return overlayReplacement(path, dir)
	default:
		return true
	}
}

// resolveAsmIncludes resolves each include the way the assembler does under
// go build: it runs in dir and opens an include as written before it tries
// its -I path. It reports whether an include is neither there nor among the
// toolchain's headers.
func resolveAsmIncludes(dir string, listed, includes []string) ([]string, bool) {
	var (
		found  []string
		hidden bool
	)

	for _, include := range includes {
		includePath := include
		if !filepath.IsAbs(includePath) {
			includePath = filepath.Join(dir, includePath)
		}

		switch {
		case slices.Contains(listed, includePath) || !missingFile(includePath):
			found = append(found, includePath)
		case !toolchainHeader(include):
			hidden = true
		}
	}

	return found, hidden
}

// readAsmFile reads a listed file through the pass, which keeps the driver's
// overlays and rejects any path it did not list, and any other file from
// disk.
func readAsmFile(pass *analysis.Pass, listed []string, path string) ([]byte, error) {
	readFile := os.ReadFile
	if slices.Contains(listed, path) {
		readFile = passReadFile(pass)
	}

	content, err := readFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}

	return content, nil
}

// missingFile leaves any other stat error to the read, which reports it.
func missingFile(path string) bool {
	_, err := os.Stat(path)

	return errors.Is(err, fs.ErrNotExist)
}

// toolchainHeader reports whether include is on the -I path go build always
// passes the assembler: go_asm.h in the object directory, or a header in
// GOROOT/pkg/include, which defines no const_ names. With no GOROOT to look
// in, the answer is false, so the include withholds reports instead of
// risking a false one.
func toolchainHeader(include string) bool {
	if filepath.Clean(include) == "go_asm.h" {
		return true
	}

	goroot := build.Default.GOROOT
	if goroot == "" {
		return false
	}

	_, err := os.Stat(filepath.Join(goroot, "pkg", "include", include))

	return err == nil
}

// passReadFile falls back to os.ReadFile, since the analysis API leaves
// pass.ReadFile optional for a driver.
func passReadFile(pass *analysis.Pass) func(string) ([]byte, error) {
	if pass.ReadFile != nil {
		return pass.ReadFile
	}

	return os.ReadFile
}

type asmToken struct {
	text string
	kind rune
}

// addAsmIdents records every identifier, because a const_ macro, a struct
// layout macro, and a package symbol all reach assembly as one. It skips a
// file-local symbol and the function a TEXT line declares, and returns the
// names the file's #include lines give.
func addAsmIdents(names map[string]bool, content []byte) []string {
	var includes []string

	tokens := scanAsmTokens(content)
	for index, tok := range tokens {
		if tok.kind == scanner.Ident && !fileLocalSymbol(tokens[index+1:]) && !textSymbol(tokens[:index]) {
			names[tok.text] = true
		}

		if include, err := strconv.Unquote(tok.text); err == nil && tok.kind == scanner.String && index >= 2 &&
			tokens[index-2].text == "#" && tokens[index-1].text == "include" {
			includes = append(includes, include)
		}
	}

	return includes
}

// scanAsmTokens scans the way the assembler does, so a name in a comment
// reads nothing and a non-ASCII name stays whole.
func scanAsmTokens(content []byte) []asmToken {
	var (
		scan   scanner.Scanner
		tokens []asmToken
	)

	scan.Init(bytes.NewReader(content))
	scan.Mode = scanner.ScanChars | scanner.ScanFloats | scanner.ScanIdents | scanner.ScanInts |
		scanner.ScanStrings | scanner.ScanComments | scanner.SkipComments
	scan.IsIdentRune = isAsmIdentRune
	scan.Error = func(*scanner.Scanner, string) {}

	for tok := scan.Scan(); tok != scanner.EOF; tok = scan.Scan() {
		tokens = append(tokens, asmToken{kind: tok, text: scan.TokenText()})
	}

	return tokens
}

// fileLocalSymbol reports whether the tokens after a symbol give the <>
// suffix, which keeps the symbol visible only in its own file, so it names
// nothing in Go. An ABI selector such as <ABIInternal> still names the Go
// function.
func fileLocalSymbol(next []asmToken) bool {
	return len(next) >= 2 && next[0].text == "<" && next[1].text == ">"
}

// textSymbol reports whether the tokens before a symbol end in TEXT, whose
// first operand declares the function the body implements instead of
// reading it. A CALL or JMP to the function still reads it.
func textSymbol(previous []asmToken) bool {
	return len(previous) > 0 && previous[len(previous)-1].text == "TEXT"
}

// isAsmIdentRune follows cmd/asm, where a middle dot and a division slash
// stand for the period and slash in a symbol name.
func isAsmIdentRune(char rune, index int) bool {
	switch {
	case unicode.IsLetter(char), char == '_', char == '·', char == '∕':
		return true
	default:
		return index > 0 && unicode.IsDigit(char)
	}
}

// scanUnloadedGoFiles reads other build variants and sibling tests once.
// The driver can supply overlays for its ignored files. Sibling tests
// outside the pass have to come from the package directory.
func (reads *nameReads) scanUnloadedGoFiles(dir string) error {
	pass := reads.pass
	seen := make(map[string]bool, len(pass.Files)+len(pass.IgnoredFiles))

	for _, file := range pass.Files {
		seen[pass.Fset.File(file.FileStart).Name()] = true
	}

	for _, path := range pass.IgnoredFiles {
		seen[path] = true

		if !strings.HasSuffix(path, ".go") {
			continue
		}

		content, err := passReadFile(pass)(path)
		if err != nil {
			return fmt.Errorf("reading %s: %w", path, err)
		}

		if err := reads.parseGoReads(path, content); err != nil {
			return err
		}
	}

	return reads.scanSiblingTests(dir, seen)
}

// go vet runs its tool in the package directory, and with -overlay it hands
// the pass each replaced file at the replacement's own path, so no file path
// can be trusted there. cgo can replace the package's Go files with
// extensionless build-cache entries. Its generated copy carries the original
// package clause position.
func unreadPackageDir(pass *analysis.Pass) string {
	if vetToolMode() {
		wd, err := os.Getwd()
		if err != nil {
			return ""
		}

		return wd
	}

	for _, file := range pass.Files {
		path := pass.Fset.File(file.FileStart).Name()
		if strings.HasSuffix(path, ".go") {
			return filepath.Dir(path)
		}
	}

	for _, file := range pass.Files {
		path := pass.Fset.Position(file.Package).Filename
		if filepath.IsAbs(path) && strings.HasSuffix(path, ".go") {
			return filepath.Dir(path)
		}
	}

	return ""
}

// vetToolMode repeats the check multichecker.Main runs before it hands a go
// vet config file to unitchecker.
func vetToolMode() bool {
	args := flag.Args()

	return len(args) == 1 && strings.HasSuffix(args[0], ".cfg")
}

// scanSiblingTests covers test files the pass never mentions, such as the
// external tests beside the package under test. The seen set holds the files
// the pass loaded or listed as ignored, which are skipped.
func (reads *nameReads) scanSiblingTests(dir string, seen map[string]bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("listing sibling tests: %w", err)
	}

	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || !strings.HasSuffix(name, "_test.go") {
			continue
		}

		path := filepath.Join(dir, name)
		if seen[path] {
			continue
		}

		// Go's loader follows a symlink here and skips one to a directory,
		// which would not parse.
		info, err := os.Stat(path)
		if err != nil {
			return fmt.Errorf("checking sibling test: %w", err)
		}

		if !info.Mode().IsRegular() {
			continue
		}

		if err := reads.parseGoReads(path, nil); err != nil {
			return err
		}
	}

	return nil
}

// parseGoReads ignores a file from an unrelated package before it looks at
// the parse error, because a broken file there says nothing about this
// package.
func (reads *nameReads) parseGoReads(path string, src any) error {
	pkg := reads.pass.Pkg
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution|parser.ParseComments)

	// An excluded generator can belong to another package entirely.
	if file != nil && file.Name.Name != "" && !siblingPackage(pkg.Name(), file.Name.Name) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("parsing %s: %w", path, err)
	}

	reads.addLinknameTargets(file)

	switch file.Name.Name {
	case pkg.Name():
		addIdents(reads.unloaded, file, localBindings(file, fset))
		reads.addLinknameLocals(file)
	case pkg.Name() + "_test":
		reads.addImportReads(file, fset, filepath.Dir(path))
	}

	return nil
}

// siblingPackage reports whether a file in package fileName can reach names
// in package pkgName. An internal test can reach an external test package
// only through a //go:linkname target, since importing it would be a cycle.
func siblingPackage(pkgName, fileName string) bool {
	tested, external := strings.CutSuffix(pkgName, "_test")

	return fileName == pkgName || fileName == pkgName+"_test" || (external && fileName == tested)
}

// addIdents skips an identifier that bound resolves, since it names a
// declaration in file instead of one in the package.
func addIdents(names map[string]bool, file *ast.File, bound map[*ast.Ident]types.Object) {
	ast.PreorderStack(file, nil, func(node ast.Node, stack []ast.Node) bool {
		if ident, isIdent := node.(*ast.Ident); isIdent && bound[ident] == nil && identifierRead(ident, stack[len(stack)-1]) {
			names[ident.Name] = true
		}

		return true
	})
}

// identifierRead reports false for an identifier that parent declares, uses as
// a label, or selects. addImportReads looks at selected names separately,
// since an external test reads the package through them.
func identifierRead(ident *ast.Ident, parent ast.Node) bool {
	switch syntax := parent.(type) {
	case *ast.File, *ast.ImportSpec, *ast.BranchStmt:
		return false
	case *ast.AssignStmt:
		return syntax.Tok != token.DEFINE || !slices.Contains(syntax.Lhs, ast.Expr(ident))
	case *ast.RangeStmt:
		return syntax.Tok != token.DEFINE || (ident != syntax.Key && ident != syntax.Value)
	case *ast.SelectorExpr:
		return syntax.Sel != ident
	case *ast.FuncDecl:
		return syntax.Name != ident
	case *ast.TypeSpec:
		return syntax.Name != ident
	case *ast.ValueSpec:
		return !slices.Contains(syntax.Names, ident)
	case *ast.Field:
		return !slices.Contains(syntax.Names, ident)
	case *ast.LabeledStmt:
		return syntax.Label != ident
	default:
		return true
	}
}

// addLinknameLocals reads every comment group, not only a declaration's doc,
// because a //go:linkname directive can sit anywhere in the file. The
// compiler looks its local name up in the package scope, so a directive in
// another build variant's file keeps a name a shared file declares.
func (reads *nameReads) addLinknameLocals(file *ast.File) {
	for _, group := range file.Comments {
		addLinknamed(reads.linknamed, group)
	}
}

// addLinknamed records the local name of each directive, which the one-name
// push form and the two-name pull form both give first.
func addLinknamed(names map[string]bool, group *ast.CommentGroup) {
	for _, comment := range group.List {
		if fields := strings.Fields(comment.Text); len(fields) >= 2 && linknameDirective(fields[0]) {
			names[fields[1]] = true
		}
	}
}

// linknameDirective accepts //go:linknamestd too, which cmd/compile records
// as it does //go:linkname. The linker limits its pulls only for symbols the
// standard library defines.
func linknameDirective(word string) bool {
	return word == "//go:linkname" || word == "//go:linknamestd"
}

// addLinknameTargets records each name a two-name linkname directive pulls
// from this package, in pass files and outside files alike. The pull
// links even when the target is unexported and carries no directive of its
// own, since that directive is optional.
func (reads *nameReads) addLinknameTargets(file *ast.File) {
	for _, group := range file.Comments {
		for _, comment := range group.List {
			reads.addLinknameTarget(comment.Text)
		}
	}
}

// A method target such as pkg.(*T).m leaves more than an identifier after
// the package path, so it names no package-level name.
func (reads *nameReads) addLinknameTarget(text string) {
	fields := strings.Fields(text)
	if len(fields) != 3 || !linknameDirective(fields[0]) {
		return
	}

	// A linker symbol escapes a dot in the final path segment, so
	// gopkg.in/yaml.v2 reads gopkg.in/yaml%2ev2. A malformed escape is
	// nothing PathToPrefix writes, so it names no package of ours.
	target, err := url.PathUnescape(fields[2])
	if err != nil {
		return
	}

	if name, found := strings.CutPrefix(target, reads.pass.Pkg.Path()+"."); found && token.IsIdentifier(name) {
		reads.linknamed[name] = true
	}
}

// methodsByReceiver covers all files together, because a type's methods can
// be spread over several of them.
func methodsByReceiver(files []*ast.File) map[string][]ast.Node {
	methods := make(map[string][]ast.Node)

	for _, file := range files {
		addMethods(methods, file)
	}

	return methods
}

// addMethods adds the methods of one file to the shared map. A receiver
// whose type cannot be named is skipped.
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

// constRuns leaves out a run with no unexported constant, since an exported
// one is never reported, and a run of one, which can never be reported
// because no other member keeps it.
func (reads *nameReads) constRuns(decl ast.Decl) []nameGroup {
	genDecl, isGen := decl.(*ast.GenDecl)
	if !isGen || genDecl.Tok != token.CONST || reads.repeatsValues(genDecl) {
		return nil
	}

	var groups []nameGroup

	for _, specs := range unusedConstGroups(reads.pass.Fset, genDecl.Specs) {
		consts := reads.valueNames(specs, constKind)
		if len(consts) > 1 && slices.ContainsFunc(consts, func(name declaredName) bool { return !name.ident.IsExported() }) {
			groups = append(groups, nameGroup{names: consts, check: reads.checkConstRun})
		}
	}

	return groups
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
// nothing reads, once another member is exported or seen read. A group with
// neither is unused's to report. A header the pass cannot open only keeps a
// member it may read quiet, so it never starts the check.
func (reads *nameReads) checkConstRun(consts []declaredName) {
	if !slices.ContainsFunc(consts, reads.keptByUnused) {
		return
	}

	for _, name := range consts {
		if !name.ident.IsExported() && !reads.isRead(name) {
			reads.pass.Reportf(name.ident.Pos(), "constant %s is never read; delete it", name.ident.Name)
		}
	}
}

// keptByUnused counts an exported name as used, as golangci-lint's
// ExportedIsUsed setting makes unused do.
func (reads *nameReads) keptByUnused(name declaredName) bool {
	return name.ident.IsExported() || reads.seenRead(name)
}

// testDeclGroup returns no group for a declaration without checkable names,
// so the caller never handles an empty one.
func (reads *nameReads) testDeclGroup(wasmExported map[*ast.FuncDecl]bool, decl ast.Decl) []nameGroup {
	names := reads.testFileNames(wasmExported, decl)
	if len(names) == 0 {
		return nil
	}

	return []nameGroup{{names: names, check: reads.checkTestNames}}
}

// checkTestNames judges each name on its own. Outside tests, checkConstRun
// reports an unread constant only when another constant in its group is
// exported or read.
func (reads *nameReads) checkTestNames(names []declaredName) {
	for _, name := range names {
		if !reads.isRead(name) {
			reads.reportTestName(name)
		}
	}
}

// A nonconstant initializer can do work such as registering a flag or
// receiving from a channel even when no test reads its result.
func (reads *nameReads) reportTestName(name declaredName) {
	var advice string

	switch {
	case name.kind != varKind:
		advice = "; delete it"
	case len(name.own) > 0:
		if expr, ok := name.own[0].(ast.Expr); ok && reads.pass.TypesInfo.Types[expr].Value == nil {
			advice = "; use _ to keep the initializer if its effects are needed"
		}
	}

	reads.pass.Reportf(name.ident.Pos(), "%s %s in a _test.go file is never read by the package's tests%s", name.kind, name.ident.Name, advice)
}

// testFileNames returns nil for a declaration it cannot read, such as the
// placeholder the parser leaves after a syntax error.
func (reads *nameReads) testFileNames(wasmExported map[*ast.FuncDecl]bool, decl ast.Decl) []declaredName {
	switch typed := decl.(type) {
	case *ast.FuncDecl:
		return reads.funcName(wasmExported, typed)
	case *ast.GenDecl:
		return reads.genDeclNames(typed)
	default:
		return nil
	}
}

// Methods are left out, since a method can satisfy an interface without
// being called by name, and so are the functions go runs by name and the
// //go:wasmexport functions the wasm host calls.
func (reads *nameReads) funcName(wasmExported map[*ast.FuncDecl]bool, funcDecl *ast.FuncDecl) []declaredName {
	if funcDecl.Recv != nil || calledByGo(funcDecl.Name.Name) || wasmExported[funcDecl] {
		return nil
	}

	obj := reads.packageObject(funcDecl.Name)
	if obj == nil {
		return nil
	}

	return []declaredName{{obj: obj, ident: funcDecl.Name, kind: funcKind, own: []ast.Node{funcDecl}}}
}

// genDeclNames leaves out a constant group that uses iota or repeats a value
// implicitly, because removing one name there can change the others.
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

// valueNames takes kind from the caller, because a value spec does not
// record whether it came from var or const.
func (reads *nameReads) valueNames(specs []ast.Spec, kind string) []declaredName {
	var names []declaredName

	for _, spec := range specs {
		if valueSpec, isValue := spec.(*ast.ValueSpec); isValue {
			names = append(names, reads.specNames(valueSpec, kind)...)
		}
	}

	return names
}

// specNames skips a name without a package-level object, which leaves out
// the blank identifier.
func (reads *nameReads) specNames(valueSpec *ast.ValueSpec, kind string) []declaredName {
	names := make([]declaredName, 0, len(valueSpec.Names))

	for index, ident := range valueSpec.Names {
		if obj := reads.packageObject(ident); obj != nil {
			names = append(names, declaredName{obj: obj, ident: ident, kind: kind, own: ownValue(valueSpec, index)})
		}
	}

	return names
}

// ownValue gives each name only its own initializer, so in `const width,
// Limit = 4, width + 1` Limit's value reads width. One call that returns
// several values belongs to every name it initializes.
func ownValue(valueSpec *ast.ValueSpec, index int) []ast.Node {
	switch len(valueSpec.Values) {
	case 0:
		return nil
	case len(valueSpec.Names):
		return []ast.Node{valueSpec.Values[index]}
	default:
		return []ast.Node{valueSpec.Values[0]}
	}
}

// A type's methods name it in their receivers, so they count as part of its
// declaration, and a type only its own methods name is still reported. An
// alias is the exception: its methods belong to the type it names and stay
// callable after the alias goes, so their receivers read it.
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

		own := []ast.Node{typeSpec}
		if !typeSpec.Assign.IsValid() {
			own = append(own, reads.methods[typeSpec.Name.Name]...)
		}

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

// repeatsValues reports whether a const group uses iota in a value or a
// type, or repeats a value implicitly. Such a group enumerates a sequence,
// and deleting an unread member would shift or change the values or types of
// the members after it.
func (reads *nameReads) repeatsValues(genDecl *ast.GenDecl) bool {
	return slices.ContainsFunc(genDecl.Specs, func(spec ast.Spec) bool {
		valueSpec, isValue := spec.(*ast.ValueSpec)

		return isValue && (len(valueSpec.Values) == 0 || reads.usesIota(valueSpec))
	})
}

// The type checker sets iota before it checks a constant's explicit type, so
// the type can read iota as well as the values can. The spec's names are
// definitions, which never match a use of iota.
func (reads *nameReads) usesIota(valueSpec *ast.ValueSpec) bool {
	universeIota := types.Universe.Lookup("iota")

	for node := range ast.Preorder(valueSpec) {
		if ident, isIdent := node.(*ast.Ident); isIdent && reads.pass.TypesInfo.Uses[ident] == universeIota {
			return true
		}
	}

	return false
}

// isRead also counts a name that a header the pass cannot open may read,
// which is any name with a symbol asmSymbols gives.
func (reads *nameReads) isRead(name declaredName) bool {
	return reads.seenRead(name) || (reads.asmHidden && len(asmSymbols(name.obj)) > 0)
}

// seenRead reports whether anything outside name's own declaration refers to
// it: the pass, a Go file it does not type-check, or assembly or a header it
// includes, by any symbol asmSymbols gives. A //go:linkname local name or
// target counts as read, since the linker can reach it.
func (reads *nameReads) seenRead(name declaredName) bool {
	if reads.unloaded[name.obj.Name()] || reads.linknamed[name.obj.Name()] || (name.ident.IsExported() && reads.external[name.obj.Name()]) {
		return true
	}

	if slices.ContainsFunc(asmSymbols(name.obj), func(symbol string) bool { return reads.asm[symbol] }) {
		return true
	}

	return slices.ContainsFunc(reads.uses[name.obj], func(pos token.Pos) bool {
		return !name.inOwnDecl(pos)
	})
}

// asmSymbols mirrors cmd/compile's go_asm.h output: a const_ macro for a
// constant that is not a float or complex, and a size macro plus one offset
// macro per non-blank field for a struct type. A var or func is reached by
// ·name or by its package-qualified symbol. Other names have no form assembly
// can read.
func asmSymbols(obj types.Object) []string {
	switch obj := obj.(type) {
	case *types.Const:
		if kind := obj.Val().Kind(); kind == constant.Float || kind == constant.Complex {
			return nil
		}

		return []string{asmConstPrefix + obj.Name()}
	case *types.TypeName:
		return structLayoutMacros(obj)
	case *types.Var, *types.Func:
		// The test build passes the import path to the assembler as the
		// symbol prefix, even for a main package.
		path := strings.NewReplacer("/", "∕", ".", "·").Replace(obj.Pkg().Path())

		return []string{"·" + obj.Name(), path + "·" + obj.Name()}
	default:
		return nil
	}
}

// structLayoutMacros gives nil for a type that is not a struct, because
// go_asm.h writes layout macros only for structs.
func structLayoutMacros(typeName *types.TypeName) []string {
	fields, isStruct := typeName.Type().Underlying().(*types.Struct)
	if !isStruct {
		return nil
	}

	macros := []string{typeName.Name() + "__size"}

	for field := range fields.Fields() {
		if field.Name() != "_" {
			macros = append(macros, typeName.Name()+"_"+field.Name())
		}
	}

	return macros
}

// inOwnDecl reports whether pos falls inside one of the name's own nodes, such
// as its initializer, its function, or a method of its type. A mention there
// does not count as a read.
func (name declaredName) inOwnDecl(pos token.Pos) bool {
	return slices.ContainsFunc(name.own, func(node ast.Node) bool {
		return node.Pos() <= pos && pos < node.End()
	})
}

// Unqualified reads can resolve to a dot import even when the parser leaves
// them unresolved. One file can import the package under several names. dir
// is the directory holding file, against which a local import resolves.
func (reads *nameReads) addImportReads(file *ast.File, fset *token.FileSet, dir string) {
	names := importNames(file, reads.pass.Pkg, dir)
	if len(names) == 0 {
		return
	}

	bound := localBindings(file, fset)
	if slices.Contains(names, ".") {
		addIdents(reads.external, file, bound)
	}

	for node := range ast.Preorder(file) {
		if selector, isSelector := node.(*ast.SelectorExpr); isSelector && importedRead(selector, names, bound) {
			reads.external[selector.Sel.Name] = true
		}
	}
}

// localBindings drops a binding to a predeclared name such as max, because a
// package-level name shadows it once the whole package is checked, so the
// identifier can still read that name. It drops an unrenamed import's binding
// too, because with no importer the checker guesses that name from the path,
// so math/rand/v2 binds v2.
func localBindings(file *ast.File, fset *token.FileSet) map[*ast.Ident]types.Object {
	info := types.Info{
		Uses:      make(map[*ast.Ident]types.Object),
		Implicits: make(map[ast.Node]types.Object),
	}
	config := types.Config{Error: func(error) {}}

	// Local bindings suffice to reject shadowed aliases. Dependencies and
	// sibling files can be absent, so retain the bindings found despite errors.
	_, _ = config.Check(file.Name.Name, fset, []*ast.File{file}, &info)

	guessed := make(map[types.Object]bool, len(file.Imports))
	for _, spec := range file.Imports {
		if pkgName, implicit := info.Implicits[spec]; implicit {
			guessed[pkgName] = true
		}
	}

	maps.DeleteFunc(info.Uses, func(_ *ast.Ident, obj types.Object) bool {
		return obj.Parent() == types.Universe || guessed[obj]
	})

	return info.Uses
}

// names can hold a dot or blank import name, since neither can be a
// selector's operand in code that compiles.
func importedRead(selector *ast.SelectorExpr, names []string, uses map[*ast.Ident]types.Object) bool {
	pkgIdent, isIdent := selector.X.(*ast.Ident)
	if !isIdent || !slices.Contains(names, pkgIdent.Name) {
		return false
	}

	switch uses[pkgIdent].(type) {
	case nil, *types.PkgName:
		return true
	default:
		return false
	}
}

// calledByGo reports whether the toolchain calls a function by its name:
// init, TestMain, and the Test, Benchmark, Fuzz, and Example functions that
// go test finds, such as TestFoo, Test, Test_foo, and Test386 but not
// Testfoo.
func calledByGo(name string) bool {
	return name == "init" || hasGoTestPrefix(name, testPrefix, benchmarkPrefix, fuzzPrefix, examplePrefix)
}

// wasmExports gives the functions a //go:wasmexport directive applies to,
// in one walk over the file. cmd/compile clears directives only when a
// declaration ends, so one anywhere after the previous declaration applies
// to the func, blank line or not.
func wasmExports(file *ast.File) map[*ast.FuncDecl]bool {
	directives := wasmExportGroups(file)
	exported := make(map[*ast.FuncDecl]bool, min(len(directives), len(file.Decls)))
	after := file.Name.End()

	for _, decl := range file.Decls {
		next, _ := slices.BinarySearch(directives, after+1)
		if funcDecl, isFunc := decl.(*ast.FuncDecl); isFunc && next < len(directives) && directives[next] < funcDecl.Pos() {
			exported[funcDecl] = true
		}

		after = decl.End()
	}

	return exported
}

// wasmExportGroups gives, in source order, the start of each comment group
// holding a directive. A group holds no token, so it sits wholly inside one
// declaration or wholly between two, and its start places every directive in
// it. It matches by prefix, as the noder does, because the directive carries
// the export name, which need not match the Go name.
func wasmExportGroups(file *ast.File) []token.Pos {
	var starts []token.Pos

	for _, group := range file.Comments {
		if slices.ContainsFunc(group.List, func(comment *ast.Comment) bool {
			return strings.HasPrefix(comment.Text, "//go:wasmexport ")
		}) {
			starts = append(starts, group.Pos())
		}
	}

	return starts
}
