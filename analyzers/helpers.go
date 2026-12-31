package analyzers

import (
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
	"golang.org/x/tools/go/types/typeutil"
)

// testingPkgPath is the import path for the standard testing package,
// extracted as a constant to satisfy goconst across benchmark analyzers.
const testingPkgPath = "testing"

// Shared package paths used across multiple analyzers.
const (
	bytesPkgPath    = "bytes"
	contextPkgPath  = "context"
	httpPkgPath     = "net/http"
	httptestPkgPath = "net/http/httptest"
	ioPkgPath       = "io"
	reflectPkgPath  = "reflect"
	stringsPkgPath  = "strings"
	synctestPkgPath = "testing/synctest"
	syncPkgPath     = "sync"
	timePkgPath     = "time"
	tlsPkgPath      = "crypto/tls"
	urlPkgPath      = "net/url"
)

// contextTypeName is the name of the context package's Context type.
const contextTypeName = "Context"

// mainPkgName is the package name of an executable's entry package.
const mainPkgName = "main"

// Shared method and function names used across multiple analyzers.
const (
	benchmarkPrefix = "Benchmark"
	closeMethodName = "Close"
	fatalMethodName = "Fatal"
	readMethodName  = "Read"
	examplePrefix   = "Example"
	goMethodName    = "Go"
	fuzzPrefix      = "Fuzz"
	testPrefix      = "Test"
	containsFunc    = "Contains"
	errorName       = "Error"
	isFunc          = "Is"
	asFunc          = "As"
	newFunc         = "New"
	testMainFunc    = "TestMain"
)

// Several analyzers match these predeclared function names.
const (
	builtinAppend = "append"
	builtinLen    = "len"
	builtinPanic  = "panic"
)

// nilIdent is the predeclared identifier nil. nilArgument shares the
// spelling but is a shared-value key, not an identifier.
const nilIdent = "nil"

// synctestTestFunc is the name of synctest.Test, whose closure argument runs
// in a bubble. testPrefix shares its spelling but matches the start of a test
// function's name, not a whole callee name.
const synctestTestFunc = "Test"

// callMatcher names a function or method by the import path of its declaring
// package and its name.
type callMatcher struct {
	pkgPath  string
	funcName string
}

// testCallConfig holds the parameters for building an analyzer that flags
// calls in test files. Every such analyzer exempts synctest.Test closures.
// The optional fields narrow the match further.
type testCallConfig struct {
	// argMatches, when set, must also accept the call's arguments. It leads
	// the struct so govet's fieldalignment sees the pointer words packed.
	argMatches func(*ast.CallExpr, *types.Info) bool

	name    string
	doc     string
	message string

	matchers []callMatcher

	// skipWhenArgOf lists outer calls that carry their own diagnostic for
	// this shape. A matched call that is the first argument of one of them
	// is left to that analyzer, so one line is not reported twice.
	skipWhenArgOf []callMatcher

	// suggestsTContext marks a message that names t.Context(). The call is
	// skipped below Go 1.24, where the method does not exist, in TestMain and
	// Example functions, which have no testing value, and in Cleanup callbacks,
	// where t.Context() is already canceled. Other test-file functions stay in
	// scope, since a helper can take a testing parameter.
	suggestsTContext bool
}

// testCallAnalyzer builds an analyzer that flags calls matching cfg in test
// files.
func testCallAnalyzer(cfg *testCallConfig) *analysis.Analyzer {
	run := func(pass *analysis.Pass) (any, error) {
		if !hasTestFiles(pass) {
			return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
		}

		insp, castOK := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
		if !castOK {
			return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
		}

		nodeFilter := []ast.Node{
			(*ast.CallExpr)(nil),
		}

		insp.WithStack(nodeFilter, func(node ast.Node, push bool, stack []ast.Node) bool {
			if !push {
				return true
			}

			call, isCall := node.(*ast.CallExpr)
			if !isCall || !isTestFile(pass, call) || !cfg.matches(call, pass.TypesInfo) {
				return true
			}

			if cfg.exempt(pass, call, stack) {
				return true
			}

			pass.Reportf(call.Pos(), "%s", cfg.message)

			return true
		})

		return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
	}

	return &analysis.Analyzer{
		Name:     cfg.name,
		Doc:      cfg.doc,
		Run:      run,
		Requires: []*analysis.Analyzer{inspect.Analyzer},
	}
}

// matches reports whether call hits one of tc.matchers and, when argMatches
// is set, passes it too.
func (tc *testCallConfig) matches(call *ast.CallExpr, info *types.Info) bool {
	if !matchesAny(call, info, tc.matchers) {
		return false
	}

	return tc.argMatches == nil || tc.argMatches(call, info)
}

// exempt reports whether a matched call sits where the message does not
// apply. Every analyzer built here skips synctest bubbles. A t.Context()
// suggestion is also skipped where the suggestsTContext doc says it cannot
// be followed.
func (tc *testCallConfig) exempt(pass *analysis.Pass, call *ast.CallExpr, stack []ast.Node) bool {
	info := pass.TypesInfo

	if isInsideSynctestClosure(stack, info) || isFirstArgOfAny(stack, info, tc.skipWhenArgOf) {
		return true
	}

	if !tc.suggestsTContext {
		return false
	}

	if !goVersionAtLeast(pass, call.Pos(), goVersion124) {
		return true
	}

	return inTestMainOrExample(stack, info) || cleanupScopeFor(pass).contains(stack, info)
}

// isFirstArgOfAny reports whether the node on top of stack is the first
// argument of a call matching one of matchers.
func isFirstArgOfAny(stack []ast.Node, info *types.Info, matchers []callMatcher) bool {
	callIdx := len(stack) - 1
	if callIdx < 1 {
		return false
	}

	parent, isCall := stack[callIdx-1].(*ast.CallExpr)
	if !isCall || len(parent.Args) == 0 || parent.Args[0] != stack[callIdx] {
		return false
	}

	return matchesAny(parent, info, matchers)
}

// matchesAny reports whether call matches any of the provided matchers.
func matchesAny(call *ast.CallExpr, info *types.Info, matchers []callMatcher) bool {
	for _, mat := range matchers {
		if isCallTo(call, info, mat) {
			return true
		}
	}

	return false
}

// isTestFile reports whether the position is inside a _test.go file. It reads
// the file's real name, because go test picks files by that name and a //line
// directive can give the position another file's name.
func isTestFile(pass *analysis.Pass, pos ast.Node) bool {
	return strings.HasSuffix(pass.Fset.PositionFor(pos.Pos(), false).Filename, "_test.go")
}

// isMockPath reports whether filename lives in a directory named `mocks`.
// Matches any layout like `test/mocks/`, `tests/mocks/`, `internal/mocks/`,
// or a repo-root `mocks/` directory. Used to exempt mock infrastructure from
// rules that don't apply to test doubles.
func isMockPath(filename string) bool {
	return hasDirNamed(filename, "mocks")
}

// isTestDirPath reports whether filename lives in a directory named `test` at
// any depth, the way isMockPath matches `mocks`. `tests/` and `testutil/`
// don't match.
func isTestDirPath(filename string) bool {
	return hasDirNamed(filename, "test")
}

// hasDirNamed reports whether a directory in filename's path is named dirName.
// It compares whole path elements, so `testdata` never matches `test`.
func hasDirNamed(filename, dirName string) bool {
	dir := filepath.Dir(filename)

	return slices.Contains(strings.Split(dir, string(filepath.Separator)), dirName)
}

// hasTestFiles reports whether the pass contains any _test.go files.
func hasTestFiles(pass *analysis.Pass) bool {
	return slices.ContainsFunc(pass.Files, func(file *ast.File) bool { return isTestFile(pass, file) })
}

// hasGoTestPrefix applies cmd/go's rule for the functions go test runs by
// name: a bare prefix such as Test counts, and a lowercase letter after the
// prefix, as in Testdata, marks a helper.
func hasGoTestPrefix(name string, prefixes ...string) bool {
	return slices.ContainsFunc(prefixes, func(prefix string) bool {
		suffix, found := strings.CutPrefix(name, prefix)
		first, _ := utf8.DecodeRuneInString(suffix)

		return found && !unicode.IsLower(first)
	})
}

// isCallTo reports whether call is a call to target's pkgPath.funcName.
// Uses type info to resolve through aliases and dot-imports.
func isCallTo(call *ast.CallExpr, info *types.Info, target callMatcher) bool {
	sel, isSel := call.Fun.(*ast.SelectorExpr)
	if !isSel || sel.Sel.Name != target.funcName {
		return false
	}

	obj := info.ObjectOf(sel.Sel)
	if obj == nil {
		return false
	}

	pkg := obj.Pkg()

	return pkg != nil && pkg.Path() == target.pkgPath
}

// literalErrorsNew returns the message literal when expr is a call to the
// standard errors.New with a string literal argument. It strips parentheses
// and resolves the callee through type info, so a parenthesized or
// dot-imported call still matches.
func literalErrorsNew(info *types.Info, expr ast.Expr) (*ast.BasicLit, bool) {
	call, isCall := ast.Unparen(expr).(*ast.CallExpr)
	if !isCall || len(call.Args) != 1 {
		return nil, false
	}

	callee := typeutil.StaticCallee(info, call)
	if callee == nil || callee.Pkg() == nil || callee.Pkg().Path() != errorsPkgPath || callee.Name() != newFunc {
		return nil, false
	}

	lit, isLit := ast.Unparen(call.Args[0]).(*ast.BasicLit)
	if !isLit || lit.Kind != token.STRING {
		return nil, false
	}

	return lit, true
}

// isInsideSynctestClosure reports whether the node on top of stack sits in a
// function literal passed to synctest.Test. It matches the called function
// itself, so a dot-imported Test with no package qualifier counts too.
func isInsideSynctestClosure(stack []ast.Node, info *types.Info) bool {
	return isInsideClosureArgOf(stack, func(call *ast.CallExpr) bool {
		callee := typeutil.StaticCallee(info, call)

		return callee != nil && callee.Pkg() != nil && callee.Pkg().Path() == synctestPkgPath && callee.Name() == synctestTestFunc
	})
}

// isInsideClosureArgOf walks the stack looking for a function literal that is
// an argument to a call accepted by isTarget, parentheses around it included.
func isInsideClosureArgOf(stack []ast.Node, isTarget func(*ast.CallExpr) bool) bool {
	for idx := range slices.Backward(stack) {
		funcLit, isFuncLit := stack[idx].(*ast.FuncLit)
		if !isFuncLit {
			continue
		}

		parentCall := callAbove(stack, idx)
		if parentCall == nil {
			continue
		}

		if isTarget(parentCall) && isFuncLitArg(parentCall, funcLit) {
			return true
		}
	}

	return false
}

// callAbove returns the call expression holding the node at stack[idx], past
// any parentheses between them, or nil when the first node above them is not
// a call.
func callAbove(stack []ast.Node, idx int) *ast.CallExpr {
	for parent := idx - 1; parent >= 0; parent-- {
		if _, isParen := stack[parent].(*ast.ParenExpr); isParen {
			continue
		}

		call, _ := stack[parent].(*ast.CallExpr)

		return call
	}

	return nil
}

// isTestingType reports whether typ is testing.T, testing.B, testing.F, or
// testing.TB. These are the types that carry Context(), Cleanup(), and the
// rest of the per-test API.
func isTestingType(typ types.Type) bool {
	switch testingTypeName(typ) {
	case "T", "B", "F", "TB":
		return true
	default:
		return false
	}
}

// testingTypeName returns the name of the testing package type behind typ,
// looking through one pointer and any aliases, or "" for any other type.
// Callers pick the names they accept, so one lookup serves the receiver
// checks, the parameter checks, and the benchmark signature check.
func testingTypeName(typ types.Type) string {
	named := namedTypeOf(typ)
	if named == nil || named.Obj().Pkg() == nil || named.Obj().Pkg().Path() != testingPkgPath {
		return ""
	}

	return named.Obj().Name()
}

// namedTypeOf returns the named type behind typ, looking through one pointer
// and any aliases, or nil when there is none.
func namedTypeOf(typ types.Type) *types.Named {
	if typ == nil {
		return nil
	}

	typ = types.Unalias(typ)
	if ptr, isPtr := typ.(*types.Pointer); isPtr {
		typ = types.Unalias(ptr.Elem())
	}

	named, _ := typ.(*types.Named)

	return named
}

// isTestingBExpr reports whether expr has type *testing.B.
func isTestingBExpr(expr ast.Expr, info *types.Info) bool {
	return testingTypeName(info.TypeOf(expr)) == "B"
}

// inTestMainOrExample reports whether the node on top of stack sits in
// TestMain or an Example function. Neither receives a testing.T, B, or F, so
// t.Context() advice cannot be followed there.
func inTestMainOrExample(stack []ast.Node, info *types.Info) bool {
	for _, node := range stack {
		funcDecl, isDecl := node.(*ast.FuncDecl)
		if !isDecl {
			continue
		}

		return strings.HasPrefix(funcDecl.Name.Name, examplePrefix) || hasTestingMParam(funcDecl.Type, info)
	}

	return false
}

// hasTestingMParam reports whether funcType takes a *testing.M, the TestMain
// signature.
func hasTestingMParam(funcType *ast.FuncType, info *types.Info) bool {
	if funcType.Params == nil {
		return false
	}

	for _, field := range funcType.Params.List {
		if testingTypeName(info.TypeOf(field.Type)) == "M" {
			return true
		}
	}

	return false
}

// exprStmtCall returns the call expression when stmt is a bare call whose
// results are discarded, and nil for any other statement.
func exprStmtCall(stmt ast.Stmt) *ast.CallExpr {
	exprStmt, isExpr := stmt.(*ast.ExprStmt)
	if !isExpr {
		return nil
	}

	call, isCall := exprStmt.X.(*ast.CallExpr)
	if !isCall {
		return nil
	}

	return call
}

// isFuncLitArg reports whether lit appears as an argument in call, with or
// without parentheses around it.
func isFuncLitArg(call *ast.CallExpr, lit *ast.FuncLit) bool {
	for _, arg := range call.Args {
		if ast.Unparen(arg) == lit {
			return true
		}
	}

	return false
}

// testingParam reports whether field is a parameter of pointer type to
// testing.T, testing.B, or testing.F, returning the parameter's variable name
// when it has exactly one. The name is empty for unnamed parameters.
func testingParam(info *types.Info, field *ast.Field) (string, bool) {
	switch testingTypeName(info.TypeOf(field.Type)) {
	case "T", "B", "F":
	default:
		return "", false
	}

	var name string
	if len(field.Names) == 1 {
		name = field.Names[0].Name
	}

	return name, true
}

// visitReceivers preserves declaration order because the consistency checks
// compare later methods with the first receiver they see for each type.
func visitReceivers(file *ast.File, visit func(*ast.Field)) {
	for _, decl := range file.Decls {
		method, ok := decl.(*ast.FuncDecl)
		if !ok || method.Recv == nil || len(method.Recv.List) == 0 {
			continue
		}

		visit(method.Recv.List[0])
	}
}

// receiverInfo extracts the type name, receiver variable name, and pointer-ness
// from a method receiver field. The final result is false when the receiver
// type is not a plain (possibly generic) named type.
func receiverInfo(field *ast.Field) (string, string, bool, bool) {
	expr := ast.Unparen(field.Type)

	var isPtr bool
	if star, isStar := expr.(*ast.StarExpr); isStar {
		isPtr = true
		expr = ast.Unparen(star.X)
	}

	var typeName string

	switch base := expr.(type) {
	case *ast.Ident:
		typeName = base.Name
	case *ast.IndexExpr:
		if id, isID := base.X.(*ast.Ident); isID {
			typeName = id.Name
		}
	case *ast.IndexListExpr:
		if id, isID := base.X.(*ast.Ident); isID {
			typeName = id.Name
		}
	}

	if typeName == "" {
		return "", "", false, false
	}

	var recvName string
	if len(field.Names) > 0 {
		recvName = field.Names[0].Name
	}

	return typeName, recvName, isPtr, true
}

// isBenchmarkFunc reports whether funcDecl is a benchmark function: name starts
// with "Benchmark" and has a single parameter of type *testing.B.
func isBenchmarkFunc(funcDecl *ast.FuncDecl, info *types.Info) bool {
	if funcDecl.Name == nil || len(funcDecl.Name.Name) <= len(benchmarkPrefix) {
		return false
	}

	if funcDecl.Name.Name[:len(benchmarkPrefix)] != benchmarkPrefix {
		return false
	}

	if funcDecl.Type.Params == nil || len(funcDecl.Type.Params.List) != 1 {
		return false
	}

	return isTestingBExpr(funcDecl.Type.Params.List[0].Type, info)
}
