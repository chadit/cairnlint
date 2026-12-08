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

// bareChanReceiveAnalyzer returns an analyzer that flags a bare channel
// receive in a test that waits on one channel while a goroutine it started
// reports on another. When the goroutine ends before anything fires the
// awaited channel, the test hangs until the package timeout and the
// goroutine's error sits unread.
func bareChanReceiveAnalyzer() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name:     "barechanreceive",
		Doc:      "flags a bare channel receive in a test that waits on one channel while a goroutine's result sits unread on another",
		Run:      runBareChanReceive,
		Requires: []*analysis.Analyzer{inspect.Analyzer},
	}
}

func runBareChanReceive(pass *analysis.Pass) (any, error) {
	if !hasTestFiles(pass) {
		return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
	}

	insp, castOK := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	if !castOK {
		return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
	}

	nodeFilter := []ast.Node{
		(*ast.FuncDecl)(nil),
		(*ast.FuncLit)(nil),
	}

	insp.WithStack(nodeFilter, func(node ast.Node, push bool, stack []ast.Node) bool {
		if !push {
			return true
		}

		// A synctest bubble fails the test on deadlock instead of hanging,
		// and nothing nested in a non-test file or a bubble can qualify.
		if !isTestFile(pass, node) || isInsideSynctestClosure(stack, pass.TypesInfo) {
			return false
		}

		if body := funcBody(node); body != nil {
			reportBareReceives(pass, collectBodyFacts(body, pass.TypesInfo))
		}

		return true
	})

	return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
}

// chanOp is a receive from a channel named by an identifier, written at pos.
// at is where it runs: the select's start for a receive in a case operand, or
// after the communication for one on the left of a case assignment. seq keeps
// source order among receives sharing one at. bare marks a receive outside a
// select case.
type chanOp struct {
	obj  types.Object
	pos  token.Pos
	at   token.Pos
	seq  int
	bare bool
}

// runsBefore reports whether op runs before other, using seq to order the
// receives that share one at.
func (op chanOp) runsBefore(other chanOp) bool {
	if op.at != other.at {
		return op.at < other.at
	}

	return op.seq < other.seq
}

// chanFire is a send on or close of a channel named by an identifier,
// written at pos. A receive that runs after from and before until finds it
// made.
type chanFire struct {
	obj   types.Object
	pos   token.Pos
	from  token.Pos
	until token.Pos
}

// runPoint is where a receive in a select case runs when that differs from
// where it is written, as the seq-th such receive in source order.
type runPoint struct {
	at  token.Pos
	seq int
}

// startedGoroutine is a go statement whose function literal sends on the
// channels in sends.
type startedGoroutine struct {
	stmt  *ast.GoStmt
	sends []types.Object
}

// bareReceiveFacts holds what one function body does with its channels,
// in source order, leaving nested function literals to their own check.
type bareReceiveFacts struct {
	locals     map[types.Object]bool
	fired      map[types.Object][]*ast.GoStmt
	selectRecv map[*ast.UnaryExpr]bool
	runsAt     map[*ast.UnaryExpr]runPoint
	caseSends  map[*ast.SendStmt]*ast.CommClause
	deferred   map[*ast.CallExpr]bool
	info       *types.Info
	goroutines []startedGoroutine
	selects    []*ast.SelectStmt
	receives   []chanOp
	bodyFires  []chanFire
	bodyEnd    token.Pos
}

// collectBodyFacts walks body without entering nested function literals,
// so a channel declared in an enclosing function is not local here.
func collectBodyFacts(body *ast.BlockStmt, info *types.Info) *bareReceiveFacts {
	facts := &bareReceiveFacts{
		locals:     map[types.Object]bool{},
		fired:      map[types.Object][]*ast.GoStmt{},
		selectRecv: map[*ast.UnaryExpr]bool{},
		runsAt:     map[*ast.UnaryExpr]runPoint{},
		caseSends:  map[*ast.SendStmt]*ast.CommClause{},
		deferred:   map[*ast.CallExpr]bool{},
		info:       info,
		bodyEnd:    body.End(),
	}

	ast.Inspect(body, func(node ast.Node) bool {
		if _, isLit := node.(*ast.FuncLit); isLit {
			return false
		}

		facts.record(node)

		return true
	})

	return facts
}

// record adds node to bf when it declares, sends on, closes, receives from,
// or starts a goroutine over a channel.
func (bf *bareReceiveFacts) record(node ast.Node) {
	switch typed := node.(type) {
	case *ast.Ident:
		if obj := bf.info.Defs[typed]; obj != nil {
			bf.locals[obj] = true
		}
	case *ast.GoStmt:
		bf.recordGoroutine(typed)
	case *ast.SelectStmt:
		bf.recordSelect(typed)
	case *ast.UnaryExpr:
		bf.recordReceive(typed)
	case *ast.RangeStmt:
		if obj := rangedChan(typed, bf.info); obj != nil {
			bf.receives = append(bf.receives, chanOp{obj: obj, pos: typed.Pos(), at: typed.Pos()})
		}
	case *ast.SendStmt:
		if obj := sentChan(typed, bf.info); obj != nil {
			bf.bodyFires = append(bf.bodyFires, bf.sendFire(obj, typed))
		}
	case *ast.DeferStmt:
		// A deferred close runs only once the function returns, and a blocked
		// receive keeps it from returning.
		bf.deferred[typed.Call] = true
	case *ast.CallExpr:
		if bf.deferred[typed] {
			return
		}

		if obj := closedChan(typed, bf.info); obj != nil {
			bf.bodyFires = append(bf.bodyFires, chanFire{obj: obj, pos: typed.Pos(), from: typed.End(), until: bf.bodyEnd})
		}
	}
}

// sendFire returns where a send on obj counts as made. A send evaluates its
// value first, so a receive inside that value comes before it, and a select
// case send has been made only inside its own case, since the select can
// pick another.
func (bf *bareReceiveFacts) sendFire(obj types.Object, send *ast.SendStmt) chanFire {
	if clause, isCase := bf.caseSends[send]; isCase {
		return chanFire{obj: obj, pos: send.Pos(), from: clause.Colon, until: clause.End()}
	}

	return chanFire{obj: obj, pos: send.Pos(), from: send.End(), until: bf.bodyEnd}
}

// recordSelect notes the select and each case's own send or receive. It moves
// each receive inside a case operand to the select's start, since Go
// evaluates every case operand on entering the select, and each receive on the
// left of a case assignment to after that case's communication. The send of a
// select with one case stays a plain send, since that select cannot finish
// without making it.
func (bf *bareReceiveFacts) recordSelect(stmt *ast.SelectStmt) {
	bf.selects = append(bf.selects, stmt)
	seq := 0

	moveReceives := func(exprs []ast.Expr, at token.Pos) {
		for _, expr := range exprs {
			ast.Inspect(expr, func(node ast.Node) bool {
				if recv, isRecv := node.(*ast.UnaryExpr); isRecv && recv.Op == token.ARROW {
					seq++
					bf.runsAt[recv] = runPoint{at: at, seq: seq}
				}

				return true
			})
		}
	}

	for _, clause := range stmt.Body.List {
		comm, isComm := clause.(*ast.CommClause)
		if !isComm {
			continue
		}

		if recv := commReceive(comm.Comm); recv != nil {
			bf.selectRecv[recv] = true
		}

		if send, isSend := comm.Comm.(*ast.SendStmt); isSend && len(stmt.Body.List) > 1 {
			bf.caseSends[send] = comm
		}

		moveReceives(caseOperands(comm.Comm), stmt.Pos())

		if assign, isAssign := comm.Comm.(*ast.AssignStmt); isAssign {
			moveReceives(assign.Lhs, assign.End())
		}
	}
}

// recordReceive adds a receive expression that names its channel by
// identifier, at the point recordSelect moved it to when it sits in a select
// case.
func (bf *bareReceiveFacts) recordReceive(expr *ast.UnaryExpr) {
	obj := receivedChan(expr, bf.info)
	if obj == nil {
		return
	}

	point, moved := bf.runsAt[expr]
	if !moved {
		point = runPoint{at: expr.Pos()}
	}

	bf.receives = append(bf.receives, chanOp{
		obj:  obj,
		pos:  expr.Pos(),
		at:   point.at,
		seq:  point.seq,
		bare: !bf.selectRecv[expr],
	})
}

// recordGoroutine notes the channels a go statement's function literal sends
// on, and marks each one it sends on or closes as fired by that statement when
// no return that can end the function holding the send or close comes first.
func (bf *bareReceiveFacts) recordGoroutine(stmt *ast.GoStmt) {
	lit, isLit := ast.Unparen(stmt.Call.Fun).(*ast.FuncLit)
	if !isLit {
		return
	}

	started := startedGoroutine{stmt: stmt}
	passed := passedArgs(stmt, lit, bf.info)
	assignedAt := firstAssignments(lit.Body, bf.info)

	// A send or close on a parameter, written before the body first assigns
	// that parameter, reaches the channel the go statement passed for it.
	// Anything else, nil included, stays as it is.
	reached := func(ch types.Object, pos token.Pos) types.Object {
		arg, isParam := passed[ch]
		assigned, isAssigned := assignedAt[ch]

		if !isParam || (isAssigned && pos >= assigned) {
			return ch
		}

		return arg
	}

	markFired := func(channel types.Object, pos, bound token.Pos) {
		if pos < bound {
			bf.fired[channel] = append(bf.fired[channel], stmt)
		}
	}

	inspectBounded(lit.Body, lit.Body.End(), func(node ast.Node, bound token.Pos) {
		// ast.Inspect visits nil after each node's children.
		if node == nil {
			return
		}

		if ch := reached(sentChan(node, bf.info), node.Pos()); ch != nil {
			started.sends = append(started.sends, ch)
			markFired(ch, node.Pos(), bound)
		}

		if ch := reached(closedChan(node, bf.info), node.Pos()); ch != nil {
			markFired(ch, node.Pos(), bound)
		}
	})

	bf.goroutines = append(bf.goroutines, started)
}

// waitsUnfired reports whether recv is a bare receive from a local channel
// that no goroutine started before recv fires before returning, and that the
// body has not sent on or closed. A send, close, or go statement in another
// case of a select that holds recv does not count, since Go runs only the case
// it picks.
func (bf *bareReceiveFacts) waitsUnfired(recv chanOp) bool {
	if !recv.bare || !bf.locals[recv.obj] {
		return false
	}

	if slices.ContainsFunc(bf.fired[recv.obj], func(stmt *ast.GoStmt) bool {
		return bf.startedBefore(stmt, recv)
	}) {
		return false
	}

	return !slices.ContainsFunc(bf.bodyFires, func(fire chanFire) bool {
		return fire.obj == recv.obj && fire.from < recv.at && recv.at < fire.until &&
			!bf.inSiblingCases(fire.pos, recv.pos)
	})
}

// startedBefore reports whether stmt starts its goroutine before recv runs,
// outside any select case that rules recv out.
func (bf *bareReceiveFacts) startedBefore(stmt *ast.GoStmt, recv chanOp) bool {
	return stmt.End() < recv.at && !bf.inSiblingCases(stmt.Pos(), recv.pos)
}

// unreadResult returns a local channel that a goroutine started before recv
// sends on and that the body has not received from since, or nil.
func (bf *bareReceiveFacts) unreadResult(recv chanOp) types.Object {
	for _, started := range bf.goroutines {
		if !bf.startedBefore(started.stmt, recv) {
			continue
		}

		if result := bf.firstUnread(started, recv); result != nil {
			return result
		}
	}

	return nil
}

// firstUnread returns the first channel started sends on, other than the
// one recv reads, that the body has not received from between the go
// statement and recv.
func (bf *bareReceiveFacts) firstUnread(started startedGoroutine, recv chanOp) types.Object {
	for _, result := range started.sends {
		if result != recv.obj && bf.locals[result] && !bf.receivedBetween(result, started.stmt.End(), recv) {
			return result
		}
	}

	return nil
}

// receivedBetween reports whether the body receives from obj, in a select
// case, a range, or a bare receive, after from and before the receive until
// runs, on every path that reaches until.
func (bf *bareReceiveFacts) receivedBetween(obj types.Object, from token.Pos, until chanOp) bool {
	return slices.ContainsFunc(bf.receives, func(recv chanOp) bool {
		return recv.obj == obj && recv.at > from && recv.runsBefore(until) &&
			bf.runsOnEveryPath(recv, until)
	})
}

// runsOnEveryPath reports whether every path that reaches until passes
// through recv. Go runs only the select case it picks, so for each select
// holding recv in a case, until has to sit in that same case, or after the
// select with every other case also receiving from recv's channel or ending
// the function.
func (bf *bareReceiveFacts) runsOnEveryPath(recv, until chanOp) bool {
	return !slices.ContainsFunc(bf.selects, func(stmt *ast.SelectStmt) bool {
		recvCase := pickedCase(stmt, recv.pos)
		if recvCase < 0 {
			return false
		}

		if untilCase := pickedCase(stmt, until.pos); untilCase >= 0 {
			return untilCase != recvCase
		}

		return !bf.otherCasesRead(stmt, recvCase, recv.obj)
	})
}

// otherCasesRead reports whether every case of stmt other than the one at
// skip receives from obj or ends the function, so the select cannot finish
// without reading obj.
func (bf *bareReceiveFacts) otherCasesRead(stmt *ast.SelectStmt, skip int, obj types.Object) bool {
	for index, clause := range stmt.Body.List {
		comm, isComm := clause.(*ast.CommClause)
		if !isComm || index == skip || endsFunction(comm.Body, bf.info) {
			continue
		}

		readHere := slices.ContainsFunc(bf.receives, func(recv chanOp) bool {
			return recv.obj == obj && pickedCase(stmt, recv.pos) == index
		})
		if !readHere {
			return false
		}
	}

	return true
}

// endsFunction reports whether stmts end in a return, a panic, or a testing
// call that stops the test goroutine, so the code after them never runs.
func endsFunction(stmts []ast.Stmt, info *types.Info) bool {
	if len(stmts) == 0 {
		return false
	}

	switch last := stmts[len(stmts)-1].(type) {
	case *ast.BranchStmt:
		// lastStmtTerminates counts any branch, but a break in a case leaves
		// only the select.
		return false
	case *ast.ExprStmt:
		if call, isCall := last.X.(*ast.CallExpr); isCall && isTestingMethodCall(call, info, haltingFailMethods) {
			return true
		}
	}

	return lastStmtTerminates(&ast.BlockStmt{List: stmts})
}

// inSiblingCases reports whether first and second sit in different cases of
// one select, outside the operands every case evaluates, so at most one of
// them runs.
func (bf *bareReceiveFacts) inSiblingCases(first, second token.Pos) bool {
	return slices.ContainsFunc(bf.selects, func(stmt *ast.SelectStmt) bool {
		firstCase, secondCase := pickedCase(stmt, first), pickedCase(stmt, second)

		return firstCase >= 0 && secondCase >= 0 && firstCase != secondCase
	})
}

// pickedCase returns the index of the case in stmt whose code at pos runs
// only when the select picks that case, or -1 when pos sits in no case or in
// a case operand.
func pickedCase(stmt *ast.SelectStmt, pos token.Pos) int {
	return slices.IndexFunc(stmt.Body.List, func(clause ast.Stmt) bool {
		comm, isComm := clause.(*ast.CommClause)
		if !isComm || !spans(comm, pos) {
			return false
		}

		return !slices.ContainsFunc(caseOperands(comm.Comm), func(operand ast.Expr) bool {
			return spans(operand, pos)
		})
	})
}

// spans reports whether pos falls inside node's source range.
func spans(node ast.Node, pos token.Pos) bool {
	return node.Pos() <= pos && pos < node.End()
}

// reportBareReceives reports each bare receive that waits on an unfired
// channel while a started goroutine's result sits unread.
func reportBareReceives(pass *analysis.Pass, facts *bareReceiveFacts) {
	for _, recv := range facts.receives {
		if !facts.waitsUnfired(recv) {
			continue
		}

		if result := facts.unreadResult(recv); result != nil {
			pass.Reportf(recv.pos,
				"bare receive from %s can block until the test times out if the goroutine that sends on %s ends first; receive both in one select",
				recv.obj.Name(), result.Name())
		}
	}
}

// passedArgs maps each parameter of lit to the identifier the go statement
// passes for it, since Go copies each argument into its parameter when the
// goroutine starts.
func passedArgs(stmt *ast.GoStmt, lit *ast.FuncLit, info *types.Info) map[types.Object]types.Object {
	sig, isSig := info.TypeOf(lit).(*types.Signature)
	if !isSig {
		return nil
	}

	params := sig.Params()

	fixed := params.Len()
	if sig.Variadic() {
		// A variadic parameter collects its arguments into a new slice.
		fixed--
	}

	// A call that spreads a multi-value result passes fewer arguments.
	if len(stmt.Call.Args) < fixed {
		return nil
	}

	passed := make(map[types.Object]types.Object, fixed)

	for index := range fixed {
		if arg, _ := identObject(ast.Unparen(stmt.Call.Args[index]), info); arg != nil {
			passed[params.At(index)] = arg
		}
	}

	return passed
}

// firstAssignments returns where body first writes each object, through an
// assignment or a range that assigns its key or value to existing variables.
func firstAssignments(body *ast.BlockStmt, info *types.Info) map[types.Object]token.Pos {
	first := map[types.Object]token.Pos{}

	ast.Inspect(body, func(node ast.Node) bool {
		for _, target := range assignedExprs(node) {
			obj, _ := identObject(ast.Unparen(target), info)
			if _, seen := first[obj]; obj != nil && !seen {
				first[obj] = node.Pos()
			}
		}

		return true
	})

	return first
}

// assignedExprs returns the expressions node writes to when it is an
// assignment or a range with =, which reuses existing variables where := would
// declare new ones.
func assignedExprs(node ast.Node) []ast.Expr {
	switch typed := node.(type) {
	case *ast.AssignStmt:
		return typed.Lhs
	case *ast.RangeStmt:
		if typed.Tok == token.ASSIGN {
			return []ast.Expr{typed.Key, typed.Value}
		}
	}

	return nil
}

// ownFirstReturn returns the position of the first return in body that ends
// body's own function, or the end of body when it has none. A return in a
// nested function literal ends that literal instead.
func ownFirstReturn(body *ast.BlockStmt) token.Pos {
	first := body.End()

	ast.Inspect(body, func(node ast.Node) bool {
		if _, isLit := node.(*ast.FuncLit); isLit {
			return false
		}

		if ret, isReturn := node.(*ast.ReturnStmt); isReturn && ret.Pos() < first {
			first = ret.Pos()
		}

		return true
	})

	return first
}

// inspectBounded calls visit on each node in body and in the function
// literals nested in it, with bound set to the first return that can end
// the function holding that node, or the enclosing function's bound when
// that comes first.
func inspectBounded(body *ast.BlockStmt, bound token.Pos, visit func(node ast.Node, bound token.Pos)) {
	bound = min(bound, ownFirstReturn(body))

	ast.Inspect(body, func(node ast.Node) bool {
		if nested, isLit := node.(*ast.FuncLit); isLit {
			inspectBounded(nested.Body, bound, visit)

			return false
		}

		visit(node, bound)

		return true
	})
}

// caseOperands returns the expressions a select case evaluates on entering
// the select: the channel and value of a send, or the channel of a receive.
func caseOperands(comm ast.Stmt) []ast.Expr {
	if send, isSend := comm.(*ast.SendStmt); isSend {
		return []ast.Expr{send.Chan, send.Value}
	}

	if recv := commReceive(comm); recv != nil {
		return []ast.Expr{recv.X}
	}

	return nil
}

// commReceive returns the receive expression a select case waits on, or nil
// for a send case or the default case.
func commReceive(comm ast.Stmt) *ast.UnaryExpr {
	var expr ast.Expr

	switch typed := comm.(type) {
	case *ast.ExprStmt:
		expr = typed.X
	case *ast.AssignStmt:
		if len(typed.Rhs) == 1 {
			expr = typed.Rhs[0]
		}
	}

	// The spec allows a parenthesized receive as a select case.
	recv, isUnary := ast.Unparen(expr).(*ast.UnaryExpr)
	if !isUnary || recv.Op != token.ARROW {
		return nil
	}

	return recv
}

// receivedChan returns the channel a receive expression reads from when it
// names the channel by identifier.
func receivedChan(expr *ast.UnaryExpr, info *types.Info) types.Object {
	if expr.Op != token.ARROW {
		return nil
	}

	obj, _ := identObject(ast.Unparen(expr.X), info)

	return obj
}

// rangedChan returns the channel a range statement reads from when it
// names the channel by identifier.
func rangedChan(stmt *ast.RangeStmt, info *types.Info) types.Object {
	obj, _ := identObject(ast.Unparen(stmt.X), info)
	if obj == nil {
		return nil
	}

	if _, isChan := obj.Type().Underlying().(*types.Chan); !isChan {
		return nil
	}

	return obj
}

// sentChan returns the channel node sends on when it is a send statement
// naming the channel by identifier.
func sentChan(node ast.Node, info *types.Info) types.Object {
	send, isSend := node.(*ast.SendStmt)
	if !isSend {
		return nil
	}

	obj, _ := identObject(ast.Unparen(send.Chan), info)

	return obj
}

// closedChan returns the channel node closes when it is a call to the
// builtin close naming the channel by identifier.
func closedChan(node ast.Node, info *types.Info) types.Object {
	call, isCall := node.(*ast.CallExpr)
	if !isCall || len(call.Args) != 1 || !isBuiltinClose(call, info) {
		return nil
	}

	obj, _ := identObject(ast.Unparen(call.Args[0]), info)

	return obj
}
