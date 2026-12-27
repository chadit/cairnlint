package analyzers

import (
	"go/ast"
	"go/token"
	"go/types"
	"iter"
	"slices"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/edge"
	"golang.org/x/tools/go/ast/inspector"
	"golang.org/x/tools/go/types/typeutil"
)

// osOpenFunc is the full name go/types gives os.Open. skippedclose leaves
// that call to opennodefer, so both analyzers match it.
const osOpenFunc = "os.Open"

// openNoDeferAnalyzer returns an analyzer that flags an os.Open call when
// an unconditional plain Close follows intervening work and no defer or
// other owner releases the file. A return or panic during that work can
// bypass the Close and leak the file.
func openNoDeferAnalyzer() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name:     "opennodefer",
		Doc:      "flags a file opened with os.Open and closed by a plain Close; a return or panic before the Close leaks a file that defer would release",
		Run:      runOnOpened(checkOpenNoDefer),
		Requires: []*analysis.Analyzer{inspect.Analyzer},
	}
}

// checkOpenNoDefer reports the assignment, because the defer that fixes it
// goes right after the error check there.
func checkOpenNoDefer(pass *analysis.Pass, opened *openedValue) {
	callee := typeutil.StaticCallee(pass.TypesInfo, opened.call)
	if callee == nil || callee.FullName() != osOpenFunc || !opened.closedWithoutDefer() {
		return
	}

	name := opened.value.Name()
	pass.Reportf(opened.assign.Node().Pos(), "%s is opened with os.Open and closed without defer, so a return or panic before the Close leaks it; %s",
		name, deferAdvice(name, opened.inLoop(), isTestFile(pass, opened.call)))
}

// runOnOpened returns the Run function of an analyzer that looks at one
// assignment at a time. The variable it sets is the one whose Close the rest
// of the statement list has to protect.
func runOnOpened(check func(*analysis.Pass, *openedValue)) func(*analysis.Pass) (any, error) {
	return func(pass *analysis.Pass) (any, error) {
		insp, castOK := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
		if !castOK {
			return nil, nil
		}

		for opened := range openedValues(insp, pass.TypesInfo) {
			check(pass, opened)
		}

		return nil, nil
	}
}

// deferAdvice names the fix that fits where the value is opened. In a loop a
// defer or a t.Cleanup would hold every value until the function or test ends.
func deferAdvice(name string, inLoop, inTest bool) string {
	advice := "add defer " + name + ".Close() after the error check"

	switch {
	case inLoop:
		return "move the loop body into a function that defers " + name + ".Close()"
	case inTest:
		return advice + ", or close it in t.Cleanup"
	default:
		return advice
	}
}

// openedValue is one assignment of a call's value and error, and the
// variables it sets. A blank or a field in the error's place leaves err
// without an object to follow.
type openedValue struct {
	info   *types.Info
	call   *ast.CallExpr
	value  types.Object
	err    types.Object
	assign inspector.Cursor
}

// openedValues yields every assignment that sets a variable and one other
// operand from a single call. It leaves out a named result, because a bare
// return can hand that to the caller without naming the value.
func openedValues(insp *inspector.Inspector, info *types.Info) iter.Seq[*openedValue] {
	return func(yield func(*openedValue) bool) {
		for cur := range insp.Root().Preorder((*ast.AssignStmt)(nil)) {
			assign, isAssign := cur.Node().(*ast.AssignStmt)
			if !isAssign || len(assign.Lhs) != 2 || len(assign.Rhs) != 1 {
				continue
			}

			call, isCall := assign.Rhs[0].(*ast.CallExpr)
			value, hasValue := identObject(assign.Lhs[0], info)

			if !isCall || !hasValue {
				continue
			}

			if valueVar, isVar := value.(*types.Var); isVar && valueVar.Kind() == types.ResultVar {
				continue
			}

			opened := &openedValue{info: info, call: call, value: value, assign: cur}
			opened.err, _ = identObject(assign.Lhs[1], info)

			if !yield(opened) {
				return
			}
		}
	}
}

// inLoop reports whether the assignment is in a loop within the same function.
// Each invocation of a function literal has its own defer scope.
func (ov *openedValue) inLoop() bool {
	var stack []ast.Node
	for cur := range ov.assign.Enclosing() {
		stack = append(stack, cur.Node())
	}

	slices.Reverse(stack)

	return isInsideLoop(stack)
}

// closedWithoutDefer reports whether the statements after the assignment
// leave the Close to a plain call. A Close immediately after the error check
// needs no defer because there is no intervening work.
func (ov *openedValue) closedWithoutDefer() bool {
	stmts, onlyChecked := ov.stmtsAfter()

	before, closeCall := ov.plainClose(stmts)
	if !closeCall.Valid() {
		return false
	}

	for _, stmt := range stmts[:before] {
		onlyChecked = onlyChecked && ov.checksErr(stmt)
	}

	return !onlyChecked || !ov.firstUseIn(stmts[before], closeCall)
}

// plainClose returns the first Close in stmts that runs whenever execution
// reaches its statement, and how many statements come before that one. The
// Close is invalid when there is none, or when a defer or another owner may
// release the value.
func (ov *openedValue) plainClose(stmts []inspector.Cursor) (int, inspector.Cursor) {
	var (
		before int
		first  inspector.Cursor
	)

	for idx, stmt := range stmts {
		closeCall, reassigned, released := ov.scanStmt(stmt)
		if released {
			return 0, inspector.Cursor{}
		}

		if !first.Valid() {
			before, first = idx, closeCall
		}

		if reassigned || leavesList(stmt) {
			break
		}
	}

	if !first.Valid() || ov.capturedBefore() {
		return 0, inspector.Cursor{}
	}

	return before, first
}

// stmtsAfter returns the statements after the assignment and whether only a
// failure check could have intervened. An if with the assignment in its init
// can run its body on success or be a guard before the next statement.
func (ov *openedValue) stmtsAfter() ([]inspector.Cursor, bool) {
	stmt := ov.assign
	onlyChecked := true

	if branch, ok := stmt.Parent().Node().(*ast.IfStmt); ok && branch.Init == stmt.Node() {
		stmt = stmt.Parent()

		if ov.testsSuccess(stmt.Child(branch.Cond)) {
			return slices.Collect(stmt.ChildAt(edge.IfStmt_Body, -1).Children()), true
		}

		_, _, released := ov.scanStmt(stmt.Child(branch.Body))
		if !released && branch.Else != nil {
			_, _, released = ov.scanStmt(stmt.Child(branch.Else))
		}

		if released {
			return nil, false
		}

		onlyChecked = ov.checksErr(stmt)
	}

	if stmt.ParentEdgeKind() == edge.LabeledStmt_Stmt {
		stmt = stmt.Parent()
	}

	if stmt.ParentEdgeIndex() < 0 {
		return nil, false
	}

	var stmts []inspector.Cursor
	for next, ok := stmt.NextSibling(); ok; next, ok = next.NextSibling() {
		stmts = append(stmts, next)
	}

	return stmts, onlyChecked
}

// usesIn compares go/types objects so an analyzer ignores calls to Close on
// a variable that shadows the assigned one.
func (ov *openedValue) usesIn(root inspector.Cursor) iter.Seq[inspector.Cursor] {
	return func(yield func(inspector.Cursor) bool) {
		for cur := range root.Preorder((*ast.Ident)(nil)) {
			if ov.isVar(cur.Node(), ov.value) && !yield(cur) {
				return
			}
		}
	}
}

// isVar reports whether node is a use of obj. A declaration has no use entry,
// so without the nil check it would match an error that has no object.
func (ov *openedValue) isVar(node ast.Node, obj types.Object) bool {
	ident, isIdent := node.(*ast.Ident)

	return isIdent && obj != nil && ov.info.Uses[ident] == obj
}

// scanStmt returns the first unconditional Close, whether the variable gets
// replaced unconditionally, and whether another owner or a defer releases it.
// The right side of a write still sees the old value. A conditional write
// hides it only for the rest of that branch.
func (ov *openedValue) scanStmt(stmt inspector.Cursor) (inspector.Cursor, bool, bool) {
	var (
		closeCall, write, scope inspector.Cursor
		reassigned              bool
	)

	for use := range ov.usesIn(stmt) {
		if scope.Valid() && scope.Contains(use) && !write.Contains(use) {
			continue
		}

		if use.ParentEdgeKind() == edge.AssignStmt_Lhs {
			write = use.Parent()
			scope = writeScope(write, stmt)
			reassigned = runsWith(use, stmt)

			continue
		}

		if ov.deferred(use) || ov.handedOver(use) {
			return inspector.Cursor{}, false, true
		}

		if !closeCall.Valid() && isCloseReceiver(use) &&
			use.Parent().ParentEdgeKind() == edge.CallExpr_Fun && runsWith(use, stmt) {
			closeCall = use.Parent().Parent()
		}
	}

	return closeCall, reassigned, false
}

// firstUseIn excludes work before the Close, even when that work never
// touches the value. An enclosing call runs after its arguments.
func (ov *openedValue) firstUseIn(stmt, closeCall inspector.Cursor) bool {
	for cur := range stmt.Preorder((*ast.CallExpr)(nil), (*ast.Ident)(nil)) {
		if cur == closeCall {
			return true
		}

		if call, ok := cur.Node().(*ast.CallExpr); ok && !cur.Contains(closeCall) &&
			!ov.info.Types[call.Fun].IsType() && !ov.inOtherLiteral(cur) {
			return false
		}

		if cur.ParentEdgeKind() != edge.AssignStmt_Lhs && ov.isVar(cur.Node(), ov.value) {
			return false
		}
	}

	return false
}

// checksErr accepts a failure guard or an assertion on the assigned error.
// A different initializer may replace the error, and an else can run on success.
func (ov *openedValue) checksErr(stmt inspector.Cursor) bool {
	switch node := stmt.Node().(type) {
	case *ast.IfStmt:
		if node.Init != nil && node.Init != ov.assign.Node() || node.Else != nil {
			return false
		}

		for range ov.usesIn(stmt.Child(node.Body)) {
			return false
		}

		return ov.checksOpenError(stmt.Child(node.Cond))
	case *ast.ExprStmt:
		return ov.checksOpenError(stmt.Child(node.X))
	default:
		return false
	}
}

// checksOpenError requires each side of || to check the error or a nil
// value because an independent condition can skip the Close on success.
func (ov *openedValue) checksOpenError(checked inspector.Cursor) bool {
	checked = checked.Unparen()
	if binary, ok := checked.Node().(*ast.BinaryExpr); ok {
		if binary.Op == token.LOR {
			return ov.checksOpenError(checked.Child(binary.X)) && ov.checksOpenError(checked.Child(binary.Y))
		}

		if obj, matched := errEqNilObject(binary, ov.info); matched {
			return obj == ov.value
		}
	}

	var checksError bool

	for cur := range checked.Preorder((*ast.Ident)(nil)) {
		if ov.isVar(cur.Node(), ov.value) {
			return false
		}

		checksError = checksError || ov.isVar(cur.Node(), ov.err)
	}

	return checksError
}

// deferred reports whether a defer statement or a testing Cleanup call closes
// the value or passes it to a helper. Nested calls run immediately, but a
// helper can return the function that closes the value later.
func (ov *openedValue) deferred(use inspector.Cursor) bool {
	if !isCloseReceiver(use) && ov.destination(use) != calleeBorrows {
		return false
	}

	for cur := range use.Enclosing((*ast.CallExpr)(nil)) {
		if cur.Contains(ov.assign) {
			return false
		}

		call, isCall := cur.Node().(*ast.CallExpr)
		if !isCall || ov.info.Types[call.Fun].IsType() {
			continue
		}

		if cur.ParentEdgeKind() == edge.DeferStmt_Call || isTestingCleanupCall(call, ov.info) {
			return true
		}

		if !ov.inOtherLiteral(use) {
			outer := cur.UnparenEnclosing().Parent()
			parent, ok := outer.Node().(*ast.CallExpr)

			return ok && (isTestingCleanupCall(parent, ov.info) ||
				ast.Unparen(parent.Fun) == call && outer.ParentEdgeKind() == edge.DeferStmt_Call)
		}
	}

	return false
}

// handedOver reports whether use gives the value, its Close method, or a
// function literal that closes it to something that may own the Close.
func (ov *openedValue) handedOver(use inspector.Cursor) bool {
	if ov.destination(use) == otherOwner {
		return true
	}

	if !isCloseReceiver(use) {
		return false
	}

	if ov.destination(use.Parent()) == otherOwner {
		return true
	}

	for lit := range use.Enclosing((*ast.FuncLit)(nil)) {
		if !lit.Contains(ov.assign) && ov.destination(lit) == otherOwner {
			return true
		}
	}

	return false
}

// capturedBefore reports whether a function literal above the assignment
// already defers the Close or owns it. The literal shares the variable, so it
// closes whatever value is in there when it runs.
func (ov *openedValue) capturedBefore() bool {
	for use := range ov.usesIn(ov.assign.Inspector().Root()) {
		if use.Node().Pos() >= ov.assign.Node().Pos() {
			return false
		}

		if ov.inOtherLiteral(use) && (ov.deferred(use) || ov.handedOver(use)) {
			return true
		}
	}

	return false
}

// inOtherLiteral reports whether use sits in a function literal that does not
// hold the assignment.
func (ov *openedValue) inOtherLiteral(use inspector.Cursor) bool {
	for lit := range use.Enclosing((*ast.FuncLit)(nil)) {
		return !lit.Contains(ov.assign)
	}

	return false
}

// valueDestination distinguishes calls that borrow the value from uses
// that may transfer responsibility for closing it, such as returning it.
type valueDestination int

const (
	// staysPut covers a read, a comparison, and an assignment to blank.
	staysPut valueDestination = iota

	// calleeBorrows is a call argument. The caller still owns the Close.
	calleeBorrows

	// otherOwner is a place that may outlive or duplicate the variable, so the
	// Close may belong to it.
	otherOwner
)

// destination follows value outward through the expressions that still hold
// it, such as a type assertion. A composite literal is another owner unless it
// is a call argument.
func (ov *openedValue) destination(value inspector.Cursor) valueDestination {
	holder := value.Parent()

	switch node := holder.Node().(type) {
	case *ast.ParenExpr, *ast.UnaryExpr, *ast.KeyValueExpr, *ast.TypeAssertExpr:
		return ov.destination(holder)
	case *ast.CompositeLit:
		if ov.destination(holder) != calleeBorrows {
			return otherOwner
		}

		return calleeBorrows
	case *ast.CallExpr:
		return ov.callDestination(holder, node)
	case *ast.ReturnStmt, *ast.SendStmt, *ast.ValueSpec:
		return otherOwner
	case *ast.AssignStmt:
		if value.ParentEdgeKind() == edge.AssignStmt_Rhs && !isIdentNamed(node.Lhs[value.ParentEdgeIndex()], "_") {
			return otherOwner
		}
	}

	return staysPut
}

// callDestination says where the value goes when it is an argument of the call
// at holder. A conversion still holds the value, append stores it in a slice,
// and any other call borrows its arguments.
func (ov *openedValue) callDestination(holder inspector.Cursor, call *ast.CallExpr) valueDestination {
	switch {
	case ov.info.Types[call.Fun].IsType():
		return ov.destination(holder)
	case isBuiltinCall(call, ov.info, builtinAppend):
		return otherOwner
	default:
		return calleeBorrows
	}
}

// writeScope bounds the statements that see a replacement value. A sibling
// branch or the next statement outside the block can still use the old one.
func writeScope(write, stmt inspector.Cursor) inspector.Cursor {
	for cur := write; cur != stmt; cur = cur.Parent() {
		switch cur.Node().(type) {
		case *ast.BlockStmt, *ast.CaseClause, *ast.CommClause:
			return cur
		}

		if cur.ParentEdgeKind() == edge.IfStmt_Else || cur.ParentEdgeKind() == edge.ForStmt_Post {
			return cur
		}
	}

	return stmt
}

// isCloseReceiver reports whether use is the x of x.Close, called or not.
func isCloseReceiver(use inspector.Cursor) bool {
	sel, isSel := use.Parent().Node().(*ast.SelectorExpr)

	return isSel && sel.Sel.Name == closeMethodName
}

// runsWith reports whether node always runs when stmt does. A nested block,
// which includes a function literal's body, may not run, and neither may an
// else branch, the post statement of a loop, or the right side of && or ||.
func runsWith(node, stmt inspector.Cursor) bool {
	for cur := range node.Enclosing() {
		if _, isBlock := cur.Node().(*ast.BlockStmt); isBlock {
			return false
		}

		if cur == stmt {
			return true
		}

		if kind := cur.ParentEdgeKind(); kind == edge.IfStmt_Else || kind == edge.ForStmt_Post {
			return false
		}

		binary, isBinary := cur.Parent().Node().(*ast.BinaryExpr)
		if isBinary && cur.ParentEdgeKind() == edge.BinaryExpr_Y && (binary.Op == token.LAND || binary.Op == token.LOR) {
			return false
		}
	}

	return false
}

// leavesList reports whether stmt always jumps away, so only a jump to a label
// reaches the statements after it.
func leavesList(stmt inspector.Cursor) bool {
	switch stmt.Node().(type) {
	case *ast.ReturnStmt, *ast.BranchStmt:
		return true
	default:
		return false
	}
}
