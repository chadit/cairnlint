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

// openNoDeferAnalyzer returns an analyzer that flags a file opened with
// os.Open that only a plain Close releases. A file opened for writing may take
// a plain Close, because Close can report a delayed write error. A read-only
// file has none, so the plain Close only adds paths that leak it.
func openNoDeferAnalyzer() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name:     "opennodefer",
		Doc:      "flags a file opened with os.Open and closed by a plain Close; a return or panic before the Close leaks a file that defer would release",
		Run:      runOpenNoDefer,
		Requires: []*analysis.Analyzer{inspect.Analyzer},
	}
}

// runOpenNoDefer starts from the assignment, because the variable it sets is
// the one whose Close the rest of the statement list has to defer.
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

		opened := newOpenedFile(insp, node, pass.TypesInfo)
		if opened == nil || !opened.closedWithoutDefer() {
			return true
		}

		name := opened.file.Name()
		pass.Reportf(node.Pos(), "%s is opened with os.Open and closed without defer, so a return or panic before the Close leaks it; %s",
			name, deferAdvice(name, isInsideLoop(stack), isTestFile(pass, node)))

		return true
	})

	return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
}

// deferAdvice names the fix that fits where the open sits. In a loop a defer
// or a t.Cleanup would hold every file until the function or test ends.
func deferAdvice(name string, inLoop, inTest bool) string {
	switch {
	case inLoop:
		return "move the loop body into a function that defers " + name + ".Close()"
	case inTest:
		return "add defer " + name + ".Close() after the error check, or close it in t.Cleanup"
	default:
		return "add defer " + name + ".Close() after the error check"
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

// newOpenedFile returns nil unless node assigns an os.Open call to a plain
// variable. A field, an index expression, or a named result on the left already
// gives the file another owner, and a bare return hands a named result back
// without naming it. The callee is matched by its full name, which keeps the
// Open method of os.Root out.
func newOpenedFile(insp *inspector.Inspector, node ast.Node, info *types.Info) *openedFile {
	assign, isAssign := node.(*ast.AssignStmt)
	if !isAssign {
		return nil
	}

	call, isCall := assign.Rhs[0].(*ast.CallExpr)
	if !isCall {
		return nil
	}

	callee := typeutil.StaticCallee(info, call)
	if callee == nil || callee.FullName() != "os.Open" {
		return nil
	}

	fileIdent, isIdent := assign.Lhs[0].(*ast.Ident)
	if !isIdent {
		return nil
	}

	file := info.ObjectOf(fileIdent)
	if fileVar, isVar := file.(*types.Var); isVar && fileVar.Kind() == types.ResultVar {
		return nil
	}

	cursor, found := insp.Root().FindNode(assign)
	if !found {
		return nil
	}

	opened := &openedFile{info: info, file: file, assign: cursor}
	if errIdent, isErrIdent := assign.Lhs[1].(*ast.Ident); isErrIdent {
		opened.err = info.ObjectOf(errIdent)
	}

	return opened
}

// closedWithoutDefer reports whether the statements after the open hold a
// plain Close that runs whenever execution reaches its statement, with no
// deferred Close and no other owner. It stays quiet when only error checks
// come before that statement and the Close is the first use of the file in it,
// because opening the file was then the whole operation.
func (opened *openedFile) closedWithoutDefer() bool {
	var closed bool

	onlyChecked := true

	for _, stmt := range opened.stmtsAfter() {
		if opened.setAgain(stmt) {
			break
		}

		if opened.releasedElsewhere(stmt) {
			return false
		}

		closeCall, closesHere := opened.plainClose(stmt)
		if closesHere && onlyChecked && opened.firstUseIn(stmt, closeCall) {
			return false
		}

		closed = closed || closesHere
		onlyChecked = onlyChecked && opened.checksErr(stmt)

		if leavesList(stmt) {
			break
		}
	}

	return closed && !opened.capturedBefore()
}

// stmtsAfter returns the statements that follow the open in its list. The init
// of `if ...; err == nil` is followed by that body, where the file is open.
// Outside a list, the next sibling is another part of the parent statement,
// such as the post statement of a for, so nothing follows.
func (opened *openedFile) stmtsAfter() []inspector.Cursor {
	stmt := opened.assign

	if stmt.ParentEdgeKind() == edge.IfStmt_Init {
		stmt = stmt.Parent()

		if opened.isErrNil(stmt.ChildAt(edge.IfStmt_Cond, -1).Node()) {
			return slices.Collect(stmt.ChildAt(edge.IfStmt_Body, -1).Children())
		}
	}

	if stmt.ParentEdgeKind() == edge.LabeledStmt_Stmt {
		stmt = stmt.Parent()
	}

	if stmt.ParentEdgeIndex() < 0 {
		return nil
	}

	var stmts []inspector.Cursor
	for next, ok := stmt.NextSibling(); ok; next, ok = next.NextSibling() {
		stmts = append(stmts, next)
	}

	return stmts
}

// usesIn yields every use of the file's variable under root.
func (opened *openedFile) usesIn(root inspector.Cursor) iter.Seq[inspector.Cursor] {
	return func(yield func(inspector.Cursor) bool) {
		for cur := range root.Preorder((*ast.Ident)(nil)) {
			if opened.isVar(cur.Node(), opened.file) && !yield(cur) {
				return
			}
		}
	}
}

// isVar reports whether node is a use of obj. A declaration has no use entry,
// so without the nil check it would match an error that has no object.
func (opened *openedFile) isVar(node ast.Node, obj types.Object) bool {
	ident, isIdent := node.(*ast.Ident)

	return isIdent && obj != nil && opened.info.Uses[ident] == obj
}

// setAgain reports whether stmt always gives the variable a new value, which
// ends the life of the file this open returned. A fallback open inside an if
// does not count, since a Close further down then releases either file.
func (opened *openedFile) setAgain(stmt inspector.Cursor) bool {
	for use := range opened.usesIn(stmt) {
		if use.ParentEdgeKind() == edge.AssignStmt_Lhs && runsWith(use, stmt) {
			return true
		}
	}

	return false
}

// releasedElsewhere reports whether stmt defers the Close or gives the file to
// something that may own it.
func (opened *openedFile) releasedElsewhere(stmt inspector.Cursor) bool {
	for use := range opened.usesIn(stmt) {
		if opened.deferred(use) || opened.handedOver(use) {
			return true
		}
	}

	return false
}

// plainClose returns the Close call on the file that runs whenever stmt does.
func (opened *openedFile) plainClose(stmt inspector.Cursor) (inspector.Cursor, bool) {
	for use := range opened.usesIn(stmt) {
		if !isCloseReceiver(use) {
			continue
		}

		if method := use.Parent(); method.ParentEdgeKind() == edge.CallExpr_Fun && runsWith(use, stmt) {
			return method.Parent(), true
		}
	}

	return inspector.Cursor{}, false
}

// firstUseIn reports whether nothing in stmt touches the file before
// closeCall does.
func (opened *openedFile) firstUseIn(stmt, closeCall inspector.Cursor) bool {
	for use := range opened.usesIn(stmt) {
		return closeCall.Contains(use)
	}

	return false
}

// checksErr reports whether stmt only checks the error from the open: a bare
// `if` on it, or a call that takes it such as require.NoError(t, err). An `if`
// with an init is left out, because it usually assigns err from other work.
func (opened *openedFile) checksErr(stmt inspector.Cursor) bool {
	checked := stmt

	switch node := stmt.Node().(type) {
	case *ast.IfStmt:
		if node.Init != nil || node.Else != nil || opened.isErrNil(node.Cond) {
			return false
		}

		checked = stmt.ChildAt(edge.IfStmt_Cond, -1)
	case *ast.ExprStmt:
	default:
		return false
	}

	for range opened.usesIn(stmt) {
		return false
	}

	for cur := range checked.Preorder((*ast.Ident)(nil)) {
		if opened.isVar(cur.Node(), opened.err) {
			return true
		}
	}

	return false
}

// isErrNil reports whether cond compares the error from the open to nil with
// ==, the condition that guards the success path.
func (opened *openedFile) isErrNil(cond ast.Node) bool {
	compare, isCompare := cond.(*ast.BinaryExpr)
	if !isCompare || compare.Op != token.EQL {
		return false
	}

	return opened.isVar(compare.X, opened.err) && opened.info.Types[compare.Y].IsNil()
}

// deferred reports whether a defer statement or a testing Cleanup call closes
// the file at use or passes it to a helper. A defer that also holds the open
// is not one, since it runs the open and the Close together.
func (opened *openedFile) deferred(use inspector.Cursor) bool {
	if !isCloseReceiver(use) && opened.destination(use) != calleeBorrows {
		return false
	}

	for cur := range use.Enclosing((*ast.DeferStmt)(nil), (*ast.CallExpr)(nil)) {
		if cur.Contains(opened.assign) {
			return false
		}

		call, isCall := cur.Node().(*ast.CallExpr)
		if !isCall || isTestingCleanupCall(call, opened.info) {
			return true
		}
	}

	return false
}

// handedOver reports whether use gives the file, its Close method, or a
// function literal that closes it to something that may own the Close.
func (opened *openedFile) handedOver(use inspector.Cursor) bool {
	if opened.destination(use) == otherOwner {
		return true
	}

	if !isCloseReceiver(use) {
		return false
	}

	if opened.destination(use.Parent()) == otherOwner {
		return true
	}

	for lit := range use.Enclosing((*ast.FuncLit)(nil)) {
		if !lit.Contains(opened.assign) && opened.destination(lit) == otherOwner {
			return true
		}
	}

	return false
}

// capturedBefore reports whether a function literal written above the open
// already defers the Close or owns it. The literal shares the variable, so it
// closes whatever file is in there when it runs.
func (opened *openedFile) capturedBefore() bool {
	for use := range opened.usesIn(opened.assign.Inspector().Root()) {
		if use.Node().Pos() >= opened.assign.Node().Pos() {
			return false
		}

		if opened.inOtherLiteral(use) && (opened.deferred(use) || opened.handedOver(use)) {
			return true
		}
	}

	return false
}

// inOtherLiteral reports whether use sits in a function literal that does not
// hold the open.
func (opened *openedFile) inOtherLiteral(use inspector.Cursor) bool {
	for lit := range use.Enclosing((*ast.FuncLit)(nil)) {
		return !lit.Contains(opened.assign)
	}

	return false
}

// fileDestination says where an expression that holds the file goes.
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
func (opened *openedFile) destination(value inspector.Cursor) fileDestination {
	holder := value.Parent()

	switch node := holder.Node().(type) {
	case *ast.ParenExpr, *ast.UnaryExpr, *ast.KeyValueExpr:
		return opened.destination(holder)
	case *ast.CompositeLit:
		if opened.destination(holder) != calleeBorrows {
			return otherOwner
		}

		return calleeBorrows
	case *ast.CallExpr:
		return opened.callDestination(holder, node)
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
func (opened *openedFile) callDestination(holder inspector.Cursor, call *ast.CallExpr) fileDestination {
	switch {
	case opened.info.Types[call.Fun].IsType():
		return opened.destination(holder)
	case isBuiltinCall(call, opened.info, builtinAppend):
		return otherOwner
	default:
		return calleeBorrows
	}
}

// isCloseReceiver reports whether use is the x of x.Close, called or not.
func isCloseReceiver(use inspector.Cursor) bool {
	sel, isSel := use.Parent().Node().(*ast.SelectorExpr)

	return isSel && sel.Sel.Name == "Close"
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
