package analyzers

import (
	"go/ast"
	"go/token"
	"go/types"
	"iter"
	"slices"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/edge"
	"golang.org/x/tools/go/ast/inspector"
	"golang.org/x/tools/go/types/typeutil"
)

// requirePkgPath is the import path of testify's require package, whose checks
// end the test when they fail.
const requirePkgPath = "github.com/stretchr/testify/require"

// skippedCloseAnalyzer returns an analyzer that flags values that may remain
// open when a return, break, continue, or test failure skips a plain Close.
// The analyzer can miss other cleanup or a transfer of ownership.
func skippedCloseAnalyzer() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name:     "skippedclose",
		Doc:      "flags a value closed by a plain Close that an earlier return, break, continue, t.Fatal, or testify require call can skip, which leaks it",
		Run:      runOnOpened(checkSkippedClose),
		Requires: []*analysis.Analyzer{inspect.Analyzer},
	}
}

// checkSkippedClose reports the assignment and not the exit, because the
// defer that covers every exit goes right after the error check there.
func checkSkippedClose(pass *analysis.Pass, opened *openedValue) {
	if !opened.needsClose() {
		return
	}

	exit := opened.openExit()
	if !exit.Valid() {
		return
	}

	name := opened.value.Name()
	advice := deferAdvice(name, opened.inLoop(), isTestFile(pass, opened.call))

	if types.TypeString(opened.value.Type(), nil) == "*os.File" {
		advice += "; a file open for writing can keep its checked Close if that path closes it too"
	}

	pass.Reportf(opened.assign.Node().Pos(), "%s is closed by a plain Close that the %s on line %d can skip, which leaks it; %s",
		name, exitName(exit), pass.Fset.Position(exit.Node().Pos()).Line, advice)
}

// exitName spells an exit the way the source does, so the reader can find it
// on its line.
func exitName(exit inspector.Cursor) string {
	switch node := exit.Node().(type) {
	case *ast.BranchStmt:
		return node.Tok.String()
	case *ast.CallExpr:
		return types.ExprString(node.Fun)
	default:
		return "return"
	}
}

// needsClose reports whether the call sets an error variable beside a value
// that the function has to close. Without the variable no check shows whether
// the value was opened. Close must be a method, since http.Response has a
// field with that name. The analyzer skips calls that take a stream
// because they may return a wrapper around it.
func (ov *openedValue) needsClose() bool {
	if ov.err == nil || ov.err.Name() == "_" || !types.Identical(ov.err.Type(), errorType) {
		return false
	}

	member, _, _ := types.LookupFieldOrMethod(ov.value.Type(), true, ov.value.Pkg(), closeMethodName)
	closeMethod, isMethod := member.(*types.Func)

	return isMethod && closeMethod.Signature().Params().Len() == 0 &&
		!ov.capturedOrGlobal() && !ov.keptElsewhere() && !slices.ContainsFunc(ov.call.Args, ov.isStream)
}

// capturedOrGlobal reports whether the variable is declared outside the
// function that opens the value, where another function can still close it.
func (ov *openedValue) capturedOrGlobal() bool {
	for function := range ov.assign.Enclosing((*ast.FuncDecl)(nil), (*ast.FuncLit)(nil)) {
		return !ov.declaredIn(function)
	}

	return true
}

// declaredIn compares positions, so it holds for a variable of any block
// inside scope.
func (ov *openedValue) declaredIn(scope inspector.Cursor) bool {
	return scope.Node().Pos() <= ov.value.Pos() && ov.value.Pos() < scope.Node().End()
}

// keptElsewhere reports whether something else answers for the Close.
// stmtnoclose and sqlclosecheck follow the database/sql types, opennodefer
// follows os.Open, a zip entry holds no file of its own, and the SMTP client
// owns the connection that Data writes to.
func (ov *openedValue) keptElsewhere() bool {
	switch types.TypeString(ov.value.Type(), nil) {
	case "*database/sql.Rows", "*database/sql.Stmt":
		return true
	}

	callee, isFunc := typeutil.Callee(ov.info, ov.call).(*types.Func)
	if !isFunc {
		return false
	}

	switch callee.FullName() {
	case osOpenFunc, "(*archive/zip.File).Open", "(*net/smtp.Client).Data":
		return true
	default:
		return false
	}
}

// isStream reports whether arg implements io.Reader or io.Writer. The two
// interfaces are built here because the package that holds arg may not import
// io.
func (ov *openedValue) isStream(arg ast.Expr) bool {
	buffer := types.NewVar(token.NoPos, nil, "", types.NewSlice(types.Typ[types.Byte]))
	count := types.NewVar(token.NoPos, nil, "", types.Typ[types.Int])
	failure := types.NewVar(token.NoPos, nil, "", errorType)
	signature := types.NewSignatureType(nil, nil, nil, types.NewTuple(buffer), types.NewTuple(count, failure), false)

	return slices.ContainsFunc([]string{readMethodName, writeMethodName}, func(name string) bool {
		method := types.NewFunc(token.NoPos, nil, name, signature)

		return types.Implements(ov.info.TypeOf(arg), types.NewInterfaceType([]*types.Func{method}, nil).Complete())
	})
}

// openExit returns the first exit that can leave the statement list before
// its plain Close while the value is open. An if with the assignment in its
// init is searched too, since its body can run on success.
func (ov *openedValue) openExit() inspector.Cursor {
	stmts, _ := ov.stmtsAfter()

	before, closeCall := ov.plainClose(stmts)
	if !closeCall.Valid() {
		return inspector.Cursor{}
	}

	opening := assignmentStatement(ov.assign)

	for _, stmt := range slices.Concat([]inspector.Cursor{opening}, stmts[:before]) {
		if exit := ov.openExitIn(stmt); exit.Valid() {
			return exit
		}
	}

	return inspector.Cursor{}
}

// openExitIn searches one statement of the list, since a break or continue
// only counts when it jumps out of that statement.
func (ov *openedValue) openExitIn(stmt inspector.Cursor) inspector.Cursor {
	for node := range stmt.Preorder((*ast.ReturnStmt)(nil), (*ast.BranchStmt)(nil), (*ast.CallExpr)(nil)) {
		if !ov.inOtherLiteral(node) && ov.isExit(node, stmt) && !ov.mayBeClosed(node) &&
			!ov.passedToReturnedCall(node) && !ov.followsOpenError(node, stmt) {
			return node
		}
	}

	return inspector.Cursor{}
}

// isExit reports whether node ends the function or jumps out of stmt. A goto
// is not an exit, because it may jump to the Close. Neither is a break out of
// a loop below the variable's declaration, which can keep the value for later.
func (ov *openedValue) isExit(node, stmt inspector.Cursor) bool {
	switch typed := node.Node().(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.BranchStmt:
		target := jumpTarget(node, typed)

		return !stmt.Contains(target) && (typed.Tok == token.CONTINUE || ov.declaredIn(target))
	case *ast.CallExpr:
		kind := node.ParentEdgeKind()

		return kind != edge.DeferStmt_Call && kind != edge.GoStmt_Call &&
			(haltsTest(typed, ov.info) || requireCheck(typed, ov.info) != "")
	default:
		return false
	}
}

// mayBeClosed reports whether a Close on the way to exit, or inside it, can
// have closed the value.
func (ov *openedValue) mayBeClosed(exit inspector.Cursor) bool {
	for use := range ov.usesBefore(exit, ov.value) {
		if isCloseReceiver(use) && !loopCanSkipClose(use, exit) && !ov.caseCanSkipClose(use, exit) {
			return true
		}
	}

	return false
}

// caseCanSkipClose checks for direct entry after a fallthrough. Once a case
// matches every successful open, later cases can only see that open through
// fallthrough, so an unconditional Close along the way covers them.
func (ov *openedValue) caseCanSkipClose(use, exit inspector.Cursor) bool {
	for stmt := range use.Enclosing() {
		if stmt.Contains(exit) {
			break
		}

		if stmt.ParentEdgeKind() != edge.CaseClause_Body {
			continue
		}

		clause := stmt.Parent()
		if !clause.Contains(exit) && clause.Parent().Contains(exit) {
			success := ov.successCase(clause.Parent())

			return !runsWith(use, stmt) || !success.Valid() || success.Node().Pos() > clause.Node().Pos()
		}
	}

	return false
}

// passedToReturnedCall reports whether exit is a return that passes the value
// to a call, which may take over the Close.
func (ov *openedValue) passedToReturnedCall(exit inspector.Cursor) bool {
	if _, isReturn := exit.Node().(*ast.ReturnStmt); !isReturn {
		return false
	}

	for use := range ov.usesIn(exit) {
		if ov.destination(use) == calleeBorrows {
			return true
		}
	}

	return false
}

// followsOpenError uses testify checks, enclosing branches, and earlier
// statements to infer whether exit handles a failed open. It also suppresses
// exits in an err == nil branch after a successful open because a test may
// expect the open to fail.
func (ov *openedValue) followsOpenError(exit, stmt inspector.Cursor) bool {
	if call, isCall := exit.Node().(*ast.CallExpr); isCall && ov.requiresOpen(exit, call) {
		return true
	}

	latest, _ := ov.openStateAt(exit, false)
	for cur := range exit.Enclosing() {
		if cur.Contains(latest) {
			return false
		}

		if ov.failedAbove(cur, latest) {
			return true
		}

		if cur == stmt {
			return false
		}

		if ov.runsOnOpenError(cur) {
			return true
		}
	}

	return false
}

// failedAbove reports whether only a failed open gets to node, because of a
// statement between the latest assignment and node in the same list as node.
func (ov *openedValue) failedAbove(node, latest inspector.Cursor) bool {
	for above, ok := node.PrevSibling(); ok && above.Node().Pos() > latest.Node().Pos(); above, ok = above.PrevSibling() {
		if ov.stopsSuccess(above, node) {
			return true
		}
	}

	return false
}

// stopsSuccess reports whether stmt keeps a successful open from getting to
// node. That is an if err == nil that leaves, a call that ends the process,
// or a testify check that wants an error, such as require.Error. A check of
// another error is an open exit itself, so it is reported before node is
// looked at.
func (ov *openedValue) stopsSuccess(stmt, node inspector.Cursor) bool {
	switch typed := stmt.Node().(type) {
	case *ast.IfStmt:
		return ov.testsSuccess(stmt.Child(typed.Cond)) && ov.leavesBefore(stmt.Child(typed.Body), node)
	case *ast.ExprStmt:
		call, isCall := typed.X.(*ast.CallExpr)
		if !isCall {
			return false
		}

		check := requireCheck(call, ov.info)

		return endsGoroutine(call, ov.info) || strings.HasPrefix(check, errorName) || strings.HasPrefix(check, "EqualError")
	default:
		return false
	}
}

// requiresOpen reports whether call is a testify check of the assigned error
// or of a value that must not be nil.
func (ov *openedValue) requiresOpen(exit inspector.Cursor, call *ast.CallExpr) bool {
	check := requireCheck(call, ov.info)
	if check == "" {
		return false
	}

	if check == "NoError" || check == "NoErrorf" {
		return ov.checksAssignedError(call) && ov.errStillHeld(exit, true)
	}

	return ov.testsOpenError(exit) || strings.HasPrefix(check, "NotNil") &&
		slices.ContainsFunc(call.Args, func(arg ast.Expr) bool { return ov.isVar(arg, ov.value) })
}

// checksAssignedError ignores message arguments that can mention err even
// when NoError checks a different error. A bound method omits the test argument.
func (ov *openedValue) checksAssignedError(call *ast.CallExpr) bool {
	index := 1

	if selector, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok {
		if selection := ov.info.Selections[selector]; selection != nil && selection.Kind() == types.MethodVal {
			index = 0
		}
	}

	return len(call.Args) > index && ov.isVar(ast.Unparen(call.Args[index]), ov.err)
}

// runsOnOpenError reports whether the statement above arm picks it by the
// assigned error. The else of err != nil runs on success, so an else counts
// only below err == nil.
func (ov *openedValue) runsOnOpenError(arm inspector.Cursor) bool {
	parent := arm.Parent()

	switch node := parent.Node().(type) {
	case *ast.IfStmt:
		if arm.ParentEdgeKind() == edge.IfStmt_Else {
			return ov.failureArm(arm, node) && ov.errStillHeld(parent.Child(node.Cond), true)
		}

		return ov.testsOpenError(parent.Child(node.Cond))
	case *ast.ForStmt:
		return node.Cond != nil && ov.testsOpenError(parent.Child(node.Cond))
	case *ast.CaseClause:
		return ov.casePicksError(parent)
	default:
		return false
	}
}

// casePicksError reports whether the switch or clause tests the assigned
// error or another case leaves only a failed open for it. A default is tried
// last wherever it is written, but fallthrough skips the next case's tests.
func (ov *openedValue) casePicksError(clause inspector.Cursor) bool {
	block := clause.Parent()

	for tag := range block.Parent().Children() {
		if tag != block && ov.testsOpenError(tag) {
			return true
		}
	}

	tests := caseTests(clause)

	success := ov.successCase(block)
	if success.Valid() && (len(tests) == 0 || success.Node().Pos() < clause.Node().Pos()) {
		return !fallsThroughTo(success, clause)
	}

	return slices.ContainsFunc(tests, ov.testsOpenError)
}

// successCase finds the first err == nil case because later cases can
// only receive a successful open through fallthrough.
func (ov *openedValue) successCase(block inspector.Cursor) inspector.Cursor {
	for tried := range block.Children() {
		if slices.ContainsFunc(caseTests(tried), ov.testsSuccess) {
			return tried
		}
	}

	return inspector.Cursor{}
}

// testsOpenError reports whether checked tests the outcome of the assigned
// call. err == nil is included, since a test that wants the call to fail
// exits there.
func (ov *openedValue) testsOpenError(checked inspector.Cursor) bool {
	cond, isExpr := checked.Node().(ast.Expr)

	return ov.testsSuccess(checked) ||
		ov.checksOpenError(checked) && ov.errStillHeld(checked, isExpr && ov.requiresErrComparison(cond, token.NEQ))
}

// testsSuccess reports whether checked is err == nil on the assigned error.
func (ov *openedValue) testsSuccess(checked inspector.Cursor) bool {
	cond, isExpr := checked.Unparen().Node().(ast.Expr)
	if !isExpr {
		return false
	}

	obj, isNilCheck := errEqNilObject(cond, ov.info)

	return isNilCheck && obj == ov.err && ov.errStillHeld(checked, false)
}

// errStillHeld counts cleanup after a failed write only for exits that
// require failure. A successful write can leave the value open.
func (ov *openedValue) errStillHeld(checked inspector.Cursor, failureOnly bool) bool {
	_, held := ov.openStateAt(checked, failureOnly)

	return held
}

// openStateAt tracks the latest assignment whose success can reach checked.
// The first write that breaks the link between err and the open matters
// because a retry in another branch can leave that write in effect.
func (ov *openedValue) openStateAt(checked inspector.Cursor, failureOnly bool) (inspector.Cursor, bool) {
	var changed inspector.Cursor

	latest := ov.assign

	for use := range ov.usesBefore(checked, ov.err) {
		if use.ParentEdgeKind() != edge.AssignStmt_Lhs {
			continue
		}

		write, isAssign := use.Parent().Node().(*ast.AssignStmt)
		if !isAssign {
			continue
		}

		if slices.ContainsFunc(write.Lhs, func(target ast.Expr) bool { return ov.isVar(target, ov.value) }) {
			latest = ov.latestOpen(latest, use.Parent(), checked)
			changed = ov.remainingWrite(changed, use.Parent(), checked)

			continue
		}

		if changed.Valid() || ov.keepsErr(use, write, latest) || failureOnly && ov.closesOnError(use.Parent(), checked) {
			continue
		}

		changed = use.Parent()
	}

	return latest, !changed.Valid()
}

// latestOpen keeps the earlier guard when only a failed retry can reach
// later. An intervening assignment could make a later check test another error.
func (ov *openedValue) latestOpen(previous, retry, later inspector.Cursor) inspector.Cursor {
	if ov.leavesOnErrComparison(retry, later, token.EQL) {
		return previous
	}

	return retry
}

// leavesOnErrComparison rules out one outcome of the assignment at later
// because the guard immediately after the assignment exits on that outcome.
func (ov *openedValue) leavesOnErrComparison(write, later inspector.Cursor, operator token.Token) bool {
	guard, branch := assignmentGuard(write, later)

	return branch != nil && ov.comparesErr(branch.Cond, operator) && ov.leavesBefore(guard.Child(branch.Body), later)
}

// closesOnError requires the write failure to reach Close before any
// statement that can jump past it.
func (ov *openedValue) closesOnError(write, checked inspector.Cursor) bool {
	guard, branch := assignmentGuard(write, checked)
	if branch == nil || !ov.comparesErr(branch.Cond, token.NEQ) {
		return false
	}

	for stmt := range guard.Child(branch.Body).Children() {
		if closeCall, _, _ := ov.scanStmt(stmt); closeCall.Valid() {
			return true
		}

		if _, isExprStmt := stmt.Node().(*ast.ExprStmt); !isExprStmt {
			return false
		}
	}

	return false
}

// keepsErr reports whether a successful open still leaves err nil. A direct
// copy preserves nil. A wrapper can create an error from nil, so it only
// counts when the assignment runs on failure alone.
func (ov *openedValue) keepsErr(use inspector.Cursor, assign *ast.AssignStmt, latest inspector.Cursor) bool {
	source := assign.Rhs[min(use.ParentEdgeIndex(), len(assign.Rhs)-1)]
	if ov.isVar(ast.Unparen(source), ov.err) {
		return true
	}

	for arm := range use.Enclosing() {
		if arm.Contains(latest) {
			break
		}

		if branch, ok := arm.Parent().Node().(*ast.IfStmt); ok && ov.failureArm(arm, branch) {
			return true
		}
	}

	return false
}

// failureArm treats an else as a failure guard only when the condition
// covers every success.
func (ov *openedValue) failureArm(arm inspector.Cursor, branch *ast.IfStmt) bool {
	if branch.Else == arm.Node() {
		return ov.comparesErr(branch.Cond, token.EQL)
	}

	return branch.Body == arm.Node() && ov.requiresErrComparison(branch.Cond, token.NEQ)
}

// requiresErrComparison reports whether cond implies the given comparison
// of err with nil. Either side of && suffices, but both sides of || must
// imply the comparison because either can make the condition true.
func (ov *openedValue) requiresErrComparison(cond ast.Expr, operator token.Token) bool {
	cond = ast.Unparen(cond)
	if call, ok := cond.(*ast.CallExpr); ok {
		return operator == token.NEQ && (errorsCallMatches(call, ov.info, ov.err) || ov.osCheckMatches(call))
	}

	expr, ok := cond.(*ast.BinaryExpr)
	if !ok {
		return false
	}

	if expr.Op == token.LAND {
		return ov.requiresErrComparison(expr.X, operator) || ov.requiresErrComparison(expr.Y, operator)
	}

	if expr.Op == token.LOR {
		return ov.requiresErrComparison(expr.X, operator) && ov.requiresErrComparison(expr.Y, operator)
	}

	return ov.comparesErr(cond, operator)
}

// osCheckMatches requires the open's own error because a failed operation
// on another file says nothing about whether this one opened.
func (ov *openedValue) osCheckMatches(call *ast.CallExpr) bool {
	if len(call.Args) != 1 || !ov.isVar(ast.Unparen(call.Args[0]), ov.err) {
		return false
	}

	callee := typeutil.StaticCallee(ov.info, call)
	if callee == nil {
		return false
	}

	switch callee.FullName() {
	case "os.IsExist", "os.IsNotExist", "os.IsPermission", "os.IsTimeout":
		return true
	default:
		return false
	}
}

// comparesErr accepts either operand order and ignores a shadowed error.
func (ov *openedValue) comparesErr(expr ast.Expr, op token.Token) bool {
	cond, ok := ast.Unparen(expr).(*ast.BinaryExpr)

	return ok && cond.Op == op && (ov.isVar(ast.Unparen(cond.X), ov.err) && ov.info.Types[cond.Y].IsNil() ||
		ov.isVar(ast.Unparen(cond.Y), ov.err) && ov.info.Types[cond.X].IsNil())
}

// usesBefore yields the uses of obj after the assignment that may have run by
// the time later does.
func (ov *openedValue) usesBefore(later inspector.Cursor, obj types.Object) iter.Seq[inspector.Cursor] {
	scope := commonScope(ov.assign, later)

	return func(yield func(inspector.Cursor) bool) {
		for use := range scope.Preorder((*ast.Ident)(nil)) {
			if ov.isVar(use.Node(), obj) && use.Node().Pos() > ov.assign.Node().End() && ov.mayReach(use, later) && !yield(use) {
				return
			}
		}
	}
}

// mayReach reports whether later can run after earlier. It cannot when it
// comes first in the source, when it is in another arm of the same branch, or
// when the block around earlier leaves. A literal's own return does not end
// the function around it.
func (ov *openedValue) mayReach(earlier, later inspector.Cursor) bool {
	if earlier.Node().Pos() > later.Node().End() {
		return false
	}

	for cur := range earlier.Enclosing() {
		if cur.Contains(later) {
			return true
		}

		if !ov.inOtherLiteral(cur) && (inOtherArm(cur, later) || ov.leavesBefore(cur, later)) {
			return false
		}
	}

	return true
}

// leavesBefore reports whether block ends in a statement that always leaves,
// so later never runs after it. A break or continue has to leave the statement
// that holds later.
func (ov *openedValue) leavesBefore(block, later inspector.Cursor) bool {
	last, hasLast := block.LastChild()
	if !hasLast {
		return false
	}

	switch node := last.Node().(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.BranchStmt:
		return jumpTarget(last, node).Contains(later)
	case *ast.ExprStmt:
		call, isCall := node.X.(*ast.CallExpr)

		return isCall && (haltsTest(call, ov.info) || endsGoroutine(call, ov.info))
	default:
		return false
	}
}

// remainingWrite keeps an unrelated error when the check can follow the
// write without running the retry. A break can skip the retry even when
// both assignments share a block.
func (ov *openedValue) remainingWrite(write, retry, checked inspector.Cursor) inspector.Cursor {
	if !write.Valid() || ov.jumpsPastRetry(write, retry, checked) {
		return write
	}

	block := writeScope(retry, assignmentStatement(retry).Parent())
	for block.ParentEdgeKind() == edge.IfStmt_Else &&
		ov.leavesBefore(block.Parent().ChildAt(edge.IfStmt_Body, -1), checked) {
		block = block.Parent()
	}

	if block.Contains(write) || block.Contains(checked) {
		return inspector.Cursor{}
	}

	return write
}

// jumpsPastRetry reports a break or continue that can skip the retry
// without also skipping the later error check.
func (ov *openedValue) jumpsPastRetry(write, retry, checked inspector.Cursor) bool {
	scope := commonScope(write, retry)
	for jump := range scope.Preorder((*ast.BranchStmt)(nil)) {
		stmt, ok := jump.Node().(*ast.BranchStmt)
		if !ok || stmt.Pos() < write.Node().End() || stmt.Pos() >= retry.Node().Pos() {
			continue
		}

		target := jumpTarget(jump, stmt)
		if target.Contains(retry) && !target.Contains(checked) && !ov.jumpOnSuccess(write, jump) {
			return true
		}
	}

	return false
}

// jumpOnSuccess can trust the header check when a failed payload write
// exits before the jump. A callback can leave err set in the caller even
// when it returns before its own break, so the failure must also close the value.
func (ov *openedValue) jumpOnSuccess(write, jump inspector.Cursor) bool {
	for use := range ov.usesBefore(jump, ov.err) {
		if use.ParentEdgeKind() != edge.AssignStmt_Lhs || use.Node().Pos() <= write.Node().End() {
			continue
		}

		next := use.Parent()
		if !ov.leavesOnErrComparison(next, jump, token.NEQ) || ov.inOtherLiteral(use) && !ov.closesOnError(next, jump) {
			write = next
		}
	}

	for arm := range jump.Enclosing() {
		if arm.Contains(write) {
			break
		}

		branch, ok := arm.Parent().Node().(*ast.IfStmt)
		if ok && branch.Body == arm.Node() && ov.requiresErrComparison(branch.Cond, token.EQL) {
			return true
		}
	}

	return false
}

// commonScope bounds the scan to the smallest subtree that includes
// both nodes, since either can sit in a nested block.
func commonScope(earlier, later inspector.Cursor) inspector.Cursor {
	scope := later
	for !scope.Contains(earlier) {
		scope = scope.Parent()
	}

	return scope
}

// assignmentStatement includes the enclosing if because its initializer
// runs before either branch.
func assignmentStatement(write inspector.Cursor) inspector.Cursor {
	if write.ParentEdgeKind() == edge.IfStmt_Init {
		return write.Parent()
	}

	return write
}

// assignmentGuard includes the enclosing if when the assignment is its
// initializer. A separate initializer could overwrite the assigned error.
func assignmentGuard(write, later inspector.Cursor) (inspector.Cursor, *ast.IfStmt) {
	guard, hasGuard := write.NextSibling()
	if write.ParentEdgeKind() == edge.IfStmt_Init {
		guard, hasGuard = write.Parent(), true
	}

	if !hasGuard || guard.Node().End() > later.Node().Pos() {
		return inspector.Cursor{}, nil
	}

	branch, isIf := guard.Node().(*ast.IfStmt)
	if !isIf || branch.Init != nil && branch.Init != write.Node() {
		return inspector.Cursor{}, nil
	}

	return guard, branch
}

// jumpTarget returns the statement that a break or continue ends or repeats.
// A goto or a fallthrough gets itself, so it never leaves anything.
func jumpTarget(jump inspector.Cursor, branch *ast.BranchStmt) inspector.Cursor {
	if branch.Tok != token.BREAK && branch.Tok != token.CONTINUE {
		return jump
	}

	for cur := range jump.Enclosing() {
		if isJumpTarget(cur.Node(), branch) {
			return cur
		}
	}

	return jump
}

// isJumpTarget matches a label by its name, since labels are unique in a
// function. A continue passes through a switch or a select to the loop.
func isJumpTarget(node ast.Node, branch *ast.BranchStmt) bool {
	switch typed := node.(type) {
	case *ast.LabeledStmt:
		return branch.Label != nil && branch.Label.Name == typed.Label.Name
	case *ast.ForStmt, *ast.RangeStmt:
		return branch.Label == nil
	case *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
		return branch.Label == nil && branch.Tok == token.BREAK
	default:
		return false
	}
}

// haltsTest resolves the callee instead of the receiver type, so a method
// promoted from an embedded testing.T counts too.
func haltsTest(call *ast.CallExpr, info *types.Info) bool {
	callee := typeutil.Callee(info, call)

	return callee != nil && callee.Pkg() != nil && callee.Pkg().Path() == testingPkgPath && haltingFailMethods[callee.Name()]
}

// requireCheck returns the name of the testify check that call runs, or ""
// for any other call. require.New checks nothing.
func requireCheck(call *ast.CallExpr, info *types.Info) string {
	callee, isFunc := typeutil.Callee(info, call).(*types.Func)
	if !isFunc || callee.Pkg() == nil || callee.Pkg().Path() != requirePkgPath || callee.Name() == newFunc {
		return ""
	}

	return callee.Name()
}

// caseTests returns the expressions that pick clause, which its body follows
// as siblings in the tree. A default has none.
func caseTests(clause inspector.Cursor) []inspector.Cursor {
	var tests []inspector.Cursor

	for child := range clause.Children() {
		if child.ParentEdgeKind() == edge.CaseClause_List {
			tests = append(tests, child)
		}
	}

	return tests
}

// loopCanSkipClose reports whether exit can follow a loop without a single
// iteration. The initializer and first condition still run in that case.
func loopCanSkipClose(use, exit inspector.Cursor) bool {
	for cur := range use.Enclosing() {
		if cur.Contains(exit) {
			break
		}

		if cur.ParentEdgeKind() == edge.RangeStmt_Body || cur.ParentEdgeKind() == edge.ForStmt_Post {
			return true
		}

		if loop, ok := cur.Parent().Node().(*ast.ForStmt); ok && loop.Body == cur.Node() && loop.Cond != nil {
			return true
		}
	}

	return false
}

// fallsThroughTo follows consecutive fallthroughs because each one skips
// the next case's tests, even when that case is the default.
func fallsThroughTo(clause, later inspector.Cursor) bool {
	for next, ok := clause.NextSibling(); ok; next, ok = clause.NextSibling() {
		last, hasLast := clause.LastChild()
		if !hasLast {
			return false
		}

		branch, isBranch := last.Node().(*ast.BranchStmt)
		if !isBranch || branch.Tok != token.FALLTHROUGH {
			return false
		}

		if next.Contains(later) {
			return true
		}

		clause = next
	}

	return false
}

// inOtherArm reports whether arm and later are in two arms of one statement,
// of which only one runs.
func inOtherArm(arm, later inspector.Cursor) bool {
	parent := arm.Parent()

	kind := arm.ParentEdgeKind()
	if kind == edge.IfStmt_Body {
		return parent.Contains(later)
	}

	return (kind == edge.CaseClause_Body || kind == edge.CommClause_Body) &&
		!parent.Contains(later) && parent.Parent().Contains(later) && !fallsThroughTo(parent, later)
}

// endsGoroutine reports whether call is a panic, a log.Fatal, or an os.Exit,
// none of which returns to the statements after it.
func endsGoroutine(call *ast.CallExpr, info *types.Info) bool {
	if isBuiltinCall(call, info, builtinPanic) {
		return true
	}

	callee := typeutil.StaticCallee(info, call)
	if callee == nil || callee.Pkg() == nil {
		return false
	}

	return callee.FullName() == "os.Exit" || callee.Pkg().Path() == "log" && strings.HasPrefix(callee.Name(), fatalMethodName)
}
