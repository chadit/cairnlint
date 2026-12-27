package analyzers

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

// errorsPkgPath is the import path for the standard errors package.
const errorsPkgPath = "errors"

// testFailMethods are the testing.TB methods that fail the current test.
// Their presence in an `if err == nil` body marks it as an "expected an
// error" assertion rather than a production happy-path branch.
var testFailMethods = map[string]bool{ //nolint:gochecknoglobals // package-internal lookup table
	fatalMethodName: true,
	"Fatalf":        true,
	"FailNow":       true,
	errorName:       true,
	"Errorf":        true,
	"Fail":          true,
}

// redundantErrNilCheckAnalyzer returns an analyzer that flags a test-file
// `if err == nil { t.Fatal(...) }` assertion followed by an `if` whose body or
// else branch always fails the test when errors.Is/As/AsType on that err finds
// no match, which a nil err never does. An errors.Is target that is nil only
// at run time cannot be seen and is still reported.
func redundantErrNilCheckAnalyzer() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name:     "redundanterrnilcheck",
		Doc:      "flags an err == nil test assertion made redundant by a following if that fails the test when errors.Is/As/AsType on the same err finds no match",
		Run:      runRedundantErrNilCheck,
		Requires: []*analysis.Analyzer{inspect.Analyzer},
	}
}

// runRedundantErrNilCheck checks one block at a time, because the nil check
// and the errors check that makes it redundant are adjacent statements.
func runRedundantErrNilCheck(pass *analysis.Pass) (any, error) {
	insp, castOK := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	if !castOK {
		return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
	}

	nodeFilter := []ast.Node{
		(*ast.BlockStmt)(nil),
	}

	insp.Preorder(nodeFilter, func(node ast.Node) {
		block, isBlock := node.(*ast.BlockStmt)
		if !isBlock {
			return
		}

		if !isTestFile(pass, block) {
			return
		}

		checkBlockForRedundantNilCheck(pass, block)
	})

	return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
}

// checkBlockForRedundantNilCheck scans consecutive statements for the pattern:
// an `if err == nil { <fails test> }` followed immediately by an `if` that
// fails the test when errors.Is/As/AsType on the same err finds no match.
func checkBlockForRedundantNilCheck(pass *analysis.Pass, block *ast.BlockStmt) {
	for idx := range block.List {
		if idx+1 >= len(block.List) {
			break
		}

		nilCheck, isIf := block.List[idx].(*ast.IfStmt)
		if !isIf {
			continue
		}

		errObj, hasNilCheck := errEqNilObject(nilCheck.Cond, pass.TypesInfo)
		if !hasNilCheck {
			continue
		}

		// Only an assertion that fails when err is nil is redundant. A
		// production `if err == nil { return ok }` branch does real work.
		if !blockFailsTest(nilCheck.Body, pass.TypesInfo) {
			continue
		}

		next, isNextIf := block.List[idx+1].(*ast.IfStmt)
		if !isNextIf {
			continue
		}

		if !failsOnNoMatch(next, pass.TypesInfo, errObj) {
			continue
		}

		pass.Reportf(
			nilCheck.Pos(),
			"redundant err == nil check; the following errors.Is/As/AsType on the same err already fails when err is nil",
		)
	}
}

// errEqNilObject reports whether cond is `x == nil` (in either operand order)
// and returns the object of the non-nil operand when it is a plain identifier.
func errEqNilObject(cond ast.Expr, info *types.Info) (types.Object, bool) {
	bin, isBinary := cond.(*ast.BinaryExpr)
	if !isBinary || bin.Op != token.EQL {
		return nil, false
	}

	if info.Types[bin.Y].IsNil() {
		return identObject(bin.X, info)
	}

	if info.Types[bin.X].IsNil() {
		return identObject(bin.Y, info)
	}

	return nil, false
}

// identObject returns the types object for expr when it is a plain identifier.
func identObject(expr ast.Expr, info *types.Info) (types.Object, bool) {
	ident, isIdent := expr.(*ast.Ident)
	if !isIdent {
		return nil, false
	}

	obj := info.ObjectOf(ident)
	if obj == nil {
		return nil, false
	}

	return obj, true
}

// blockFailsTest reports whether body contains a call to a testing.TB method
// that fails the test (Fatal, Error, FailNow, etc.).
func blockFailsTest(body *ast.BlockStmt, info *types.Info) bool {
	var found bool

	ast.Inspect(body, func(node ast.Node) bool {
		if found {
			return false
		}

		call, isCall := node.(*ast.CallExpr)
		if !isCall {
			return true
		}

		if isTestingFailureCall(call, info) {
			found = true

			return false
		}

		return true
	})

	return found
}

// isTestingFailureCall reports whether call is a failing method on a
// testing.T/B/common/TB receiver. The receiver-type check prevents matching
// unrelated methods such as the error interface's Error() or a logger's Error.
func isTestingFailureCall(call *ast.CallExpr, info *types.Info) bool {
	sel, isSel := call.Fun.(*ast.SelectorExpr)
	if !isSel || !testFailMethods[sel.Sel.Name] {
		return false
	}

	return isTestingTBReceiver(sel.X, info)
}

// isTestingTBReceiver reports whether expr has a type from the testing package
// that carries the failure methods (T, B, common, or the TB interface).
func isTestingTBReceiver(expr ast.Expr, info *types.Info) bool {
	switch testingTypeName(info.TypeOf(expr)) {
	case "T", "B", "common", "TB":
		return true
	default:
		return false
	}
}

// errMatch names the err an errors.Is/As/AsType follow-up inspects and the
// bool its init assignment stores the match outcome in, nil when it has none.
type errMatch struct {
	errObj  types.Object
	matched types.Object
}

// failsOnNoMatch reports whether ifStmt fails the test when its
// errors.Is/As/AsType call on errObj finds no match. A nil err never matches,
// so only then does the follow-up catch nil without the explicit check. An
// `if` that fails on a match lets a nil err pass silently.
func failsOnNoMatch(ifStmt *ast.IfStmt, info *types.Info, errObj types.Object) bool {
	if writesObject(ifStmt.Init, info, errObj) {
		return false
	}

	match := errMatch{errObj: errObj, matched: initMatchObject(ifStmt, info, errObj)}

	if failsUnconditionally(ifStmt.Body, info) && condTrueOnNoMatch(ifStmt.Cond, info, match) {
		return true
	}

	elseBlock, hasElse := ifStmt.Else.(*ast.BlockStmt)

	return hasElse && failsUnconditionally(elseBlock, info) && condFalseOnNoMatch(ifStmt.Cond, info, match)
}

// writesObject reports whether stmt assigns obj or takes its address, either
// of which means the err the follow-up tests may not be the one the nil check
// saw.
func writesObject(stmt ast.Stmt, info *types.Info, obj types.Object) bool {
	if stmt == nil {
		return false
	}

	var writes bool

	ast.Inspect(stmt, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.AssignStmt:
			writes = writes || slices.ContainsFunc(typed.Lhs, func(lhs ast.Expr) bool {
				return isIdentOf(lhs, info, obj)
			})
		case *ast.UnaryExpr:
			writes = writes || (typed.Op == token.AND && isIdentOf(typed.X, info, obj))
		}

		return !writes
	})

	return writes
}

// isIdentOf compares the types object instead of the name, so a shadowing
// variable with the same name does not match.
func isIdentOf(expr ast.Expr, info *types.Info, obj types.Object) bool {
	found, isIdent := identObject(ast.Unparen(expr), info)

	return isIdent && found == obj
}

// condFalseOnNoMatch reports whether cond is false whenever the errors call
// finds no match, so a nil err takes the else branch: the call or the init
// outcome itself, alone or as any operand of an && chain.
func condFalseOnNoMatch(cond ast.Expr, info *types.Info, match errMatch) bool {
	cond = ast.Unparen(cond)

	if bin, isBinary := cond.(*ast.BinaryExpr); isBinary && bin.Op == token.LAND {
		return condFalseOnNoMatch(bin.X, info, match) || condFalseOnNoMatch(bin.Y, info, match)
	}

	return isMatchOutcome(cond, info, match)
}

// isMatchOutcome reports whether expr is the errors call on the err itself or
// the bool its init assignment stored the outcome in.
func isMatchOutcome(expr ast.Expr, info *types.Info, match errMatch) bool {
	if call, isCall := expr.(*ast.CallExpr); isCall {
		return errorsCallMatches(call, info, match.errObj)
	}

	obj, isIdent := identObject(expr, info)

	return isIdent && match.matched != nil && obj == match.matched
}

// failsUnconditionally reports whether body fails the test on every path
// through it. That takes a failing call as a top-level statement, since one
// nested in another statement or a closure may never run, and no earlier
// statement that can return, branch, or skip the test first.
func failsUnconditionally(body *ast.BlockStmt, info *types.Info) bool {
	for _, stmt := range body.List {
		if isFailingStmt(stmt, info) {
			return true
		}

		if mayLeaveBody(stmt, info) {
			return false
		}
	}

	return false
}

// isFailingStmt accepts a testing failure call only as a statement of its own,
// so one behind defer or go does not count.
func isFailingStmt(stmt ast.Stmt, info *types.Info) bool {
	expr, isExpr := stmt.(*ast.ExprStmt)
	if !isExpr {
		return false
	}

	call, isCall := expr.X.(*ast.CallExpr)

	return isCall && isTestingFailureCall(call, info)
}

// mayLeaveBody reports whether stmt holds a return, a branch, or a testing
// Skip call outside any closure, any of which can end the body before a later
// failing call runs.
func mayLeaveBody(stmt ast.Stmt, info *types.Info) bool {
	var leaves bool

	ast.Inspect(stmt, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt, *ast.BranchStmt:
			leaves = true
		case *ast.CallExpr:
			leaves = leaves || isTestingSkipCall(typed, info)
		}

		return !leaves
	})

	return leaves
}

// isTestingSkipCall checks the receiver as well as the name, because another
// type can have a Skip method.
func isTestingSkipCall(call *ast.CallExpr, info *types.Info) bool {
	sel, isSel := call.Fun.(*ast.SelectorExpr)
	if !isSel {
		return false
	}

	switch sel.Sel.Name {
	case "Skip", "Skipf", "SkipNow":
		return isTestingTBReceiver(sel.X, info)
	default:
		return false
	}
}

// initMatchObject returns the bool an init assignment such as
// `_, ok := errors.AsType[T](err)` stores the match outcome in, or nil when
// the init holds no errors call on errObj. The outcome is the last result of
// every errors match function.
func initMatchObject(ifStmt *ast.IfStmt, info *types.Info, errObj types.Object) types.Object {
	assign, isAssign := ifStmt.Init.(*ast.AssignStmt)
	if !isAssign || len(assign.Rhs) != 1 {
		return nil
	}

	call, isCall := ast.Unparen(assign.Rhs[0]).(*ast.CallExpr)
	if !isCall || !errorsCallMatches(call, info, errObj) {
		return nil
	}

	matched, _ := identObject(assign.Lhs[len(assign.Lhs)-1], info)

	return matched
}

// condTrueOnNoMatch reports whether cond is true whenever the errors call
// finds no match: a negated call or a negated init outcome, alone or as any
// operand of an || chain. An || operand evaluated first cannot hide the
// negation, because it either makes the condition true too or panics.
func condTrueOnNoMatch(cond ast.Expr, info *types.Info, match errMatch) bool {
	cond = ast.Unparen(cond)

	if bin, isBinary := cond.(*ast.BinaryExpr); isBinary && bin.Op == token.LOR {
		return condTrueOnNoMatch(bin.X, info, match) || condTrueOnNoMatch(bin.Y, info, match)
	}

	unary, isUnary := cond.(*ast.UnaryExpr)
	if !isUnary || unary.Op != token.NOT {
		return false
	}

	return isMatchOutcome(ast.Unparen(unary.X), info, match)
}

// errorsCallMatches reports whether call is errors.Is/As/AsType with errObj as
// its first argument, excluding errors.Is(err, nil).
func errorsCallMatches(call *ast.CallExpr, info *types.Info, errObj types.Object) bool {
	name, isErrorsCall := errorsMatchFuncName(call, info)
	if !isErrorsCall {
		return false
	}

	if len(call.Args) == 0 {
		return false
	}

	firstObj, hasIdent := identObject(call.Args[0], info)
	if !hasIdent || firstObj != errObj {
		return false
	}

	// errors.Is(err, nil) is the nil check itself, not a redundant follow-up.
	if name == isFunc && (len(call.Args) < 2 || info.Types[call.Args[1]].IsNil()) {
		return false
	}

	return true
}

// errorsMatchFuncName returns the errors function name (Is, As, AsType) and
// whether call targets the standard errors package. It unwraps generic
// instantiation so errors.AsType[T](err) is recognized.
func errorsMatchFuncName(call *ast.CallExpr, info *types.Info) (string, bool) {
	fun := call.Fun

	switch indexed := fun.(type) {
	case *ast.IndexExpr:
		fun = indexed.X
	case *ast.IndexListExpr:
		fun = indexed.X
	}

	sel, isSel := fun.(*ast.SelectorExpr)
	if !isSel {
		return "", false
	}

	obj := info.ObjectOf(sel.Sel)
	if obj == nil || obj.Pkg() == nil || obj.Pkg().Path() != errorsPkgPath {
		return "", false
	}

	switch sel.Sel.Name {
	case isFunc, asFunc, "AsType":
		return sel.Sel.Name, true
	default:
		return "", false
	}
}
