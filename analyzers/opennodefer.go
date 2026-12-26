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

// openNoDeferAnalyzer returns an analyzer that flags an os.Open call when
// an unconditional plain Close follows intervening work and no defer or
// other owner releases the file. A return or panic during that work can
// bypass the Close and leak the file.
func openNoDeferAnalyzer() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name:     "opennodefer",
		Doc:      "flags a file opened with os.Open and closed by a plain Close; a return or panic before the Close leaks a file that defer would release",
		Run:      runOpenNoDefer,
		Requires: []*analysis.Analyzer{inspect.Analyzer},
	}
}

// runOpenNoDefer starts from the assignment, because the variable it sets is
// the one whose Close the rest of the statement list has to defer. A bare
// return can hand a named result to the caller without naming the file.
func runOpenNoDefer(pass *analysis.Pass) (any, error) {
	insp, castOK := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	if !castOK {
		return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
	}

	nodeFilter := []ast.Node{
		(*ast.AssignStmt)(nil),
	}

	insp.WithStack(nodeFilter, func(node ast.Node, push bool, stack []ast.Node) bool {
		if !push {
			return true
		}

		assign, isAssign := node.(*ast.AssignStmt)
		if !isAssign || len(assign.Lhs) != 2 || len(assign.Rhs) != 1 {
			return true
		}

		call, isCall := assign.Rhs[0].(*ast.CallExpr)
		if !isCall {
			return true
		}

		callee := typeutil.StaticCallee(pass.TypesInfo, call)
		if callee == nil || callee.FullName() != "os.Open" {
			return true
		}

		fileIdent, isIdent := assign.Lhs[0].(*ast.Ident)
		if !isIdent {
			return true
		}

		file := pass.TypesInfo.ObjectOf(fileIdent)
		if fileVar, isVar := file.(*types.Var); isVar && fileVar.Kind() == types.ResultVar {
			return true
		}

		cursor, found := insp.Root().FindNode(assign)
		if !found {
			return true
		}

		opened := &openedFile{info: pass.TypesInfo, file: file, assign: cursor}
		if errIdent, isErrIdent := assign.Lhs[1].(*ast.Ident); isErrIdent {
			opened.err = pass.TypesInfo.ObjectOf(errIdent)
		}

		if !opened.closedWithoutDefer() {
			return true
		}

		name := file.Name()
		pass.Reportf(node.Pos(), "%s is opened with os.Open and closed without defer, so a return or panic before the Close leaks it; %s",
			name, deferAdvice(name, isInsideLoop(stack), isTestFile(pass, node)))

		return true
	})

	return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
}

// deferAdvice names the fix that fits where the open sits. In a loop a defer
// or a t.Cleanup would hold every file until the function or test ends.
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

// openedFile is one os.Open assignment and the variables it sets. A blank or a
// field in the error's place leaves err without an object to follow.
type openedFile struct {
	info   *types.Info
	file   types.Object
	err    types.Object
	assign inspector.Cursor
}

// closedWithoutDefer reports whether the statements after the open hold a
// plain Close that runs whenever execution reaches its statement, with no
// deferred Close and no other owner. A Close immediately after the error
// check needs no defer because there is no intervening work.
func (of *openedFile) closedWithoutDefer() bool {
	var closed bool

	stmts, onlyChecked := of.stmtsAfter()

	for _, stmt := range stmts {
		closeCall, reassigned, released := of.scanStmt(stmt)
		if released {
			return false
		}

		if closeCall.Valid() && onlyChecked && of.firstUseIn(stmt, closeCall) {
			return false
		}

		closed = closed || closeCall.Valid()
		onlyChecked = onlyChecked && of.checksErr(stmt)

		if reassigned || leavesList(stmt) {
			break
		}
	}

	return closed && !of.capturedBefore()
}

// stmtsAfter returns the statements after the open and whether only a
// failure check could have intervened. An open in an if initializer can
// reach the success body directly or pass a guard before the next statement.
func (of *openedFile) stmtsAfter() ([]inspector.Cursor, bool) {
	stmt := of.assign
	onlyChecked := true

	if branch, ok := stmt.Parent().Node().(*ast.IfStmt); ok && branch.Init == stmt.Node() {
		stmt = stmt.Parent()

		if obj, ok := errEqNilObject(ast.Unparen(branch.Cond), of.info); ok && obj == of.err {
			return slices.Collect(stmt.ChildAt(edge.IfStmt_Body, -1).Children()), true
		}

		_, _, released := of.scanStmt(stmt.Child(branch.Body))
		if !released && branch.Else != nil {
			_, _, released = of.scanStmt(stmt.Child(branch.Else))
		}

		if released {
			return nil, false
		}

		onlyChecked = of.checksErr(stmt)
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

// usesIn compares go/types objects so the analyzer ignores calls to Close
// on a variable that shadows the one assigned by Open.
func (of *openedFile) usesIn(root inspector.Cursor) iter.Seq[inspector.Cursor] {
	return func(yield func(inspector.Cursor) bool) {
		for cur := range root.Preorder((*ast.Ident)(nil)) {
			if of.isVar(cur.Node(), of.file) && !yield(cur) {
				return
			}
		}
	}
}

// isVar reports whether node is a use of obj. A declaration has no use entry,
// so without the nil check it would match an error that has no object.
func (of *openedFile) isVar(node ast.Node, obj types.Object) bool {
	ident, isIdent := node.(*ast.Ident)

	return isIdent && obj != nil && of.info.Uses[ident] == obj
}

// scanStmt returns the first unconditional Close, whether the variable gets
// replaced unconditionally, and whether another owner or a defer releases it.
// The right side of a write still sees the old file. A conditional write
// hides it only for the rest of that branch.
func (of *openedFile) scanStmt(stmt inspector.Cursor) (inspector.Cursor, bool, bool) {
	var (
		closeCall, write, scope inspector.Cursor
		reassigned              bool
	)

	for use := range of.usesIn(stmt) {
		if scope.Valid() && scope.Contains(use) && !write.Contains(use) {
			continue
		}

		if use.ParentEdgeKind() == edge.AssignStmt_Lhs {
			write = use.Parent()
			scope = writeScope(write, stmt)
			reassigned = runsWith(use, stmt)

			continue
		}

		if of.deferred(use) || of.handedOver(use) {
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
// touches the file. An enclosing call runs after its arguments.
func (of *openedFile) firstUseIn(stmt, closeCall inspector.Cursor) bool {
	for cur := range stmt.Preorder((*ast.CallExpr)(nil), (*ast.Ident)(nil)) {
		if cur == closeCall {
			return true
		}

		if call, ok := cur.Node().(*ast.CallExpr); ok && !cur.Contains(closeCall) &&
			!of.info.Types[call.Fun].IsType() && !of.inOtherLiteral(cur) {
			return false
		}

		if cur.ParentEdgeKind() != edge.AssignStmt_Lhs && of.isVar(cur.Node(), of.file) {
			return false
		}
	}

	return false
}

// checksErr accepts a failure guard or an assertion on the open error.
// A different initializer may replace the error, and an else can run on success.
func (of *openedFile) checksErr(stmt inspector.Cursor) bool {
	switch node := stmt.Node().(type) {
	case *ast.IfStmt:
		if node.Init != nil && node.Init != of.assign.Node() || node.Else != nil {
			return false
		}

		for range of.usesIn(stmt.Child(node.Body)) {
			return false
		}

		return of.checksOpenError(stmt.Child(node.Cond))
	case *ast.ExprStmt:
		return of.checksOpenError(stmt.Child(node.X))
	default:
		return false
	}
}

// checksOpenError requires each side of || to check the error or a nil
// file because an independent condition can skip the Close on success.
func (of *openedFile) checksOpenError(checked inspector.Cursor) bool {
	checked = checked.Unparen()
	if binary, ok := checked.Node().(*ast.BinaryExpr); ok {
		if binary.Op == token.LOR {
			return of.checksOpenError(checked.Child(binary.X)) && of.checksOpenError(checked.Child(binary.Y))
		}

		if obj, matched := errEqNilObject(binary, of.info); matched {
			return obj == of.file
		}
	}

	var checksError bool

	for cur := range checked.Preorder((*ast.Ident)(nil)) {
		if of.isVar(cur.Node(), of.file) {
			return false
		}

		checksError = checksError || of.isVar(cur.Node(), of.err)
	}

	return checksError
}

// deferred reports whether a defer statement or a testing Cleanup call closes
// the file or passes it to a helper. Nested calls run immediately, but a
// helper can return the function that closes the file later.
func (of *openedFile) deferred(use inspector.Cursor) bool {
	if !isCloseReceiver(use) && of.destination(use) != calleeBorrows {
		return false
	}

	for cur := range use.Enclosing((*ast.CallExpr)(nil)) {
		if cur.Contains(of.assign) {
			return false
		}

		call, isCall := cur.Node().(*ast.CallExpr)
		if !isCall || of.info.Types[call.Fun].IsType() {
			continue
		}

		if cur.ParentEdgeKind() == edge.DeferStmt_Call || isTestingCleanupCall(call, of.info) {
			return true
		}

		if !of.inOtherLiteral(use) {
			outer := cur.UnparenEnclosing().Parent()
			parent, ok := outer.Node().(*ast.CallExpr)

			return ok && (isTestingCleanupCall(parent, of.info) ||
				ast.Unparen(parent.Fun) == call && outer.ParentEdgeKind() == edge.DeferStmt_Call)
		}
	}

	return false
}

// handedOver reports whether use gives the file, its Close method, or a
// function literal that closes it to something that may own the Close.
func (of *openedFile) handedOver(use inspector.Cursor) bool {
	if of.destination(use) == otherOwner {
		return true
	}

	if !isCloseReceiver(use) {
		return false
	}

	if of.destination(use.Parent()) == otherOwner {
		return true
	}

	for lit := range use.Enclosing((*ast.FuncLit)(nil)) {
		if !lit.Contains(of.assign) && of.destination(lit) == otherOwner {
			return true
		}
	}

	return false
}

// capturedBefore reports whether a function literal written above the open
// already defers the Close or owns it. The literal shares the variable, so it
// closes whatever file is in there when it runs.
func (of *openedFile) capturedBefore() bool {
	for use := range of.usesIn(of.assign.Inspector().Root()) {
		if use.Node().Pos() >= of.assign.Node().Pos() {
			return false
		}

		if of.inOtherLiteral(use) && (of.deferred(use) || of.handedOver(use)) {
			return true
		}
	}

	return false
}

// inOtherLiteral reports whether use sits in a function literal that does not
// hold the open.
func (of *openedFile) inOtherLiteral(use inspector.Cursor) bool {
	for lit := range use.Enclosing((*ast.FuncLit)(nil)) {
		return !lit.Contains(of.assign)
	}

	return false
}

// fileDestination distinguishes calls that borrow the file from uses
// that may transfer responsibility for closing it, such as returning it.
type fileDestination int

const (
	// staysPut covers a read, a comparison, and an assignment to blank.
	staysPut fileDestination = iota

	// calleeBorrows is a call argument. The caller still owns the Close.
	calleeBorrows

	// otherOwner is a place that may outlive or duplicate the variable, so the
	// Close may belong to it.
	otherOwner
)

// destination follows value outward through the expressions that still hold
// the file. A composite literal is another owner unless it is a call argument.
func (of *openedFile) destination(value inspector.Cursor) fileDestination {
	holder := value.Parent()

	switch node := holder.Node().(type) {
	case *ast.ParenExpr, *ast.UnaryExpr, *ast.KeyValueExpr:
		return of.destination(holder)
	case *ast.CompositeLit:
		if of.destination(holder) != calleeBorrows {
			return otherOwner
		}

		return calleeBorrows
	case *ast.CallExpr:
		return of.callDestination(holder, node)
	case *ast.ReturnStmt, *ast.SendStmt, *ast.ValueSpec:
		return otherOwner
	case *ast.AssignStmt:
		if value.ParentEdgeKind() == edge.AssignStmt_Rhs && !isIdentNamed(node.Lhs[value.ParentEdgeIndex()], "_") {
			return otherOwner
		}
	}

	return staysPut
}

// callDestination says where the file goes when it is an argument of the call
// at holder. A conversion still holds the file, append stores it in a slice,
// and any other call borrows its arguments.
func (of *openedFile) callDestination(holder inspector.Cursor, call *ast.CallExpr) fileDestination {
	switch {
	case of.info.Types[call.Fun].IsType():
		return of.destination(holder)
	case isBuiltinCall(call, of.info, builtinAppend):
		return otherOwner
	default:
		return calleeBorrows
	}
}

// writeScope bounds the statements that see a replacement file. A sibling
// branch or the next statement outside the block can still use the old file.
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
