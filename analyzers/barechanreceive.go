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

// chanOp is a send or receive on a channel named by an identifier. bare
// marks a plain receive outside a select case.
type chanOp struct {
	obj  types.Object
	pos  token.Pos
	bare bool
}

// startedGoroutine is a go statement whose function literal sends on the
// channels in sends.
type startedGoroutine struct {
	sends []types.Object
	end   token.Pos
}

// bareReceiveFacts holds what one function body does with its channels,
// in source order, leaving nested function literals to their own check.
type bareReceiveFacts struct {
	locals     map[types.Object]bool
	fired      map[types.Object]token.Pos
	selectRecv map[*ast.UnaryExpr]bool
	info       *types.Info
	goroutines []startedGoroutine
	receives   []chanOp
	sends      []chanOp
}

// collectBodyFacts walks body without entering nested function literals,
// so a channel declared in an enclosing function is not local here.
func collectBodyFacts(body *ast.BlockStmt, info *types.Info) *bareReceiveFacts {
	facts := &bareReceiveFacts{
		locals:     map[types.Object]bool{},
		fired:      map[types.Object]token.Pos{},
		selectRecv: map[*ast.UnaryExpr]bool{},
		info:       info,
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

// record adds node to bf when it declares, sends on, receives from, or
// starts a goroutine over a channel.
func (bf *bareReceiveFacts) record(node ast.Node) {
	switch typed := node.(type) {
	case *ast.Ident:
		if obj := bf.info.Defs[typed]; obj != nil {
			bf.locals[obj] = true
		}
	case *ast.GoStmt:
		bf.recordGoroutine(typed)
	case *ast.CommClause:
		if recv := commReceive(typed.Comm); recv != nil {
			bf.selectRecv[recv] = true
		}
	case *ast.UnaryExpr:
		if obj := receivedChan(typed, bf.info); obj != nil {
			bf.receives = append(bf.receives, chanOp{obj: obj, pos: typed.Pos(), bare: !bf.selectRecv[typed]})
		}
	case *ast.RangeStmt:
		if obj := rangedChan(typed, bf.info); obj != nil {
			bf.receives = append(bf.receives, chanOp{obj: obj, pos: typed.Pos()})
		}
	case *ast.SendStmt:
		if obj := sentChan(typed, bf.info); obj != nil {
			// A send evaluates its value first, so a receive inside that value
			// happens before the send.
			bf.sends = append(bf.sends, chanOp{obj: obj, pos: typed.End()})
		}
	}
}

// recordGoroutine notes the channels a go statement's function literal sends
// on, and marks as fired each channel it sends on or closes before its first
// return, since a return ahead of that statement can skip it. The go
// statement's end is kept as the launch, because a goroutine only helps a
// receive when it starts before that receive.
func (bf *bareReceiveFacts) recordGoroutine(stmt *ast.GoStmt) {
	lit, isLit := ast.Unparen(stmt.Call.Fun).(*ast.FuncLit)
	if !isLit {
		return
	}

	firstReturn := firstReturnPos(lit.Body)
	started := startedGoroutine{end: stmt.End()}

	ast.Inspect(lit.Body, func(node ast.Node) bool {
		if obj := sentChan(node, bf.info); obj != nil {
			started.sends = append(started.sends, obj)
			bf.markFired(obj, node.Pos(), firstReturn, started.end)
		}

		if obj := closedChan(node, bf.info); obj != nil {
			bf.markFired(obj, node.Pos(), firstReturn, started.end)
		}

		return true
	})

	bf.goroutines = append(bf.goroutines, started)
}

// markFired records obj as fired by a goroutine started at launch when the
// statement at pos comes before the goroutine's first return. The earliest
// launch wins, since a receive only needs one goroutine started before it.
func (bf *bareReceiveFacts) markFired(obj types.Object, pos, firstReturn, launch token.Pos) {
	if pos >= firstReturn {
		return
	}

	if stored, seen := bf.fired[obj]; !seen || launch < stored {
		bf.fired[obj] = launch
	}
}

// firstReturnPos returns the position of the first return statement at any
// depth in body, nested function literals included, or the end of body when
// it has none.
func firstReturnPos(body *ast.BlockStmt) token.Pos {
	first := body.End()

	ast.Inspect(body, func(node ast.Node) bool {
		if ret, isReturn := node.(*ast.ReturnStmt); isReturn && ret.Pos() < first {
			first = ret.Pos()
		}

		return true
	})

	return first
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

	obj, _ := identObject(expr.X, info)

	return obj
}

// rangedChan returns the channel a range statement reads from when it
// names the channel by identifier.
func rangedChan(stmt *ast.RangeStmt, info *types.Info) types.Object {
	obj, _ := identObject(stmt.X, info)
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

	obj, _ := identObject(send.Chan, info)

	return obj
}

// closedChan returns the channel node closes when it is a call to the
// builtin close naming the channel by identifier.
func closedChan(node ast.Node, info *types.Info) types.Object {
	call, isCall := node.(*ast.CallExpr)
	if !isCall || len(call.Args) != 1 || !isBuiltinClose(call, info) {
		return nil
	}

	obj, _ := identObject(call.Args[0], info)

	return obj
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

// waitsUnfired reports whether recv is a bare receive from a local channel
// that no goroutine started before recv fires before returning, and that the
// body has not sent on.
func (bf *bareReceiveFacts) waitsUnfired(recv chanOp) bool {
	if !recv.bare || !bf.locals[recv.obj] {
		return false
	}

	if launch, fired := bf.fired[recv.obj]; fired && launch < recv.pos {
		return false
	}

	return !slices.ContainsFunc(bf.sends, func(send chanOp) bool {
		return send.obj == recv.obj && send.pos < recv.pos
	})
}

// unreadResult returns a local channel that a goroutine started before recv
// sends on and that the body has not received from since, or nil.
func (bf *bareReceiveFacts) unreadResult(recv chanOp) types.Object {
	for _, started := range bf.goroutines {
		if started.end > recv.pos {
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
		if result != recv.obj && bf.locals[result] && !bf.receivedBetween(result, started.end, recv.pos) {
			return result
		}
	}

	return nil
}

// receivedBetween reports whether the body receives from obj, in a select
// case, a range, or a bare receive, after from and before until.
func (bf *bareReceiveFacts) receivedBetween(obj types.Object, from, until token.Pos) bool {
	return slices.ContainsFunc(bf.receives, func(recv chanOp) bool {
		return recv.obj == obj && recv.pos > from && recv.pos < until
	})
}
