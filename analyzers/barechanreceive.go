package analyzers

import (
	"cmp"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"sync"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
	"golang.org/x/tools/go/types/typeutil"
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

// runBareChanReceive builds the costly body facts only for a function or
// literal in a test file that starts a goroutine from a literal, because no
// other body can qualify.
func runBareChanReceive(pass *analysis.Pass) (any, error) {
	if !hasTestFiles(pass) {
		return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
	}

	insp, castOK := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	if !castOK {
		return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
	}

	nodeFilter := []ast.Node{
		(*ast.CallExpr)(nil),
		(*ast.FuncDecl)(nil),
		(*ast.FuncLit)(nil),
	}

	insp.WithStack(nodeFilter, func(node ast.Node, push bool, stack []ast.Node) bool {
		if !push {
			return true
		}

		if _, isCall := node.(*ast.CallExpr); isCall {
			return !unevaluatedCall(node, pass.TypesInfo)
		}

		// A synctest bubble fails the test on deadlock instead of hanging,
		// and nothing nested in a non-test file or a bubble can qualify.
		if !isTestFile(pass, node) || isInsideSynctestClosure(stack, pass.TypesInfo) {
			return false
		}

		// Only a goroutine the body starts from a literal can leave its result
		// unread, and building the facts costs time quadratic in the loops.
		if body := funcBody(node); body != nil && startsLiteralGoroutine(body) {
			reportBareReceives(pass, collectBodyFacts(body, pass.TypesInfo))
		}

		return true
	})

	return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
}

// startsLiteralGoroutine reports whether body holds a go statement that calls a
// function literal. Nested literals are skipped because the inspector visits
// each one as a body of its own.
func startsLiteralGoroutine(body *ast.BlockStmt) bool {
	var found bool

	ast.Inspect(body, func(node ast.Node) bool {
		if found {
			return false
		}

		switch typed := node.(type) {
		case *ast.FuncLit:
			return false
		case *ast.GoStmt:
			_, found = ast.Unparen(typed.Call.Fun).(*ast.FuncLit)
		}

		return !found
	})

	return found
}

// chanOp is a receive, written at pos, from a channel an identifier names. at
// is where it runs, which differs from pos in a select case's communication, a
// for loop's post statement, or a channel range.
type chanOp struct {
	obj types.Object
	// named is the variable the receive names. A captured send can use it
	// even when obj refers to the channel it was copied from.
	named types.Object
	// ranged is the range body whose implicit receive this is, or nil.
	ranged *ast.BlockStmt
	pos    token.Pos
	at     token.Pos
	// seq orders receives sharing one at.
	seq int
	// bare marks a receive that is not a select case's own receive.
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

// heldUntil returns how long the channel variable op reads has to keep its
// value for op to read it: through op, or through the body of a range, which
// receives again before each pass.
func (op chanOp) heldUntil() token.Pos {
	if op.ranged != nil {
		return op.ranged.End()
	}

	return op.at
}

// heldForResult returns how long the channel variable op reads has to keep its
// value for op to read the result of the goroutine launch starts. Go evaluates
// a range expression once and receives before the first pass, so a range
// entered after launch reads that result before its body writes anything.
func (op chanOp) heldForResult(launch *ast.GoStmt) token.Pos {
	if op.ranged != nil && launch.End() <= op.at {
		return op.at
	}

	return op.heldUntil()
}

// chanFire is a send on or close of a channel named by an identifier,
// sitting at pos. A receive that runs after from, on a path through it, finds
// it made.
type chanFire struct {
	obj  types.Object
	pos  token.Pos
	from token.Pos
}

// goroutineFire is a send on or close of named, the channel variable as the
// go statement launch writes it, before any copy resolves to its source.
// viaArg marks a fire that reached named through a parameter, since Go
// evaluates the argument when launch runs and later writes to named miss it.
type goroutineFire struct {
	named  types.Object
	launch *ast.GoStmt
	// held is the address a fire through *p took when a later write can undo it.
	held   pointerHold
	viaArg bool
}

// landsIn reports whether fire reaches its channel within span. A fire through
// an address that a later write can undo counts only when span ends at a wait
// the address holds at, since the test writes nothing while it blocks there,
// but runs on past a pass end and can write the pointer before the fire.
func (fire goroutineFire) landsIn(span fireSpan) bool {
	return fire.held == nil || (span.wait && fire.held.heldAt(span.until))
}

// runPoint is where a receive in a select case or a for loop's post statement
// runs when that differs from where it is written, as the seq-th such receive
// in source order.
type runPoint struct {
	at  token.Pos
	seq int
}

// startedGoroutine is a go statement whose function literal sends on the
// channels in sends. bound marks each one it reached through a parameter,
// since the go statement fixed that channel when it ran.
type startedGoroutine struct {
	stmt  *ast.GoStmt
	bound map[types.Object]bool
	sends []workerSend
}

// workerSend is a channel a started goroutine sends on. held is the address a
// send through *p took when a later write can point p elsewhere, or nil.
type workerSend struct {
	obj  types.Object
	held pointerHold
}

// landsAt reports whether the send reaches obj for a wait at at. One through an
// address that a later write can undo does only while that address holds at
// the wait, since the test writes nothing while it blocks there.
func (send workerSend) landsAt(at token.Pos) bool {
	return send.held == nil || send.held.heldAt(at)
}

// pointerHold is the address a pointer holds when a goroutine starts that
// reads it, either p's declared target or a repoint, while a later write to p
// can still undo it. heldAt reports whether p still holds that address at a
// wait.
type pointerHold interface {
	heldAt(at token.Pos) bool
}

// reassignment is an assignment that gives an existing channel variable a
// new value. start finds the select case holding it, since a case's source
// range ends where its last statement does, and at is where the new value
// takes effect.
type reassignment struct {
	start token.Pos
	at    token.Pos
}

// pathGoal pairs a wait or loop boundary with the events that cover a path
// to it. A loop boundary needs only the source position in until.
type pathGoal struct {
	until  *chanOp
	events []token.Pos
}

// fireSpan is the stretch fireSets and firesBetween search: after from and
// ahead of until, on a path that ran the statement at ran. wait marks an until
// where the test blocks on a receive rather than ending a loop pass.
type fireSpan struct {
	from, until, ran token.Pos
	wait             bool
}

// chanRead is a channel variable and the stretch over which one side reads it.
type chanRead struct {
	obj         types.Object
	from, until token.Pos
}

// selectCase is one case of a select, with the select that holds it.
type selectCase struct {
	stmt *ast.SelectStmt
	comm *ast.CommClause
}

// channelCopy records a variable initialized with a channel or its address.
// limit is the first write to the alias, or token.NoPos if it stays unchanged.
// init is the assignment that gives the source to an alias var declared
// without a value, or nil when the declaration gives it.
type channelCopy struct {
	alias, source types.Object
	init          *ast.AssignStmt
	limit         token.Pos
}

// heldAt reports whether the alias holds its source at the given position. An
// unknown position requires an alias that holds it from its declaration on and
// is never reassigned.
func (found channelCopy) heldAt(at token.Pos) bool {
	return found.started(at) && (!found.limit.IsValid() || (at.IsValid() && at < found.limit))
}

// started reports whether the alias has its source at the given position. A
// var declared without a value holds nil until its init assignment ends, since
// an assignment evaluates its operands, a receive from the alias included,
// before it assigns.
func (found channelCopy) started(at token.Pos) bool {
	return found.init == nil || (at.IsValid() && at >= found.init.End())
}

// keptAt reports whether the alias holds its source at the given position
// when ahead lists the writes to the alias that run first. Any write but the
// init assignment can give the alias another channel. writesIn records a write
// where its statement starts, so the init is matched by its start.
func (found channelCopy) keptAt(at token.Pos, ahead []token.Pos) bool {
	return found.started(at) && !slices.ContainsFunc(ahead, func(writtenAt token.Pos) bool {
		return found.init == nil || writtenAt != found.init.Pos()
	})
}

// localAliases holds the channel variables body declares from other channel
// variables in scope: copies, snapshots of reassigned sources in saves, and in
// pointers each pointer declared as &x or as a copy of one, mapped to x up to
// its first write. repoints holds the later assignments that point a pointer
// at another such variable.
type localAliases struct {
	copies   map[types.Object]channelCopy
	saves    map[types.Object]types.Object
	pointers map[types.Object]channelCopy
	repoints map[types.Object][]repoint
	// initSaves holds the copies an init assignment takes of a source written
	// later. Go copies the channel reference when it assigns, so such an alias
	// keeps that channel until its own next write.
	initSaves map[types.Object]channelCopy
	// assigns holds, per alias, the plain assignments that give it the channel
	// a variable from outside the scope holds.
	assigns map[types.Object][]outsideAssign
}

// outsideAssign is a plain assignment, stmt, that gives alias, a variable the
// scope declares, the channel source holds, a variable from outside that
// scope. list is the block or case clause holding stmt directly.
type outsideAssign struct {
	alias, source types.Object
	stmt          *ast.AssignStmt
	list          ast.Node
}

// runsFirst reports whether every path to usedAt runs the assignment: it
// comes first in a statement list holding usedAt. Go runs a deferred literal
// as its holder returns, so one first in a list holding the holder's closing
// brace counts too, unless a return in the holder's own body comes ahead of it.
func (assign outsideAssign) runsFirst(usedAt token.Pos, deferred *deferredCall) bool {
	if assign.precedes(usedAt) {
		return true
	}

	if deferred == nil || !assign.precedes(deferred.runAt-1) {
		return false
	}

	holder, isBlock := assign.list.(*ast.BlockStmt)

	return !isBlock || holder.End() != deferred.runAt || ownFirstReturn(holder) >= assign.stmt.End()
}

// precedes reports whether the assignment sits in a statement list holding
// point and ends before it.
func (assign outsideAssign) precedes(point token.Pos) bool {
	return assign.list != nil && spans(assign.list, point) && assign.stmt.End() <= point
}

// repoint is a plain assignment, stmt, that points pointer, a pointer variable
// the scope declares, at target, a channel variable the scope declares. list
// is the block or case clause holding stmt directly. limit is the first point
// after stmt where a later write to pointer can take effect, or token.NoPos.
type repoint struct {
	pointer, target types.Object
	stmt            *ast.AssignStmt
	list            ast.Node
	limit           token.Pos
	// lasting is set when no other write to pointer can run after stmt on any pass.
	lasting bool
}

// heldAt reports whether pointer points at target at the given position. Like
// outsideAssign.precedes, it needs stmt to sit in a statement list holding at,
// so every path to at runs it, and no later write to pointer can come first.
func (point repoint) heldAt(at token.Pos) bool {
	return point.list != nil && spans(point.list, at) && point.stmt.End() <= at && (!point.limit.IsValid() || at < point.limit)
}

// heldSource returns the source a copy in found holds at position at when ahead, the
// writes to that copy that run first, holds nothing but the copy's init
// assignment. Otherwise it returns alias.
func (found localAliases) heldSource(alias types.Object, at token.Pos, ahead []token.Pos) types.Object {
	pair, isCopy := found.copies[alias]
	if !isCopy || !pair.keptAt(at, ahead) {
		return alias
	}

	return pair.source
}

// savedSource returns the variable whose value the save alias names took,
// following a copy the save took, when aheadOf finds no write to either
// running before the save took it. A later write to the source leaves the save
// alone, since Go copies the channel reference. Otherwise savedSource returns
// nil. usedAt is the send or close that uses the save.
func (found localAliases) savedSource(alias types.Object, usedAt token.Pos, aheadOf func(types.Object, token.Pos) []token.Pos) types.Object {
	source, taken := found.saveTaken(alias, usedAt, aheadOf)
	if source == nil || len(aheadOf(source, taken)) > 0 {
		return nil
	}

	held := found.heldSource(source, taken, nil)
	if len(aheadOf(held, taken)) > 0 {
		return nil
	}

	return held
}

// saveTaken returns the source the save alias names and where it took the
// source's value. Nothing writes a declaration save, so it took the value at
// its declaration. An init save took it at its init assignment, and counts
// only while that assignment is the one write to alias running before usedAt.
// Otherwise saveTaken returns nil.
func (found localAliases) saveTaken(alias types.Object, usedAt token.Pos, aheadOf func(types.Object, token.Pos) []token.Pos) (types.Object, token.Pos) {
	if source, isSave := found.saves[alias]; isSave {
		return source, alias.Pos()
	}

	pair, isInitSave := found.initSaves[alias]
	if !isInitSave || !pair.keptAt(usedAt, aheadOf(alias, usedAt)) {
		return nil, token.NoPos
	}

	return pair.source, pair.init.Pos()
}

// capturedAssign returns the variable from outside the scope whose channel a
// recorded assignment gave alias, when aheadOf, which finds the writes to
// alias that run before usedAt, holds that assignment and nothing after it,
// and runsFirst shows every path to usedAt runs it. deferred is the deferred
// literal that decides when usedAt runs, or nil. Otherwise capturedAssign
// returns nil.
func (found localAliases) capturedAssign(alias types.Object, usedAt token.Pos, deferred *deferredCall, aheadOf func(types.Object, token.Pos) []token.Pos) types.Object {
	ahead := aheadOf(alias, usedAt)

	for _, assign := range found.assigns[alias] {
		if !assign.runsFirst(usedAt, deferred) {
			continue
		}

		// writesIn records a write where its statement starts.
		taken := assign.stmt.Pos()
		if slices.Contains(ahead, taken) && !slices.ContainsFunc(ahead, func(writtenAt token.Pos) bool { return writtenAt > taken }) {
			return assign.source
		}
	}

	return nil
}

// aliasScan gathers what localCopies needs in one walk of body. A write it
// cannot place, inside a function literal or through an address it cannot
// follow, marks its variable untracked. limits holds where each placeable
// write first takes effect. A pointer declared as &x and only dereferenced
// keeps x tracked, so its writes in pointerWrites count as writes to x.
type aliasScan struct {
	info          *types.Info
	scope         ast.Node
	written       map[types.Object]bool
	untracked     map[types.Object]bool
	limits        map[types.Object]token.Pos
	pointees      map[types.Object]types.Object
	pointerWrites map[types.Object][]token.Pos
	escaped       map[types.Object]bool
	pointerAddrs  map[*ast.UnaryExpr]bool
	derefs        map[*ast.Ident]bool
	assignedNames map[*ast.Ident]bool
	stmtLists     map[ast.Stmt]ast.Node
	zeroDecls     map[types.Object]ast.Node
	writeAts      map[types.Object][]token.Pos
	loops         []aliasLoop
	pairs         []channelCopy
	pointerPairs  []channelCopy
	assigns       []outsideAssign
	repoints      []repoint
	literalEnd    token.Pos
	backwardGoto  bool
	hasGoto       bool
}

// aliasLoop starts where an iteration can revisit code with a changed alias.
type aliasLoop struct {
	body  *ast.BlockStmt
	start token.Pos
}

// holds reports whether a pass of loop can reach pos, which covers a for
// loop's condition and post statement as well as its body.
func (loop aliasLoop) holds(pos token.Pos) bool {
	return loop.start <= pos && pos < loop.body.End()
}

// localCopies finds the channel aliases body declares from channels declared
// in scope. A copy written only directly in body still holds its source until
// that write, so code ahead of it reads the source. A save needs an alias
// nothing writes.
func localCopies(scope ast.Node, body *ast.BlockStmt, info *types.Info) localAliases {
	scan := &aliasScan{
		info:          info,
		scope:         scope,
		written:       map[types.Object]bool{},
		untracked:     map[types.Object]bool{},
		limits:        map[types.Object]token.Pos{},
		writeAts:      map[types.Object][]token.Pos{},
		pointees:      map[types.Object]types.Object{},
		pointerWrites: map[types.Object][]token.Pos{},
		escaped:       map[types.Object]bool{},
		pointerAddrs:  map[*ast.UnaryExpr]bool{},
		derefs:        map[*ast.Ident]bool{},
		assignedNames: map[*ast.Ident]bool{},
		stmtLists:     map[ast.Stmt]ast.Node{},
		zeroDecls:     map[types.Object]ast.Node{},
	}

	ast.Inspect(body, scan.visit)

	return scan.aliases()
}

// visit notes the writes, loops, alias declarations, and pointer uses at
// node. ast.Inspect visits a loop before its contents, so loops holds every
// loop around a write. It skips unevaluated calls, as collectBodyFacts does,
// so a write inside unsafe.Sizeof(func() int { ... }()) never counts.
func (scan *aliasScan) visit(node ast.Node) bool {
	if unevaluatedCall(node, scan.info) {
		return false
	}

	switch typed := node.(type) {
	case *ast.FuncLit:
		scan.literalEnd = max(scan.literalEnd, typed.End())
	case *ast.BlockStmt, *ast.CaseClause, *ast.CommClause:
		scan.noteList(typed)
	case *ast.BranchStmt:
		if typed.Tok == token.GOTO && typed.Pos() >= scan.literalEnd {
			scan.hasGoto = true
			scan.backwardGoto = scan.backwardGoto || scan.info.Uses[typed.Label].Pos() < typed.Pos()
		}
	case *ast.ForStmt:
		scan.loops = append(scan.loops, aliasLoop{body: typed.Body, start: forPassStart(typed)})
	case *ast.RangeStmt:
		if !rangesOnceAtMost(typed, scan.info) {
			scan.loops = append(scan.loops, aliasLoop{body: typed.Body, start: typed.Body.Pos()})
		}
	case *ast.UnaryExpr:
		if typed.Op == token.AND && !scan.pointerAddrs[typed] {
			scan.markWritten(typed.X, token.NoPos)
		}
	case *ast.StarExpr:
		if ident, isIdent := ast.Unparen(typed.X).(*ast.Ident); isIdent {
			scan.derefs[ident] = true
		}
	case *ast.Ident:
		scan.noteEscape(typed)
	}

	scan.recordWrites(node)
	scan.recordOutsideAssigns(node)
	scan.recordRepoints(node)

	targets, values := assignedValues(node)
	if len(targets) != len(values) {
		return true
	}

	for index, target := range targets {
		scan.recordAlias(target, values[index])
	}

	return true
}

// noteEscape marks the pointer ident names as escaped unless ident
// dereferences it or is an assignment's target. ast.Inspect visits a *p before
// its p, and an assignment before its targets, so derefs and assignedNames
// already hold them. Writing p itself changes where p points, which aliases
// learns from written.
func (scan *aliasScan) noteEscape(ident *ast.Ident) {
	if scan.derefs[ident] || scan.assignedNames[ident] {
		return
	}

	if pointer := pointerVar(ident, scan.info); pointer != nil {
		scan.escaped[pointer] = true
	}
}

// recordWrites marks each variable node assigns as written, after starting
// the copies node gives their init assignment.
func (scan *aliasScan) recordWrites(node ast.Node) {
	inits := scan.recordInits(node)

	for _, target := range assignedExprs(node) {
		if name, isName := ast.Unparen(target).(*ast.Ident); isName {
			scan.assignedNames[name] = true
		}

		// An init assignment starts its copy, so the copy's limit is the next write.
		if alias := scan.info.Uses[identOf(ast.Unparen(target))]; inits[alias] {
			scan.written[alias] = true

			continue
		}

		scan.markWritten(target, scan.writeEffect(node))
	}
}

// noteList records the block or case clause holding each statement node holds
// directly, and the one holding each declaration of a variable var declares
// without a value.
func (scan *aliasScan) noteList(node ast.Node) {
	for _, stmt := range stmtList(node) {
		scan.stmtLists[stmt] = node

		for _, obj := range zeroVars(stmt, scan.info) {
			scan.zeroDecls[obj] = node
		}
	}
}

// recordInits records and returns the aliases node starts with an init
// assignment: the first write of an in-scope channel variable to a var
// declared without a value, from that declaration's statement list, so later
// code in the list sees the copy hold its source. aliases drops these copies
// when the scan finds a goto, which could skip the assignment.
func (scan *aliasScan) recordInits(node ast.Node) map[types.Object]bool {
	assign := scan.placedAssign(node)
	if assign == nil {
		return nil
	}

	inits := make(map[types.Object]bool, len(assign.Lhs))

	for index, target := range assign.Lhs {
		alias := scan.info.Uses[identOf(ast.Unparen(target))]
		source := scan.bodyChannel(assign.Rhs[index])

		decl := scan.zeroDecls[alias]
		if decl == nil || source == nil || scan.written[alias] || decl != scan.stmtLists[assign] {
			continue
		}

		inits[alias] = true
		scan.pairs = append(scan.pairs, channelCopy{alias: alias, source: source, init: assign})
	}

	return inits
}

// placedAssign returns node when it is a plain assignment giving each target
// one value, or nil. One inside a function literal runs at a time the scan
// cannot place, so it is left out too.
func (scan *aliasScan) placedAssign(node ast.Node) *ast.AssignStmt {
	assign, isAssign := node.(*ast.AssignStmt)
	if !isAssign || assign.Tok != token.ASSIGN || len(assign.Lhs) != len(assign.Rhs) || !scan.writeEffect(assign).IsValid() {
		return nil
	}

	return assign
}

// recordOutsideAssigns records each plain assignment at node that gives a
// variable declared in scope the channel a variable from outside scope holds.
func (scan *aliasScan) recordOutsideAssigns(node ast.Node) {
	assign := scan.placedAssign(node)
	if assign == nil {
		return
	}

	for index, target := range assign.Lhs {
		ident, isIdent := ast.Unparen(target).(*ast.Ident)
		if !isIdent {
			continue
		}

		alias, isVar := scan.info.Uses[ident].(*types.Var)
		source := chanVar(assign.Rhs[index], scan.info)

		if !isVar || !spans(scan.scope, alias.Pos()) || source == nil || spans(scan.scope, source.Pos()) {
			continue
		}

		scan.assigns = append(scan.assigns, outsideAssign{alias: alias, source: source, stmt: assign, list: scan.stmtLists[assign]})
	}
}

// recordRepoints records each plain assignment at node that points a pointer
// variable declared in scope at a channel variable declared in scope. Its
// address waits in pointerAddrs for aliases to learn whether anything writes
// through the pointer.
func (scan *aliasScan) recordRepoints(node ast.Node) {
	assign := scan.placedAssign(node)
	if assign == nil {
		return
	}

	for index, target := range assign.Lhs {
		pointer := pointerVar(target, scan.info)
		addr, pointee := scan.addressedChannel(assign.Rhs[index])

		if pointer == nil || !spans(scan.scope, pointer.Pos()) || pointee == nil {
			continue
		}

		scan.pointerAddrs[addr] = true
		scan.repoints = append(scan.repoints, repoint{pointer: pointer, target: pointee, stmt: assign, list: scan.stmtLists[assign]})
	}
}

// addressedChannel returns the address expression expr is and the channel
// variable declared in scope whose address it takes, or nil for that variable.
func (scan *aliasScan) addressedChannel(expr ast.Expr) (*ast.UnaryExpr, types.Object) {
	addr, isUnary := ast.Unparen(expr).(*ast.UnaryExpr)
	if !isUnary || addr.Op != token.AND {
		return nil, nil
	}

	return addr, scan.bodyChannel(addr.X)
}

// writeEffect returns where a write at node takes effect, or token.NoPos
// inside a function literal, which runs at a time the scan cannot place. A
// receive in an assignment's values still reads the old value, and a range
// with = assigns before each pass.
func (scan *aliasScan) writeEffect(node ast.Node) token.Pos {
	if node.Pos() < scan.literalEnd {
		return token.NoPos
	}

	if stmt, isRange := node.(*ast.RangeStmt); isRange {
		return stmt.Body.Pos()
	}

	return node.End()
}

// markWritten notes a write to the variable expr names, taking effect at
// effect. A := records each variable it declares in Defs, so only a write to
// an existing variable shows up in Uses.
func (scan *aliasScan) markWritten(expr ast.Expr, effect token.Pos) {
	if star, isStar := ast.Unparen(expr).(*ast.StarExpr); isStar {
		scan.markPointerWrite(star, effect)

		return
	}

	ident, isIdent := ast.Unparen(expr).(*ast.Ident)
	if !isIdent || scan.info.Uses[ident] == nil {
		return
	}

	scan.noteWrite(scan.info.Uses[ident], effect)
}

// markPointerWrite holds a write through a pointer until aliases knows which
// variables the pointer reaches and whether every write through it shows up
// in body.
func (scan *aliasScan) markPointerWrite(star *ast.StarExpr, effect token.Pos) {
	ident, isIdent := ast.Unparen(star.X).(*ast.Ident)
	if !isIdent {
		return
	}

	if pointer := scan.info.Uses[ident]; pointer != nil {
		scan.pointerWrites[pointer] = append(scan.pointerWrites[pointer], effect)
	}
}

// noteWrite records a write to obj taking effect at effect, or marks obj
// untracked when effect is token.NoPos. writeAts keeps the effect as it is,
// since repointLimit places a write against its loops apart from loopStart.
func (scan *aliasScan) noteWrite(obj types.Object, effect token.Pos) {
	scan.written[obj] = true

	if !effect.IsValid() {
		scan.untracked[obj] = true

		return
	}

	scan.writeAts[obj] = append(scan.writeAts[obj], effect)

	limit := scan.loopStart(obj, effect)
	if first, seen := scan.limits[obj]; !seen || limit < first {
		scan.limits[obj] = limit
	}
}

// loopStart moves a write back to the first point a later pass can revisit
// with the changed value. A declaration inside the body runs anew each pass.
func (scan *aliasScan) loopStart(obj types.Object, effect token.Pos) token.Pos {
	for _, loop := range scan.loops {
		if loop.start <= effect && effect < loop.body.End() && !spans(loop.body, obj.Pos()) {
			return loop.start
		}
	}

	return effect
}

// recordAlias notes a variable target declares, by its value: a copy when it
// names a channel variable in scope, a pointer when it is that variable's
// address, and a pointer copy when it names any pointer variable. aliases
// learns which pointer copies reach a channel, so a copy of a copy can wait for
// its source to be placed.
func (scan *aliasScan) recordAlias(target, value ast.Expr) {
	targetIdent, isTargetIdent := ast.Unparen(target).(*ast.Ident)
	if !isTargetIdent || scan.info.Defs[targetIdent] == nil {
		return
	}

	alias := scan.info.Defs[targetIdent]

	if source := scan.bodyChannel(value); source != nil {
		scan.pairs = append(scan.pairs, channelCopy{alias: alias, source: source})
	}

	if addr, isUnary := ast.Unparen(value).(*ast.UnaryExpr); isUnary && addr.Op == token.AND {
		scan.pointees[alias] = scan.bodyChannel(addr.X)
		scan.pointerAddrs[addr] = scan.pointees[alias] != nil
	}

	if source := pointerVar(value, scan.info); source != nil {
		scan.pointerPairs = append(scan.pointerPairs, channelCopy{alias: alias, source: source})
	}
}

// placePointerWrites counts the writes through pointer as writes to pointee
// when pointer is only dereferenced and never changes, since body then shows
// every write it makes. A pointer that changes and that nothing writes
// through only reads pointee, so it leaves pointee alone. Otherwise the scan
// cannot place every write that reaches pointee.
func (scan *aliasScan) placePointerWrites(pointer, pointee types.Object) {
	switch {
	case scan.escaped[pointer]:
		scan.untracked[pointee] = true
	case !scan.written[pointer]:
		for _, effect := range scan.pointerWrites[pointer] {
			scan.noteWrite(pointee, effect)
		}
	case len(scan.pointerWrites[pointer]) > 0:
		scan.untracked[pointee] = true
	}
}

// bodyChannel returns the channel variable declared in scope that expr names,
// or nil. A variable from outside scope can hold a channel body never sees
// made, so it stays apart. A go statement's literal takes its parameters into
// scope, since reached maps each one to the channel the statement passes.
func (scan *aliasScan) bodyChannel(expr ast.Expr) types.Object {
	source := chanVar(expr, scan.info)
	if source == nil || !spans(scan.scope, source.Pos()) {
		return nil
	}

	return source
}

// aliases sorts the declared pairs. A copy keeps its source only while that
// source never changes, and a copy of a copy reaches the first source. A
// pointer keeps its target up to its own first write, and so does a copy of a
// pointer that never changes.
func (scan *aliasScan) aliases() localAliases {
	found := localAliases{
		copies:    map[types.Object]channelCopy{},
		saves:     map[types.Object]types.Object{},
		pointers:  map[types.Object]channelCopy{},
		repoints:  map[types.Object][]repoint{},
		initSaves: map[types.Object]channelCopy{},
		assigns:   map[types.Object][]outsideAssign{},
	}

	for pointer, pointee := range scan.pointees {
		if pointee != nil {
			scan.placePointerWrites(pointer, pointee)
		}
	}

	for _, point := range scan.repoints {
		scan.placePointerWrites(point.pointer, point.target)
	}

	for _, pair := range scan.pairs {
		switch {
		case scan.untracked[pair.alias] || scan.untracked[pair.source]:
			continue
		case scan.backwardGoto && scan.written[pair.alias], pair.init != nil && scan.hasGoto:
			// A backward jump can reach an earlier receive after the write, and a
			// forward one can skip an init assignment.
			continue
		case !scan.written[pair.source]:
			first := cmp.Or(found.copies[pair.source].source, pair.source)
			found.copies[pair.alias] = channelCopy{alias: pair.alias, source: first, limit: scan.limits[pair.alias], init: pair.init}
		case pair.init != nil:
			// The source changes later, but the alias took its channel at the init
			// assignment and keeps it until the alias's own next write.
			found.initSaves[pair.alias] = channelCopy{alias: pair.alias, source: pair.source, limit: scan.limits[pair.alias], init: pair.init}
		case !scan.written[pair.alias]:
			found.saves[pair.alias] = pair.source
		}
	}

	for pointer, pointee := range scan.pointees {
		if pointee == nil || scan.untracked[pointer] || (scan.backwardGoto && scan.written[pointer]) {
			continue
		}

		found.pointers[pointer] = channelCopy{alias: pointer, source: pointee, limit: scan.limits[pointer]}
	}

	scan.placePointerCopies(found.pointers)
	scan.placeOutsideAssigns(found.assigns)
	scan.placeRepoints(found.repoints)

	return found
}

// placeRepoints keeps the repoints of each pointer every write to which the
// scan can place, each limited by the pointer's next write. A goto can skip a
// repoint, as it can an init assignment, so a scan that finds one keeps none.
func (scan *aliasScan) placeRepoints(repoints map[types.Object][]repoint) {
	if scan.hasGoto {
		return
	}

	for _, point := range scan.repoints {
		if scan.untracked[point.pointer] {
			continue
		}

		point.limit = scan.repointLimit(point)
		point.lasting = scan.lastsAfter(point)
		repoints[point.pointer] = append(repoints[point.pointer], point)
	}
}

// lastsAfter reports whether no write to point's pointer but point's own can
// run after point's assignment. A write ahead of the assignment runs after it
// on a later pass of a loop holding both, though the assignment runs again
// before code after it in its list.
func (scan *aliasScan) lastsAfter(point repoint) bool {
	end := point.stmt.End()

	return !slices.ContainsFunc(scan.writeAts[point.pointer], func(effect token.Pos) bool {
		return effect > end || (effect < end && scan.shareLoop(effect, point.stmt.Pos()))
	})
}

// shareLoop reports whether one loop in scan.loops holds both positions.
// Across passes of that loop, source order does not decide which of the two
// runs first. The scan skips ranges over integer constants of one or less
// because they have no second pass.
func (scan *aliasScan) shareLoop(first, second token.Pos) bool {
	return slices.ContainsFunc(scan.loops, func(loop aliasLoop) bool {
		return loop.holds(first) && loop.holds(second)
	})
}

// repointLimit returns the first point after point's assignment where a later
// write to its pointer can take effect, or token.NoPos. A write ending by the
// assignment cannot run before a later point in its list without the
// assignment running again.
func (scan *aliasScan) repointLimit(point repoint) token.Pos {
	var limit token.Pos

	for _, effect := range scan.writeAts[point.pointer] {
		if effect <= point.stmt.End() {
			continue
		}

		if reached := scan.passStartOutside(effect, point.stmt); !limit.IsValid() || reached < limit {
			limit = reached
		}
	}

	return limit
}

// passStartOutside returns the start of the outermost loop holding effect but
// not stmt, or effect when none does. A later pass of that loop can run the
// write before a use after stmt, which loopStart misses because it ignores
// stmt. loops lists outer loops first.
func (scan *aliasScan) passStartOutside(effect token.Pos, stmt ast.Stmt) token.Pos {
	for _, loop := range scan.loops {
		if loop.holds(effect) && !loop.holds(stmt.Pos()) {
			return loop.start
		}
	}

	return effect
}

// placeOutsideAssigns keeps the outside assignments to an alias every write
// to which the scan can place. A goto can skip an assignment, as it can an
// init assignment, so a scan that finds one keeps none.
func (scan *aliasScan) placeOutsideAssigns(assigns map[types.Object][]outsideAssign) {
	if scan.hasGoto {
		return
	}

	for _, assign := range scan.assigns {
		if !scan.untracked[assign.alias] {
			assigns[assign.alias] = append(assigns[assign.alias], assign)
		}
	}
}

// placePointerCopies maps each copy of a tracked pointer to that pointer's
// target, since Go copies the address. A copy of a pointer that changes, or
// one this scan cannot follow, stays unmapped. Go declares a pointer before
// its copies and pointerPairs keeps declaration order, so a copy of a copy
// finds its source already placed.
func (scan *aliasScan) placePointerCopies(pointers map[types.Object]channelCopy) {
	for _, pair := range scan.pointerPairs {
		source, isPointer := pointers[pair.source]
		if !isPointer || scan.written[pair.source] || scan.untracked[pair.alias] || (scan.backwardGoto && scan.written[pair.alias]) {
			continue
		}

		pointers[pair.alias] = channelCopy{alias: pair.alias, source: source.source, limit: scan.limits[pair.alias]}
	}
}

// bareReceiveFacts holds what one function body does with its channels,
// in source order, leaving nested function literals to their own check.
type bareReceiveFacts struct {
	locals        map[types.Object]bool
	copies        map[types.Object]channelCopy
	saves         map[types.Object]types.Object
	pointers      map[types.Object]channelCopy
	repoints      map[types.Object][]repoint
	initSaves     map[types.Object]channelCopy
	fired         []goroutineFire
	selectRecv    map[*ast.UnaryExpr]bool
	runsAt        map[*ast.UnaryExpr]runPoint
	caseSends     map[*ast.SendStmt]*ast.CommClause
	deferred      map[*ast.CallExpr]bool
	labeledBodies map[types.Object]*ast.BlockStmt
	reassigned    map[types.Object][]reassignment
	made          map[types.Object][]reassignment
	posts         map[*ast.BlockStmt]ast.Stmt
	conds         map[*ast.BlockStmt]ast.Expr
	passStarts    map[*ast.BlockStmt]token.Pos
	mayNotRun     map[*ast.BlockStmt]bool
	noLaterPass   map[*ast.BlockStmt]bool
	endless       map[*ast.BlockStmt]bool
	// operands holds the channel expression each explicit receive is written
	// with, by the receive's position. A diagnostic names it, since a
	// receive's obj can be a copy's source that another declaration hides
	// where the receive sits.
	operands   map[token.Pos]ast.Expr
	info       *types.Info
	goroutines []startedGoroutine
	selects    []*ast.SelectStmt
	loopBodies []*ast.BlockStmt
	breakables []*ast.BlockStmt
	continues  []*ast.BranchStmt
	breaks     []*ast.BranchStmt
	branches   []*ast.BranchStmt
	receives   []chanOp
	bodyFires  []chanFire
}

// collectBodyFacts walks body without entering nested function literals or
// unevaluated calls such as unsafe.Sizeof(<-done), whose operands never run,
// so a channel declared in an enclosing function is not local here.
func collectBodyFacts(body *ast.BlockStmt, info *types.Info) *bareReceiveFacts {
	aliases := localCopies(body, body, info)

	facts := &bareReceiveFacts{
		locals:        map[types.Object]bool{},
		copies:        aliases.copies,
		saves:         aliases.saves,
		pointers:      aliases.pointers,
		repoints:      aliases.repoints,
		initSaves:     aliases.initSaves,
		selectRecv:    map[*ast.UnaryExpr]bool{},
		runsAt:        map[*ast.UnaryExpr]runPoint{},
		caseSends:     map[*ast.SendStmt]*ast.CommClause{},
		deferred:      map[*ast.CallExpr]bool{},
		labeledBodies: map[types.Object]*ast.BlockStmt{},
		reassigned:    map[types.Object][]reassignment{},
		made:          map[types.Object][]reassignment{},
		posts:         map[*ast.BlockStmt]ast.Stmt{},
		conds:         map[*ast.BlockStmt]ast.Expr{},
		passStarts:    map[*ast.BlockStmt]token.Pos{},
		mayNotRun:     map[*ast.BlockStmt]bool{},
		noLaterPass:   map[*ast.BlockStmt]bool{},
		endless:       map[*ast.BlockStmt]bool{},
		info:          info,
		operands:      map[token.Pos]ast.Expr{},
	}

	ast.Inspect(body, func(node ast.Node) bool {
		if _, isLit := node.(*ast.FuncLit); isLit {
			return false
		}

		if unevaluatedCall(node, info) {
			return false
		}

		facts.record(node)

		return true
	})

	return facts
}

// original returns the source of a copy that still holds its initial channel
// at the given position. Otherwise it returns obj.
func (bf *bareReceiveFacts) original(obj types.Object, at token.Pos) types.Object {
	found, isCopy := bf.copies[obj]
	if !isCopy || !found.heldAt(at) {
		return obj
	}

	return found.source
}

// record adds node to bf when it declares, assigns, sends on, closes,
// receives from, or starts a goroutine over a channel, or when it is a
// statement a break can end, a continue or break, or a labeled statement a
// branch can cut short.
func (bf *bareReceiveFacts) record(node ast.Node) {
	if body := breakableBody(node); body != nil {
		bf.breakables = append(bf.breakables, body)
	}

	switch typed := node.(type) {
	case *ast.Ident, *ast.CaseClause:
		bf.recordLocal(typed)
	case *ast.GoStmt:
		bf.recordGoroutine(typed)
	case *ast.SelectStmt:
		bf.recordSelect(typed)
	case *ast.UnaryExpr:
		bf.recordReceive(typed)
	case *ast.LabeledStmt:
		if body := breakableBody(typed.Stmt); body != nil {
			bf.labeledBodies[bf.info.Defs[typed.Label]] = body
		}
	case *ast.BranchStmt:
		bf.recordBranch(typed)
	case *ast.AssignStmt:
		bf.recordReassignment(typed, bf.effectAt(typed))
		bf.recordMakes(typed)
	case *ast.ValueSpec:
		bf.recordMakes(typed)
	case *ast.ForStmt:
		bf.recordFor(typed)
	case *ast.RangeStmt:
		bf.recordRange(typed)
	case *ast.SendStmt:
		if obj := bf.original(cmp.Or(sentChan(typed, bf.info), bf.pointedVar(typed.Chan, typed.Pos())), typed.Pos()); obj != nil {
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

		if obj := bf.original(bf.closedVar(typed, typed.Pos()), typed.Pos()); obj != nil {
			bf.bodyFires = append(bf.bodyFires, chanFire{obj: obj, pos: typed.Pos(), from: bf.effectAt(typed)})
		}
	}
}

// recordLocal notes a variable node declares. A type switch declares its
// variable once per case clause in Implicits, with no Defs entry, so each
// clause adds its own.
func (bf *bareReceiveFacts) recordLocal(node ast.Node) {
	var obj types.Object

	switch typed := node.(type) {
	case *ast.Ident:
		obj = bf.info.Defs[typed]
	case *ast.CaseClause:
		obj = bf.info.Implicits[typed]
	}

	if obj != nil {
		bf.locals[obj] = true
	}
}

// recordBranch notes every branch, and also lists each continue and break on
// its own, since those are the branches that can cut a loop's pass short.
func (bf *bareReceiveFacts) recordBranch(branch *ast.BranchStmt) {
	bf.branches = append(bf.branches, branch)

	if branch.Tok == token.CONTINUE {
		bf.continues = append(bf.continues, branch)
	}

	if branch.Tok == token.BREAK {
		bf.breaks = append(bf.breaks, branch)
	}
}

// recordFor notes the loop's body, its condition or that it has none, where a
// later pass starts, and whether the loop can end before its first pass, and
// moves each receive in its post statement to after the body.
func (bf *bareReceiveFacts) recordFor(stmt *ast.ForStmt) {
	bf.loopBodies = append(bf.loopBodies, stmt.Body)
	bf.mayNotRun[stmt.Body] = !firstCheckHolds(stmt, bf.info)

	// With no condition to fail, a continue only starts the loop over, so the
	// loop ends through a break or by leaving the function.
	bf.endless[stmt.Body] = stmt.Cond == nil

	if stmt.Cond != nil {
		bf.conds[stmt.Body] = stmt.Cond
	}

	bf.passStarts[stmt.Body] = forPassStart(stmt)

	// Go runs the post statement after each pass, so a receive written there
	// runs after the body it precedes in the source.
	if stmt.Post != nil {
		bf.posts[stmt.Body] = stmt.Post
		bf.moveReceives(stmt.Post, stmt.Body.End(), 0)
	}
}

// recordRange notes the loop's body, whether it can run a second pass, and
// the assignment a range with = makes before each pass.
func (bf *bareReceiveFacts) recordRange(stmt *ast.RangeStmt) {
	bf.loopBodies = append(bf.loopBodies, stmt.Body)
	bf.noLaterPass[stmt.Body] = rangesOnceAtMost(stmt, bf.info)
	bf.recordReassignment(stmt, stmt.Body.Pos())

	// Go receives from a ranged channel before each pass, while any other
	// range expression runs once, so only a channel starts each pass at for.
	// Go evaluates the range expression once at loop entry, so a range over *p
	// reads the channel p points at there, as an explicit receive through p does.
	named := cmp.Or(rangedChan(stmt, bf.info), bf.pointedVar(stmt.X, stmt.Pos()))
	if obj := bf.original(named, stmt.Pos()); obj != nil {
		bf.receives = append(bf.receives, chanOp{obj: obj, named: named, ranged: stmt.Body, pos: stmt.Pos(), at: stmt.X.Pos()})
		bf.passStarts[stmt.Body] = stmt.For
	}
}

// sendFire returns where a send on obj sits and counts as made. A send
// evaluates its value first, so a receive inside that value comes before it.
// A select case send sits at its case's colon, so the path check sees it only
// on that case.
func (bf *bareReceiveFacts) sendFire(obj types.Object, send *ast.SendStmt) chanFire {
	if clause, isCase := bf.caseSends[send]; isCase {
		return chanFire{obj: obj, pos: clause.Colon, from: clause.Colon}
	}

	return chanFire{obj: obj, pos: send.Pos(), from: bf.effectAt(send)}
}

// effectAt returns where a send, close, or assignment at node takes effect:
// after the body for one in a for loop's post statement, since Go runs that
// statement after each pass, or else right after node.
func (bf *bareReceiveFacts) effectAt(node ast.Node) token.Pos {
	// At most one post statement can hold node, so map order does not matter.
	for body, post := range bf.posts {
		if spans(post, node.Pos()) {
			return body.End()
		}
	}

	return node.End()
}

// recordReassignment notes at as where node, an assignment or a range with =,
// gives an existing variable a new value.
func (bf *bareReceiveFacts) recordReassignment(node ast.Node, at token.Pos) {
	for _, target := range assignedExprs(node) {
		if obj := bf.writtenVar(target); obj != nil {
			bf.reassigned[obj] = append(bf.reassigned[obj], reassignment{start: node.Pos(), at: at})
		}
	}
}

// writtenVar returns the existing variable target names, or the one a tracked
// pointer still points at when target writes through it, or nil. A := records
// each variable it declares in Defs, so only a write to an existing one shows
// up in Uses.
func (bf *bareReceiveFacts) writtenVar(target ast.Expr) types.Object {
	switch typed := ast.Unparen(target).(type) {
	case *ast.Ident:
		return bf.info.Uses[typed]
	case *ast.StarExpr:
		if ident, isIdent := ast.Unparen(typed.X).(*ast.Ident); isIdent {
			return bf.pointee(bf.info.Uses[ident], typed.Pos())
		}
	}

	return nil
}

// pointee returns the variable pointer points to at the given position: its
// declared target while it still holds that address, or else the target of a
// repoint held there. Otherwise it returns nil. An unknown position resolves
// only the declared target, since no repoint holds there.
func (bf *bareReceiveFacts) pointee(pointer types.Object, pos token.Pos) types.Object {
	if target, isPointer := bf.pointers[pointer]; isPointer && target.heldAt(pos) {
		return target.source
	}

	for _, point := range bf.repoints[pointer] {
		if point.heldAt(pos) {
			return point.target
		}
	}

	return nil
}

// recordMakes notes where an assignment or var declaration gives a variable a
// new channel from make, directly or through a tracked pointer, which a fire on
// the earlier channel does not reach. An identifier target resolves through
// identObject, since := and var record the variables they declare only in Defs.
func (bf *bareReceiveFacts) recordMakes(node ast.Node) {
	targets, values := assignedValues(node)
	if len(targets) != len(values) {
		return
	}

	change := reassignment{start: node.Pos(), at: bf.effectAt(node)}

	for index, target := range targets {
		obj, _ := identObject(ast.Unparen(target), bf.info)
		if star, isStar := ast.Unparen(target).(*ast.StarExpr); isStar {
			obj = bf.writtenVar(star)
		}

		call, isCall := ast.Unparen(values[index]).(*ast.CallExpr)

		if obj != nil && isCall && isBuiltinCall(call, bf.info, "make") {
			bf.made[obj] = append(bf.made[obj], change)
		}
	}
}

// recordSelect notes the select and each case's own send or receive. Receives
// in a case operand move to the select's start, since Go evaluates every
// operand on entering, and receives on the left of a case assignment move to
// after that case's communication.
func (bf *bareReceiveFacts) recordSelect(stmt *ast.SelectStmt) {
	bf.selects = append(bf.selects, stmt)

	var seq int

	moveAll := func(exprs []ast.Expr, at token.Pos) {
		for _, expr := range exprs {
			seq = bf.moveReceives(expr, at, seq)
		}
	}

	for _, clause := range stmt.Body.List {
		comm, isComm := clause.(*ast.CommClause)
		if !isComm {
			continue
		}

		if recv := stmtReceive(comm.Comm); recv != nil {
			bf.selectRecv[recv] = true
		}

		if send, isSend := comm.Comm.(*ast.SendStmt); isSend {
			bf.caseSends[send] = comm
		}

		moveAll(caseOperands(comm.Comm), stmt.Pos())

		if assign, isAssign := comm.Comm.(*ast.AssignStmt); isAssign {
			moveAll(assign.Lhs, assign.End())
		}
	}
}

// moveReceives notes each receive inside node as running at at, numbered on
// from seq in source order, and returns the last number it used.
func (bf *bareReceiveFacts) moveReceives(node ast.Node, at token.Pos, seq int) int {
	ast.Inspect(node, func(child ast.Node) bool {
		if recv, isRecv := child.(*ast.UnaryExpr); isRecv && recv.Op == token.ARROW {
			seq++
			bf.runsAt[recv] = runPoint{at: at, seq: seq}
		}

		return true
	})

	return seq
}

// recordReceive adds a receive expression that names its channel by
// identifier, or one through a tracked pointer, which reads the variable that
// pointer still points to. A receive in a select case's communication or a for
// loop's post statement goes in at the point moveReceives gave it.
func (bf *bareReceiveFacts) recordReceive(expr *ast.UnaryExpr) {
	point, moved := bf.runsAt[expr]
	if !moved {
		point = runPoint{at: expr.Pos()}
	}

	named := bf.receivedVar(expr, point.at)

	obj := bf.original(named, point.at)
	if obj == nil {
		return
	}

	bf.receives = append(bf.receives, chanOp{
		obj:   obj,
		named: named,
		pos:   expr.Pos(),
		at:    point.at,
		seq:   point.seq,
		bare:  !bf.selectRecv[expr],
	})

	bf.operands[expr.Pos()] = expr.X
}

// receivedVar returns the channel variable expr receives from at pos: the one
// receivedChan finds, or the one a tracked pointer still points at when expr
// receives through it, since *p denotes the variable p points to.
func (bf *bareReceiveFacts) receivedVar(expr *ast.UnaryExpr, pos token.Pos) types.Object {
	if named := receivedChan(expr, bf.info); named != nil || expr.Op != token.ARROW {
		return named
	}

	return bf.pointedVar(expr.X, pos)
}

// pointedVar returns the channel variable a tracked pointer still points to
// at pos when expr is *p, since *p denotes the variable p points to. A send and
// a receive through p then reach that variable's channel. Otherwise pointedVar
// returns nil.
func (bf *bareReceiveFacts) pointedVar(expr ast.Expr, pos token.Pos) types.Object {
	return bf.pointee(derefPointer(expr, bf.info), pos)
}

// closedVar returns the channel variable node closes at pos when it is a call
// to the builtin close: the one it names, looking through channel conversions
// since they change only the type, or the one a tracked pointer still points
// at when it closes *p, as a send through p does.
func (bf *bareReceiveFacts) closedVar(node ast.Node, pos token.Pos) types.Object {
	arg := closedArg(node, bf.info)
	if arg == nil {
		return nil
	}

	named, _ := identObject(unconvertChan(arg, bf.info), bf.info)

	return cmp.Or(named, bf.pointedVar(arg, pos))
}

// recordGoroutine notes the channels a go statement's function literal sends
// on, and marks each one it sends on or closes as fired by that statement when
// no return that can end the function holding the send or close comes first.
func (bf *bareReceiveFacts) recordGoroutine(stmt *ast.GoStmt) {
	lit, isLit := ast.Unparen(stmt.Call.Fun).(*ast.FuncLit)
	if !isLit {
		return
	}

	started := startedGoroutine{stmt: stmt, bound: map[types.Object]bool{}}
	passed := bf.passedArgs(stmt, lit)
	posts := postEnds(lit.Body)
	writes := bf.writesIn(lit.Body, posts)
	called := bf.calledLiteralArgs(lit.Body, writes)
	own := localCopies(lit, lit.Body, bf.info)
	deferred := deferredBodies(lit.Body)
	children := launchedLiterals(lit.Body, deferred, bf.info)
	selects := selectsIn(lit.Body)
	selectExits := selectBreaks(lit.Body, bf.info)
	// The test body's facts skip function literals, so a loop in this literal
	// needs the literal's own breaks, branches, and labels. Most literals never
	// ask, so the facts are built on first use.
	flow := sync.OnceValue(func() *bareReceiveFacts { return collectBodyFacts(lit.Body, bf.info) })

	// writeRunsFirst reports whether a write taking effect at writtenAt runs
	// before code at firesAt above it in one pass, and failing that, whether it
	// runs first on a later pass of a loop holding both that the write's pass
	// does not leave.
	writeRunsFirst := func(writtenAt, firesAt token.Pos) (bool, bool) {
		// Go evaluates every case operand and then runs only the picked case, so
		// within one pass a write in one case never runs ahead of other code in
		// that select. A loop that brings the select back after the write's case
		// runs that write ahead of the whole select on the later pass, whatever
		// the source order.
		if sel, picked := siblingCases(selects, writtenAt, firesAt); sel != nil {
			return false, bf.revisitsSelect(lit.Body, sel, picked)
		}

		// Go runs a deferred literal as its function returns, in the reverse
		// order that function deferred them. A write inside one counts for code
		// inside it or in a literal deferred ahead of it, and when its function
		// is called where it is written, for code after that call returns.
		holder := innermostDeferred(deferred, writtenAt)
		for holder != nil && !spans(holder.body, firesAt) {
			if deferredAhead(deferred, holder, firesAt) {
				return true, false
			}

			if !holder.returnsAt.IsValid() {
				return false, false
			}

			writtenAt = effectIn(posts, holder.returnsAt)
			holder = innermostDeferred(deferred, writtenAt)
		}

		runsAt := effectIn(posts, firesAt)
		if call := outermostDeferredIn(deferred, holder, firesAt); call != nil {
			runsAt = effectIn(posts, call.runAt)
		}

		return writtenAt <= runsAt, writtenAt > runsAt && flow().revisitsWrite(lit.Body, writtenAt, runsAt)
	}

	// writesAhead returns the writes to channel that run before code at pos on
	// any pass, so a write that only a later pass runs first still counts.
	writesAhead := func(channel types.Object, pos token.Pos) []token.Pos {
		return slices.DeleteFunc(slices.Clone(writes[channel]), func(writtenAt token.Pos) bool {
			samePass, laterPass := writeRunsFirst(writtenAt, pos)

			return !samePass && !laterPass
		})
	}

	// A reassignment can redirect a send or close. Keep writes on later passes
	// separate because the first pass can still reach the original channel.
	reached := func(channel types.Object, pos token.Pos) (types.Object, types.Object) {
		arg, isParam := passed[channel]
		if !isParam {
			return channel, channel
		}

		ahead := writesAhead(channel, pos)
		samePass := slices.DeleteFunc(slices.Clone(ahead), func(writtenAt token.Pos) bool {
			first, _ := writeRunsFirst(writtenAt, pos)

			return !first
		})

		return bf.passedReach(channel, bf.original(arg, stmt.Pos()), &paramSend{selects: selects, exits: selectExits, ahead: ahead, samePass: samePass, pos: pos})
	}

	// A save that took a parameter holds the channel the go statement passed,
	// however the parameter changes later. reached would check those later
	// writes, so the save resolves past the parameter here. A copy of the save
	// that still holds it at pos resolves the same way. A nil from any lookup
	// falls through as nil.
	savedArg := func(alias types.Object, pos token.Pos) types.Object {
		held := own.heldSource(alias, pos, writesAhead(alias, pos))

		return bf.original(passed[own.savedSource(held, pos, writesAhead)], stmt.Pos())
	}

	// A copy the literal declares holds its source at pos unless a write to the
	// copy runs first, so reached can follow a parameter it took. A save of a
	// captured variable, a copy holding one, or a variable last assigned one
	// before pos resolves to that variable for the captured-worker checks. A
	// copy from outside waits for firesBetween.
	ownCopy := func(channel types.Object, pos token.Pos) types.Object {
		if channel == nil || !spans(lit, channel.Pos()) {
			return channel
		}

		held := own.heldSource(channel, pos, writesAhead(channel, pos))
		assigned := bf.original(own.capturedAssign(channel, pos, outermostDeferredIn(deferred, nil, pos), writesAhead), token.NoPos)

		return cmp.Or(savedArg(channel, pos), bf.capturedSave(lit, held, pos, writesAhead), assigned, bf.original(held, token.NoPos))
	}

	// A copy inside a called literal holds that literal's parameter, so the
	// lookup resolves the copy first.
	calledArg := func(channel types.Object, pos token.Pos) (ast.Expr, token.Pos, bool) {
		return calledArgAt(called, ownCopy(channel, pos), pos, func(addressedAt, usedAt token.Pos) bool {
			return addressRunsFirst(children, addressedAt, usedAt, writeRunsFirst)
		})
	}

	// markFired keeps fire, the send or close at pos, when pos comes before
	// bound, the first return that can end the literal.
	markFired := func(fire goroutineFire, pos, bound token.Pos) {
		if pos < bound {
			bf.fired = append(bf.fired, fire)
		}
	}

	inspectBounded(lit.Body, lit.Body.End(), bf.info, func(node ast.Node, bound token.Pos) {
		// ast.Inspect visits nil after each node's children.
		if node == nil {
			return
		}

		if named, held, sentAt := bf.throughCalledLiterals(sentArg(node), node.Pos(), stmt.Pos(), calledArg); named != nil {
			sent := ownCopy(named, sentAt)
			fires, reachedResult := reached(sent, sentAt)
			result := bf.original(reachedResult, token.NoPos)
			started.sends = append(started.sends, workerSend{obj: result, held: held})
			saved := savedArg(named, sentAt)
			// A save's channel came through a parameter even though reached sees none.
			started.bound[result] = started.bound[result] || tookArg(reachedResult, sent, saved)
			markFired(goroutineFire{named: fires, launch: stmt, held: held, viaArg: tookArg(fires, sent, saved)}, node.Pos(), bound)
		}

		// The goroutine runs at a time the body cannot place, as workerChan
		// notes, so a close through a pointer a later write can repoint counts
		// only where closedHeld still holds.
		closed, closedHeld, closedAt := bf.throughCalledLiterals(closedArg(node, bf.info), node.Pos(), stmt.Pos(), calledArg)

		ownClosed := ownCopy(closed, closedAt)
		if ch, _ := reached(ownClosed, closedAt); ch != nil {
			markFired(goroutineFire{named: ch, launch: stmt, held: closedHeld, viaArg: tookArg(ch, ownClosed, savedArg(closed, closedAt))}, node.Pos(), bound)
		}
	})

	bf.goroutines = append(bf.goroutines, started)
}

// passedArgs maps each parameter of lit to the variable the go statement
// passes for it, since Go copies each argument into its parameter when the
// goroutine starts. A channel conversion around the argument changes only its
// type, and Go evaluates *p at the go statement, so the parameter holds the
// channel p points at there.
func (bf *bareReceiveFacts) passedArgs(stmt *ast.GoStmt, lit *ast.FuncLit) map[types.Object]types.Object {
	args := bf.paramArgs(stmt.Call, lit)
	passed := make(map[types.Object]types.Object, len(args))

	for param, arg := range args {
		named, _ := identObject(unconvertChan(arg, bf.info), bf.info)
		if held := cmp.Or(named, bf.pointedVar(arg, stmt.Pos())); held != nil {
			passed[param] = held
		}
	}

	return passed
}

// paramArgs maps each fixed parameter of lit to the argument call passes for
// it. A variadic parameter collects its arguments into a new slice, so it gets
// none. A call that spreads a multi-value result has no argument expression
// per parameter, so paramArgs returns nil for it.
func (bf *bareReceiveFacts) paramArgs(call *ast.CallExpr, lit *ast.FuncLit) map[types.Object]ast.Expr {
	sig, isSig := bf.info.TypeOf(lit).(*types.Signature)
	if !isSig {
		return nil
	}

	params := sig.Params()

	fixed := params.Len()
	if sig.Variadic() {
		fixed--
	}

	if len(call.Args) < fixed {
		return nil
	}

	if len(call.Args) == 1 {
		if _, spreads := bf.info.TypeOf(call.Args[0]).(*types.Tuple); spreads {
			return nil
		}
	}

	args := make(map[types.Object]ast.Expr, fixed)
	for index, arg := range call.Args[:fixed] {
		args[params.At(index)] = arg
	}

	return args
}

// calledParam is the argument a call passes for one parameter of the function
// literal it calls. Go evaluates the argument before the literal's body runs,
// so evaluatedAt is the call's start, ahead of every write in that body.
// addressedAt lists each &param in the body, letting other code point the
// parameter at another channel.
type calledParam struct {
	arg         ast.Expr
	addressedAt []paramAddress
	evaluatedAt token.Pos
}

// paramAddress is where an &param takes effect. call is the call that hands
// the address straight to the literal it calls, or nil.
type paramAddress struct {
	call *ast.CallExpr
	at   token.Pos
}

// effectFor returns where the address takes effect for a use at usedAt. Go
// evaluates every argument of call before its literal's body runs, so a use
// among those arguments runs before the address does, even though the body
// start sits earlier in the source. The call's closing parenthesis still sorts
// inside any loop holding it.
func (address paramAddress) effectFor(usedAt token.Pos) token.Pos {
	if address.call == nil || usedAt <= address.call.Lparen || address.call.Rparen <= usedAt {
		return address.at
	}

	// A literal an argument only passes runs whenever the body calls it, so a
	// use inside it keeps the body start.
	passedLiteral := slices.ContainsFunc(address.call.Args, func(arg ast.Expr) bool {
		return inStoredLiteral(arg, usedAt)
	})
	if passedLiteral {
		return address.at
	}

	return address.call.Rparen
}

// calledLiteralArgs maps each parameter of a function literal body calls
// where it is written, under defer and go too, to the argument the call
// passes, since Go assigns arguments to parameters at the call. A parameter
// that body writes can hold another channel by the time it is used, so it is
// left out.
func (bf *bareReceiveFacts) calledLiteralArgs(body *ast.BlockStmt, writes map[types.Object][]token.Pos) map[types.Object]calledParam {
	called := map[types.Object]calledParam{}
	addressed := map[types.Object][]paramAddress{}
	// Go assigns an &param passed straight to a called literal before that
	// body runs, so it takes effect at the body start, and a deferred body
	// start sorts at its function's return. The call is kept for effectFor.
	// ast.Inspect reaches the call before its arguments, so this is filled
	// before the UnaryExpr case reads it.
	passedStraight := map[*ast.UnaryExpr]paramAddress{}

	ast.Inspect(body, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.UnaryExpr:
			if obj, isIdent := identObject(ast.Unparen(typed.X), bf.info); isIdent && typed.Op == token.AND {
				address, isPassed := passedStraight[typed]
				if !isPassed {
					address = paramAddress{at: typed.Pos()}
				}

				addressed[obj] = append(addressed[obj], address)
			}
		case *ast.CallExpr:
			if lit, isLit := ast.Unparen(typed.Fun).(*ast.FuncLit); isLit {
				for param, arg := range bf.paramArgs(typed, lit) {
					called[param] = calledParam{arg: arg, evaluatedAt: typed.Pos()}
				}

				for _, arg := range typed.Args {
					if unary, isUnary := ast.Unparen(arg).(*ast.UnaryExpr); isUnary {
						passedStraight[unary] = paramAddress{at: lit.Body.Pos(), call: typed}
					}
				}
			}
		}

		return true
	})

	maps.DeleteFunc(called, func(param types.Object, _ calledParam) bool {
		return len(writes[param]) > 0
	})

	for param, passed := range called {
		passed.addressedAt = addressed[param]
		called[param] = passed
	}

	return called
}

// calledArgAt returns the argument a called literal passed for param and
// where Go evaluates it. It gives none when runsFirst says an &param can take
// effect before pos, judged from where it takes effect for a use at pos, since
// code handed that address can point param at another channel first.
func calledArgAt(called map[types.Object]calledParam, param types.Object, pos token.Pos, runsFirst func(addressedAt, usedAt token.Pos) bool) (ast.Expr, token.Pos, bool) {
	passed, isCalled := called[param]
	addressedFirst := slices.ContainsFunc(passed.addressedAt, func(address paramAddress) bool {
		return runsFirst(address.effectFor(pos), pos)
	})

	if !isCalled || addressedFirst {
		return nil, token.NoPos, false
	}

	return passed.arg, passed.evaluatedAt, true
}

// throughCalledLiterals returns the channel variable expr at pos names, its
// pointer hold, and where it stopped. While argOf gives the argument a literal
// called where written passed for that variable, it moves to that argument
// where Go evaluates it. The argument sits outside the literal, so each step
// leaves for an enclosing literal and the walk ends.
func (bf *bareReceiveFacts) throughCalledLiterals(expr ast.Expr, pos, launch token.Pos, argOf func(types.Object, token.Pos) (ast.Expr, token.Pos, bool)) (types.Object, pointerHold, token.Pos) {
	for {
		named, held := bf.workerChan(expr, launch)

		arg, evaluatedAt, isCalled := argOf(named, pos)
		if !isCalled {
			return named, held, pos
		}

		expr, pos = arg, evaluatedAt
	}
}

// writesIn returns where body writes each object, through an assignment or a
// range that assigns to existing variables. A write through *p counts against
// x while p still holds &x. A write in a for loop's post statement, found in
// posts from postEnds, takes effect after the body, since Go runs that
// statement after each pass.
func (bf *bareReceiveFacts) writesIn(body *ast.BlockStmt, posts map[ast.Stmt]token.Pos) map[types.Object][]token.Pos {
	writes := map[types.Object][]token.Pos{}

	ast.Inspect(body, func(node ast.Node) bool {
		if unevaluatedCall(node, bf.info) {
			return false
		}

		for _, target := range assignedExprs(node) {
			if obj := bf.writtenVar(target); obj != nil {
				writes[obj] = append(writes[obj], effectIn(posts, node.Pos()))
			}
		}

		return true
	})

	return writes
}

// revisitsSelect reports whether a for or range loop in body holds sel and the
// case of sel at picked can go on to another pass of it. A case whose last
// statement ends the function, or breaks a labeled statement holding every
// such loop, cannot. A bare break there ends only sel.
func (bf *bareReceiveFacts) revisitsSelect(body *ast.BlockStmt, sel *ast.SelectStmt, picked int) bool {
	loops := slices.DeleteFunc(loopsIn(body, bf.info), func(loop *ast.BlockStmt) bool {
		return !spans(loop, sel.Pos())
	})

	if len(loops) == 0 {
		return false
	}

	comm, isComm := sel.Body.List[picked].(*ast.CommClause)
	if !isComm || len(comm.Body) == 0 {
		return true
	}

	last := comm.Body[len(comm.Body)-1]
	if bf.stmtEndsFunction(last) {
		return false
	}

	// loopsIn lists outer loops first, so loops[0] holds every other one.
	target := labeledBreakTarget(body, last, bf.info)

	return target == nil || !spans(target, loops[0].Pos())
}

// revisitsWrite reports whether a loop in body, the body bf describes,
// holding writtenAt and runsAt can go on from the write to another pass, where
// the write runs ahead of runsAt. When a statement list at any depth in the
// innermost such loop holds a plain statement at runsAt above the write, each
// pass runs that statement first.
func (bf *bareReceiveFacts) revisitsWrite(body *ast.BlockStmt, writtenAt, runsAt token.Pos) bool {
	loops := slices.DeleteFunc(loopsIn(body, bf.info), func(loop *ast.BlockStmt) bool {
		return !spans(loop, writtenAt) || !spans(loop, runsAt)
	})

	if len(loops) == 0 || firesAboveWrite(loops[len(loops)-1], writtenAt, runsAt) {
		return false
	}

	return slices.ContainsFunc(loops, func(loop *ast.BlockStmt) bool {
		return !bf.leavesAfter(loop, writtenAt)
	})
}

// workerChan returns the channel variable expr names, looking through channel
// conversions, or the one *p denotes at launch, or nil. A goroutine reads p at
// a time the body cannot place, so when a later write can undo the address p
// holds at launch, from its declaration or a repoint, workerChan returns that
// address too, for each wait to check.
func (bf *bareReceiveFacts) workerChan(expr ast.Expr, launch token.Pos) (types.Object, pointerHold) {
	if expr == nil {
		return nil, nil
	}

	if named, _ := identObject(unconvertChan(expr, bf.info), bf.info); named != nil {
		return named, nil
	}

	pointer := derefPointer(expr, bf.info)
	if declared, isPointer := bf.pointers[pointer]; isPointer && declared.heldAt(launch) {
		if !declared.limit.IsValid() {
			return declared.source, nil
		}

		return declared.source, declared
	}

	for _, point := range bf.repoints[pointer] {
		if !point.heldAt(launch) {
			continue
		}

		if point.lasting {
			return point.target, nil
		}

		return point.target, point
	}

	return nil, nil
}

// capturedSave returns the variable from outside lit that alias, a save lit
// declares, took, when aheadOf finds no write to it in lit running before the
// send or close at pos. That send lands where a direct send on the variable
// would, so the captured-worker checks for later writes in the test body apply
// to it. Otherwise capturedSave returns nil.
func (bf *bareReceiveFacts) capturedSave(lit *ast.FuncLit, alias types.Object, pos token.Pos, aheadOf func(types.Object, token.Pos) []token.Pos) types.Object {
	source, isSave := bf.saves[alias]
	if !isSave || spans(lit, source.Pos()) || len(aheadOf(source, pos)) > 0 {
		return nil
	}

	return bf.original(source, token.NoPos)
}

// paramSend is a send or close at pos on a goroutine parameter, with the
// writes to that parameter that run ahead of it on any pass, those of them
// that run ahead within one pass, the selects in the goroutine's body, and the
// breaks that end each of those selects.
type paramSend struct {
	exits    map[*ast.SelectStmt][]token.Pos
	selects  []*ast.SelectStmt
	ahead    []token.Pos
	samePass []token.Pos
	pos      token.Pos
}

// passedReach returns the channel send reaches on param on every path, which
// is param once a write runs ahead of it, and one it can still reach. That
// stays arg when send.samePass is empty, because the first pass sends on arg,
// or when a sibling select case skips each of those writes.
func (bf *bareReceiveFacts) passedReach(param, arg types.Object, send *paramSend) (types.Object, types.Object) {
	if len(send.ahead) == 0 {
		return arg, arg
	}

	if slices.ContainsFunc(send.samePass, func(writtenAt token.Pos) bool {
		return !bf.caseSkips(send, writtenAt)
	}) {
		return param, param
	}

	return param, arg
}

// caseSkips reports whether a select in send.selects holds the write at
// writtenAt in one case while some case of that select goes on toward
// send.pos without running any of send.ahead, since Go runs only the case the
// select picks. The write's own case counts when a break out of the select
// comes ahead of the write.
func (bf *bareReceiveFacts) caseSkips(send *paramSend, writtenAt token.Pos) bool {
	for _, sel := range send.selects {
		picked := pickedCase(sel, writtenAt)
		if picked < 0 || pickedCase(sel, send.pos) == picked {
			continue
		}

		if spans(sel, send.pos) {
			return true
		}

		// Visit the outer case first. Skipping a nested write only matters
		// when that path also reaches the end of the outer select.
		return bf.anyCaseGoesOn(sel, send)
	}

	return false
}

// anyCaseGoesOn reports whether some case of sel reaches the code after sel
// with the parameter unchanged.
func (bf *bareReceiveFacts) anyCaseGoesOn(sel *ast.SelectStmt, send *paramSend) bool {
	for index := range sel.Body.List {
		if bf.caseGoesOn(sel, index, send) {
			return true
		}
	}

	return false
}

// caseGoesOn reports whether a case can reach the code after sel with the
// parameter unchanged. A break skips writes later in the case. Inside a
// nested select, only the chosen case runs.
func (bf *bareReceiveFacts) caseGoesOn(sel *ast.SelectStmt, index int, send *paramSend) bool {
	comm, isComm := sel.Body.List[index].(*ast.CommClause)
	if !isComm {
		return false
	}

	nested := *send
	nested.selects = slices.DeleteFunc(slices.Clone(send.selects), func(inner *ast.SelectStmt) bool {
		return !spans(comm, inner.Pos())
	})

	// A break jumps past the code written after it, so only the case's writes
	// ahead of the break run on the path through it.
	writesBefore := func(pos token.Pos) bool {
		nested.pos = pos

		return slices.ContainsFunc(send.ahead, func(at token.Pos) bool {
			return at < pos && pickedCase(sel, at) == index && !bf.caseSkips(&nested, at)
		})
	}

	if slices.ContainsFunc(send.exits[sel], func(pos token.Pos) bool {
		return spans(comm, pos) && !writesBefore(pos)
	}) {
		return true
	}

	endsFunction := len(comm.Body) > 0 && bf.stmtEndsFunction(comm.Body[len(comm.Body)-1])

	return !endsFunction && !writesBefore(comm.End())
}

// firesBetween returns where the body sends on or closes obj, or starts a
// goroutine that does so before returning, between span.from and span.until.
// A fire through a save or its source counts when the source holds the saved
// channel where each side reads it. Loop post-statement fires that a path from
// span.from running span.ran can skip are left out.
func (bf *bareReceiveFacts) firesBetween(obj types.Object, span fireSpan) []token.Pos {
	var fires []token.Pos

	for _, fire := range bf.fired {
		if bf.firesOn(fire, obj, span.until) && fire.launch.Pos() > span.from && fire.launch.End() < span.until && fire.landsIn(span) {
			fires = append(fires, fire.launch.Pos())
		}
	}

	waited := chanRead{obj: obj, from: span.until, until: span.until}

	for _, fire := range bf.bodyFires {
		fired := chanRead{obj: fire.obj, from: fire.pos, until: fire.pos}

		reaches := fire.obj == obj || bf.saveReaches(waited, fired) || bf.saveReaches(fired, waited)
		if reaches && fire.from > span.from && fire.from < span.until &&
			!bf.postSkipped(fire.pos, span.until, span.from, span.ran) {
			fires = append(fires, fire.pos)
		}
	}

	return fires
}

// firesOn reports whether fire reaches obj by until, directly or through the
// source obj saves. Nothing writes a save, so a fire on one reaches a receive
// naming it, which firedChan misses by resolving the save. A fire through an
// argument took its channel at the launch, so the source has to hold it only
// there.
func (bf *bareReceiveFacts) firesOn(fire goroutineFire, obj types.Object, until token.Pos) bool {
	if _, isSave := bf.saves[fire.named]; isSave && fire.named == obj {
		return true
	}

	worker := chanRead{obj: fire.named, from: fire.launch.Pos(), until: until}
	if fire.viaArg {
		worker.from, worker.until = fire.launch.End(), fire.launch.End()
	}

	fired := bf.firedChan(worker, until)

	return fired == obj || bf.saveReaches(chanRead{obj: obj, from: until, until: until}, chanRead{obj: fired, from: worker.from, until: worker.until})
}

// saveReaches reports whether save.obj and target.obj share a channel when
// each side reads it over its own stretch. A save keeps the channel its source
// held where heldSave says it took it.
func (bf *bareReceiveFacts) saveReaches(save, target chanRead) bool {
	source, taken := bf.heldSave(save.obj, save.from, save.until)
	if source == nil {
		return false
	}

	// Another save of the same source took the same channel when the source kept
	// its value between the two takes, whenever either side reads it.
	if targetSource, targetTaken := bf.heldSave(target.obj, target.from, target.until); targetSource == source {
		return bf.keepsValue(source, min(taken, targetTaken), max(taken, targetTaken))
	}

	// The source itself shares the channel while it keeps one value from the
	// earlier of target.from and the take through the later of target.until
	// and the take.
	return bf.original(source, target.until) == target.obj &&
		bf.keepsValue(source, min(target.from, taken), max(target.until, taken))
}

// firedChan returns the channel the goroutine's fire on worker.obj reaches by
// until. A save the worker reads over worker's stretch reaches its source
// while the source keeps its value from the take through until. A copy still
// holding its source at until has held it since its declaration or, for a var
// declared without a value, since its init assignment.
func (bf *bareReceiveFacts) firedChan(worker chanRead, until token.Pos) types.Object {
	if source, taken := bf.heldSave(worker.obj, worker.from, worker.until); source != nil && bf.keepsValue(source, taken, until) {
		return bf.original(source, until)
	}

	// A copy declared in a loop is new each pass, so it resolves only when
	// nothing writes it.
	if slices.ContainsFunc(bf.loopBodies, func(loop *ast.BlockStmt) bool { return spans(loop, worker.obj.Pos()) }) {
		return bf.original(worker.obj, token.NoPos)
	}

	return bf.original(worker.obj, until)
}

// unreadAtWait returns a started goroutine and its result channel that some
// path leaves unread when recv runs with recv's channel still unmade, or a
// nil result. An assignment to that channel before recv starts it over, so a
// path through it needs a fire after it, as a path through a go statement
// needs a read of its result.
func (bf *bareReceiveFacts) unreadAtWait(recv chanOp) (startedGoroutine, types.Object) {
	for _, started := range bf.goroutines {
		if result := bf.unreadFrom(started, recv); result != nil {
			return started, result
		}
	}

	return startedGoroutine{}, nil
}

// mayReplaceResult reports whether the result variable can hold a different
// channel by the time recv runs. A select must use the worker's channel even
// when a different goroutine has made the replacement ready to receive.
func (bf *bareReceiveFacts) mayReplaceResult(started startedGoroutine, obj types.Object, recv chanOp) bool {
	result := pendingResult{launch: started.stmt, obj: obj, bound: started.bound[obj]}
	if bf.replacedBefore(result, recv.at) {
		return true
	}

	return slices.ContainsFunc(bf.loopBodies, func(loop *ast.BlockStmt) bool {
		if bf.noLaterPass[loop] || !spans(loop, started.stmt.Pos()) || !bf.runsEachPass(loop, recv.pos) {
			return false
		}

		return slices.ContainsFunc(bf.nextPassPoints(started.stmt, loop), func(point nextPassPoint) bool {
			return bf.replacedOnNextPass(result, point) || (result.bound && bf.assignedBetween(obj, loop.Lbrace, recv.at))
		})
	})
}

// unreadFrom returns the result channel of started that some path leaves
// unread when recv runs with its channel still unmade, or nil. Every path
// checked runs the launch, so a loop holding it ran a pass, and its post
// statement runs unless a break skips it.
func (bf *bareReceiveFacts) unreadFrom(started startedGoroutine, recv chanOp) types.Object {
	for _, fires := range bf.fireSets(recv.obj, fireSpan{from: token.NoPos, until: recv.at, ran: started.stmt.Pos(), wait: true}) {
		if result := bf.firstUnread(started, pathGoal{events: fires, until: &recv}); result != nil {
			return result
		}
	}

	return nil
}

// fireSets returns the fires that can leave obj made at span.until, one set
// per way a path that starts at span.from and runs span.ran gets there: every
// fire in between, and for each assignment to obj in between, the fires after
// it plus the select cases that skip it, since the assignment starts obj over.
func (bf *bareReceiveFacts) fireSets(obj types.Object, span fireSpan) [][]token.Pos {
	sets := [][]token.Pos{bf.firesBetween(obj, span)}

	for _, change := range bf.reassigned[obj] {
		if change.at > span.from && change.at < span.until {
			later := fireSpan{from: change.at, until: span.until, ran: span.ran, wait: span.wait}
			sets = append(sets, append(bf.firesBetween(obj, later), bf.casesSkipping(change.start)...))
		}
	}

	return sets
}

// firstUnread returns the first result channel still unread at wait.until.
// On the launch pass, a receive can use the original variable or a saved copy
// of the channel passed to the worker. readOnNextPass handles later passes.
func (bf *bareReceiveFacts) firstUnread(started startedGoroutine, wait pathGoal) types.Object {
	for _, send := range started.sends {
		if !bf.locals[send.obj] || !send.landsAt(wait.until.at) {
			continue
		}

		result := pendingResult{launch: started.stmt, obj: send.obj, bound: started.bound[send.obj]}
		readsResult := (bf.readBy(result, *wait.until) && !bf.replacedBefore(result, wait.until.at)) || bf.savesResult(*wait.until, result)

		// A later pass can run the write that undoes a held send's repoint before
		// its wait, so a held send counts only on the pass that launched it.
		if (!readsResult && bf.unreadSamePass(result, wait)) || (send.held == nil && bf.unreadNextPass(result, wait)) {
			return send.obj
		}
	}

	return nil
}

// savesResult reports whether recv and the worker share a channel through a
// save: one side's save of the other's variable, or two saves of one
// variable. A source write between recv's save and the launch, or before recv
// for a captured worker, splits them, as does a recv.obj write after the
// worker's save or an init save's next write.
func (bf *bareReceiveFacts) savesResult(recv chanOp, result pendingResult) bool {
	resultSource, resultTaken := bf.resultSave(result)
	if resultSource != nil && resultSource == recv.obj {
		return bf.keepsValue(resultSource, resultTaken, recv.heldForResult(result.launch))
	}

	// A save recv reads took its source where heldSave says, so two saves of
	// one source split only when the source changes between the two takes.
	source, taken := bf.heldSave(recv.obj, recv.at, recv.heldUntil())
	if source != nil && source == resultSource {
		first, second := min(taken, resultTaken), max(taken, resultTaken)

		return bf.keepsValue(source, first, second)
	}

	if source == nil || source != result.obj {
		return false
	}

	from, until := min(taken, result.launch.End()), max(taken, result.launch.End())
	if !result.bound {
		until = max(until, recv.heldForResult(result.launch))
	}

	return bf.keepsValue(source, from, until)
}

// resultSave returns the source of the save the worker sends on and where it
// took that source, as heldSave does. An init save counts only when its init
// runs before the launch and nothing can change it before a send: a bound
// worker fixed it at launch, but a captured one reads it at each send.
// Otherwise resultSave returns nil.
func (bf *bareReceiveFacts) resultSave(result pendingResult) (types.Object, token.Pos) {
	if source, isSave := bf.saves[result.obj]; isSave {
		return source, result.obj.Pos()
	}

	pair, isInitSave := bf.initSaves[result.obj]
	if !isInitSave || !pair.started(result.launch.Pos()) {
		return nil, token.NoPos
	}

	holds := !pair.limit.IsValid()
	if result.bound {
		holds = pair.heldAt(result.launch.Pos())
	}

	if !holds {
		return nil, token.NoPos
	}

	return pair.source, pair.init.Pos()
}

// heldSave returns the source of the save obj names and where it took that
// source, when obj holds it over from..until: a declaration save at
// its declaration, since nothing writes it, and an init save at its init
// assignment, up to the save's next write. Otherwise heldSave returns nil.
func (bf *bareReceiveFacts) heldSave(obj types.Object, from, until token.Pos) (types.Object, token.Pos) {
	if source, isSave := bf.saves[obj]; isSave {
		return source, obj.Pos()
	}

	pair, isInitSave := bf.initSaves[obj]
	if !isInitSave || !pair.started(from) || !pair.heldAt(until) {
		return nil, token.NoPos
	}

	return pair.source, pair.init.Pos()
}

// keepsValue reports whether source holds one channel between from and until:
// no path assigns it in that span, and no loop entered in that span reassigns
// it, since that loop may have run an earlier pass.
func (bf *bareReceiveFacts) keepsValue(source types.Object, from, until token.Pos) bool {
	return !bf.assignedBetween(source, from, until) && !slices.ContainsFunc(bf.loopBodies, func(loop *ast.BlockStmt) bool {
		return !spans(loop, from) && spans(loop, until) && slices.ContainsFunc(bf.reassigned[source], func(change reassignment) bool {
			return spans(loop, change.start) || (bf.posts[loop] != nil && spans(bf.posts[loop], change.start))
		})
	})
}

// unreadSamePass reports whether a path that starts the goroutine goes on to
// wait.until without receiving the result or running any of wait.events.
func (bf *bareReceiveFacts) unreadSamePass(result pendingResult, wait pathGoal) bool {
	if result.launch.End() >= wait.until.at || bf.postUnreached(result.launch, wait.until.pos) {
		return false
	}

	covered := append(bf.casesSkipping(result.launch.Pos()), wait.events...)

	return !bf.receivedBetween(result, result.launch.End(), pathGoal{events: covered, until: wait.until})
}

// postUnreached reports whether pos sits in the post statement of a loop whose
// body holds launch, while every path from launch leaves that loop before its
// pass ends, since Go runs the post only when a pass ends or continues.
func (bf *bareReceiveFacts) postUnreached(launch *ast.GoStmt, pos token.Pos) bool {
	// At most one post statement can hold pos, so map order does not matter.
	for body, post := range bf.posts {
		if spans(post, pos) && spans(body, launch.Pos()) {
			return !slices.ContainsFunc(bf.nextPassPoints(launch, body), func(point nextPassPoint) bool {
				return point.body == body
			})
		}
	}

	return false
}

// unreadNextPass reports whether some loop holding the go statement, with
// wait.until in its body or condition, lets the goroutine leave its result
// unread on a later pass. Each loop is checked, since a break can end an inner
// loop's passes while an outer one starts the launch again.
func (bf *bareReceiveFacts) unreadNextPass(result pendingResult, wait pathGoal) bool {
	return slices.ContainsFunc(bf.loopBodies, func(loop *ast.BlockStmt) bool {
		return !bf.noLaterPass[loop] && spans(loop, result.launch.Pos()) && bf.runsEachPass(loop, wait.until.pos) &&
			bf.unreadLaterPass(result, loop, wait)
	})
}

// runsEachPass reports whether pos sits in loop's body or in the condition of
// the for statement with that body, since Go checks the condition before each
// pass, after the previous pass ends.
func (bf *bareReceiveFacts) runsEachPass(loop *ast.BlockStmt, pos token.Pos) bool {
	cond := bf.conds[loop]

	return spans(loop, pos) || (cond != nil && spans(cond, pos))
}

// unreadLaterPass reports whether a goroutine started on one pass of loop
// can leave its result unread at wait.until on a later pass: some path ends
// that pass, post statement included, without reading the result or making
// the awaited channel, and the next pass can reach wait.until without the
// reads and events that readOnNextPass counts.
func (bf *bareReceiveFacts) unreadLaterPass(result pendingResult, loop *ast.BlockStmt, wait pathGoal) bool {
	goStmt := result.launch
	skipped := bf.casesSkipping(goStmt.Pos())

	// A fire on the pass, by any goroutine or the body, leaves the channel
	// made for the next pass unless a later assignment, or a make on the next
	// pass, starts the channel over. The post statement runs after the pass's
	// assignments, so its fires count, while its reads miss a bound result
	// whose channel the pass replaced.
	passLeavesUnread := func(point nextPassPoint) bool {
		passEnd := &chanOp{pos: point.pos, at: point.pos}

		postResult := result
		if bf.replacedBefore(result, point.pos) {
			postResult.obj = nil
		}

		fireObj := wait.until.obj
		if bf.remadeOnNextPass(point, wait) {
			fireObj = nil
		}

		post := bf.postEvents(point.body, postResult, fireObj)

		return slices.ContainsFunc(bf.fireSets(fireObj, fireSpan{from: loop.Lbrace, until: point.pos, ran: goStmt.Pos()}), func(fires []token.Pos) bool {
			events := slices.Concat(fires, skipped, post)

			return !bf.receivedBetween(result, goStmt.End(), pathGoal{events: events, until: passEnd})
		})
	}

	return slices.ContainsFunc(bf.nextPassPoints(goStmt, loop), func(point nextPassPoint) bool {
		return passLeavesUnread(point) && !bf.readOnNextPass(result, point, wait)
	})
}

// remadeOnNextPass reports whether the pass after point makes the channel
// wait.until reads again with make before the wait, so a fire on the earlier
// pass reaches only the old channel. A save declared in point.loop is a new
// variable each pass, so a make of its source ahead of where the save takes it
// gives it a new channel too.
func (bf *bareReceiveFacts) remadeOnNextPass(point nextPassPoint, wait pathGoal) bool {
	if bf.remadeAhead(point, wait, *wait.until) {
		return true
	}

	save := wait.until.obj
	source, taken := bf.heldSave(save, wait.until.at, wait.until.heldUntil())

	return source != nil && spans(point.loop, save.Pos()) &&
		bf.remadeAhead(point, wait, chanOp{obj: source, pos: taken, at: taken})
}

// remadeAhead reports whether the pass after point makes before.obj again with
// make ahead of before, in the post statement Go runs first or on every select
// path through point.loop's body to wait.until that wait.events leave
// uncovered.
func (bf *bareReceiveFacts) remadeAhead(point nextPassPoint, wait pathGoal, before chanOp) bool {
	post := bf.posts[point.body]

	return slices.ContainsFunc(bf.made[before.obj], func(change reassignment) bool {
		if post != nil && spans(post, change.start) {
			return true
		}

		made := chanOp{pos: change.start, at: change.at}
		events := slices.Concat([]token.Pos{change.start}, wait.events)

		return spans(point.loop, change.start) && made.runsBefore(before) &&
			bf.anyOnEveryPath(pathGoal{events: events, until: wait.until})
	})
}

// postEvents returns where the post statement of the loop with body receives
// from result or sends on or closes fireObj, or nil when the loop has none.
func (bf *bareReceiveFacts) postEvents(body *ast.BlockStmt, result pendingResult, fireObj types.Object) []token.Pos {
	post := bf.posts[body]
	if post == nil {
		return nil
	}

	var events []token.Pos

	for _, recv := range bf.receives {
		if bf.readBy(result, recv) && spans(post, recv.pos) {
			events = append(events, recv.pos)
		}
	}

	for _, fire := range bf.bodyFires {
		if fire.obj == fireObj && spans(post, fire.pos) {
			events = append(events, fire.pos)
		}
	}

	return events
}

// readOnNextPass reports whether every path to the next pass's wait reads the
// pending result, directly or through a save sharing its channel, or runs a
// wait event. If the loop replaces the channel, a receive on its new value
// leaves the earlier worker's result unread.
func (bf *bareReceiveFacts) readOnNextPass(result pendingResult, point nextPassPoint, wait pathGoal) bool {
	if bf.replacedOnNextPass(result, point) {
		return bf.anyOnEveryPath(wait)
	}

	// A declaration inside the loop creates a new variable each pass.
	// Only a shared source can connect the earlier worker to this receive.
	if spans(point.loop, result.obj.Pos()) {
		result.priorBinding = true
		result.obj = bf.original(result.obj, point.pos)
	}

	// A save made before the loop survives every pass, so it still shares the
	// earlier worker's channel. One declared in the loop is new each pass.
	if bf.readBy(result, *wait.until) || (!result.priorBinding && bf.savesResult(*wait.until, result)) {
		return true
	}

	// A range over anything but a channel evaluates its expression once, so
	// a later pass starts inside the body.
	start, hasStart := bf.passStarts[point.loop]
	if !hasStart {
		start = point.loop.Lbrace
	}

	return bf.receivedBetween(result, start, wait)
}

// replacedOnNextPass reports whether the next pass can start with a different
// result channel from the one used by the worker on the preceding pass.
func (bf *bareReceiveFacts) replacedOnNextPass(result pendingResult, point nextPassPoint) bool {
	source := bf.original(result.obj, point.pos)

	return bf.replacedBefore(result, point.pos) || bf.replacedByPost(result, point.body) ||
		bf.madeEachPass(source, point.loop)
}

// madeEachPass reports whether obj is declared inside loop with a channel from
// make, so each pass reads a new variable holding a new channel that no
// goroutine an earlier pass started sends on.
func (bf *bareReceiveFacts) madeEachPass(obj types.Object, loop *ast.BlockStmt) bool {
	return spans(loop, obj.Pos()) && slices.ContainsFunc(bf.made[obj], func(change reassignment) bool {
		return change.start <= obj.Pos() && obj.Pos() < change.at
	})
}

// replacedBefore reports whether some path from result.launch to point
// assigns result.obj after the go statement passed it to the goroutine.
func (bf *bareReceiveFacts) replacedBefore(result pendingResult, point token.Pos) bool {
	return result.bound && bf.assignedBetween(result.obj, result.launch.End(), point)
}

// assignedBetween reports whether a path reaching until can assign obj after from.
func (bf *bareReceiveFacts) assignedBetween(obj types.Object, from, until token.Pos) bool {
	end := &chanOp{pos: until, at: until}

	return slices.ContainsFunc(bf.reassigned[obj], func(change reassignment) bool {
		return change.at > from && change.at < until &&
			!bf.anyOnEveryPath(pathGoal{events: bf.casesSkipping(change.start), until: end})
	})
}

// replacedByPost reports whether the post statement of the loop with body
// assigns a bound result's channel. That assignment runs after the pass ends,
// so replacedBefore misses it, yet the next pass reads the new channel.
func (bf *bareReceiveFacts) replacedByPost(result pendingResult, body *ast.BlockStmt) bool {
	post := bf.posts[body]
	if !result.bound || post == nil {
		return false
	}

	return slices.ContainsFunc(bf.reassigned[result.obj], func(change reassignment) bool {
		return spans(post, change.start)
	})
}

// casesSkipping returns the colon of each select case other than the one
// holding pos, since a pass through one of them did not run the code at pos.
func (bf *bareReceiveFacts) casesSkipping(pos token.Pos) []token.Pos {
	var colons []token.Pos

	for _, stmt := range bf.selects {
		if picked := pickedCase(stmt, pos); picked >= 0 {
			colons = append(colons, otherCaseColons(stmt, picked)...)
		}
	}

	return colons
}

// nextPassPoint is where a pass of loop can end and start another iteration,
// with body, the body of the loop it starts again, whose post statement runs
// first. A continue of an outer loop starts that loop again, so body can hold
// loop.
type nextPassPoint struct {
	loop *ast.BlockStmt
	body *ast.BlockStmt
	pos  token.Pos
}

// nextPassPoints returns the closing brace of loop and the continues that can
// start another iteration after goStmt, up to the first known exit, each with
// the loop body it starts again: loop for the brace, or the continue's target.
func (bf *bareReceiveFacts) nextPassPoints(goStmt *ast.GoStmt, loop *ast.BlockStmt) []nextPassPoint {
	var points []nextPassPoint

	limit := bf.passLimit(goStmt, loop)
	if loop.Rbrace < limit {
		points = append(points, nextPassPoint{loop: loop, body: loop, pos: loop.Rbrace})
	}

	for _, branch := range bf.continues {
		if branch.Pos() <= goStmt.End() || branch.Pos() >= limit {
			continue
		}

		target := bf.branchedBody(branch)
		if target != nil && spans(target, loop.Pos()) {
			points = append(points, nextPassPoint{loop: loop, body: target, pos: branch.Pos()})
		}
	}

	return points
}

// passLimit bounds the search for another iteration. After the launch, a
// continue must precede anything that ends loop's pass sitting directly in a
// loop body that holds the launch, and stay inside any enclosing select case
// that ends the function.
func (bf *bareReceiveFacts) passLimit(goStmt *ast.GoStmt, loop *ast.BlockStmt) token.Pos {
	limit := loop.End()

	for _, body := range bf.loopBodies {
		if spans(body, goStmt.Pos()) && spans(loop, body.Pos()) {
			limit = min(limit, bf.firstLeave(goStmt, body, loop))
		}
	}

	for _, stmt := range bf.selects {
		picked := pickedCase(stmt, goStmt.Pos())
		if picked < 0 {
			continue
		}

		comm, isComm := stmt.Body.List[picked].(*ast.CommClause)
		if isComm && bf.endsFunction(selectCase{stmt: stmt, comm: comm}) {
			limit = min(limit, comm.End())
		}
	}

	return limit
}

// firstLeave returns where the first statement sitting directly in body after
// goStmt ends loop's pass, or the end of loop when none does.
func (bf *bareReceiveFacts) firstLeave(goStmt *ast.GoStmt, body, loop *ast.BlockStmt) token.Pos {
	for _, stmt := range body.List {
		if stmt.Pos() > goStmt.End() && (bf.stmtEndsFunction(stmt) || bf.leavesLoop(stmt, loop)) {
			return stmt.Pos()
		}
	}

	return loop.End()
}

// postSkipped reports whether pos sits in the post statement of a loop ending
// before until, on a path that leaves the loop without running pos. Go runs
// the post only after a pass, so a break skips it, and so does a failing first
// condition unless a position in ran sits in the body, as a pass already
// started there.
func (bf *bareReceiveFacts) postSkipped(pos, until token.Pos, ran ...token.Pos) bool {
	// At most one post statement can hold pos, so map order does not matter.
	for body, post := range bf.posts {
		if !spans(post, pos) || until <= body.End() {
			continue
		}

		return bf.canBreak(body) || (bf.mayNotRun[body] && !slices.ContainsFunc(ran, func(started token.Pos) bool {
			return spans(body, started)
		}))
	}

	return false
}

// canBreak reports whether some break, labeled or not, ends the statement
// with body. One inside an if counts, since it can run.
func (bf *bareReceiveFacts) canBreak(body *ast.BlockStmt) bool {
	return slices.ContainsFunc(bf.breaks, func(branch *ast.BranchStmt) bool {
		return bf.breakTarget(branch) == body
	})
}

// pendingResult is a channel a started goroutine sends its result on. bound
// marks one the go statement passed as an argument, so a later assignment to
// obj leaves the goroutine on the old channel.
type pendingResult struct {
	launch       *ast.GoStmt
	obj          types.Object
	bound        bool
	priorBinding bool
}

// readBy matches either the channel source or the variable captured by the
// worker. A new binding of that name can hold a different channel. A captured
// copy that holds its source whenever recv runs sends on that source.
func (bf *bareReceiveFacts) readBy(result pendingResult, recv chanOp) bool {
	if recv.obj == result.obj {
		return true
	}

	if result.priorBinding {
		return false
	}

	return recv.named == result.obj || bf.original(result.obj, recv.heldUntil()) == recv.obj
}

// receivedBetween reports whether every select path to goal.until receives
// from result.obj after from, in a select case, a range, or a bare receive, or
// runs one of goal.events, such as a case that never started the sender. A
// path through an assignment to a bound channel needs the receive before it
// or one from a variable that saved the channel.
func (bf *bareReceiveFacts) receivedBetween(result pendingResult, from token.Pos, goal pathGoal) bool {
	onSave := func(recv chanOp) bool { return bf.savesResult(recv, result) }
	onResult := func(recv chanOp) bool { return bf.readBy(result, recv) }
	saved := bf.readsBefore(result, from, *goal.until, onSave)

	events := slices.Concat(bf.readsBefore(result, from, *goal.until, onResult), saved, goal.events)
	if !bf.anyOnEveryPath(pathGoal{events: events, until: goal.until}) {
		return false
	}

	if !result.bound {
		return true
	}

	return !slices.ContainsFunc(bf.reassigned[result.obj], func(change reassignment) bool {
		changed := chanOp{pos: change.start, at: change.at}
		if change.at <= from || !changed.runsBefore(*goal.until) {
			return false
		}

		reads := bf.readsBefore(result, from, changed, onResult)
		events := slices.Concat(reads, saved, bf.casesSkipping(change.start), goal.events)

		return !bf.anyOnEveryPath(pathGoal{events: events, until: goal.until})
	})
}

// readsBefore finds the receives between from and until that holds accepts. A
// skipped post statement or a range over a different channel cannot consume
// the pending result.
func (bf *bareReceiveFacts) readsBefore(result pendingResult, from token.Pos, until chanOp, holds func(chanOp) bool) []token.Pos {
	var reads []token.Pos

	for _, recv := range bf.receives {
		if !holds(recv) || recv.at <= from || !recv.runsBefore(until) {
			continue
		}

		if !bf.postSkipped(recv.pos, until.at, from) && !bf.rangeMisses(recv, result) {
			reads = append(reads, recv.pos)
		}
	}

	return reads
}

// rangeMisses reports whether recv, a channel range's implicit receive,
// misses result. Go evaluates the range expression once, so once the body
// assigns the channel, a goroutine started in the body reports on a channel
// the range does not read. An assignment that every path follows by leaving
// the range reaches no later launch, so it does not count.
func (bf *bareReceiveFacts) rangeMisses(recv chanOp, result pendingResult) bool {
	if recv.ranged == nil || !spans(recv.ranged, result.launch.Pos()) {
		return false
	}

	// The range keeps its entry channel even if the worker later sends
	// through a reassigned copy of that channel.
	channel := recv.obj
	if recv.named == result.obj {
		channel = recv.named
	}

	return slices.ContainsFunc(bf.reassigned[channel], func(change reassignment) bool {
		return spans(recv.ranged, change.start) && !bf.leavesAfter(recv.ranged, change.start)
	})
}

// leavesAfter reports whether some statement list in loop, a loop body, holds
// pos and later a statement that ends the function or breaks out of loop,
// with no branch in between that could jump past it.
func (bf *bareReceiveFacts) leavesAfter(loop *ast.BlockStmt, pos token.Pos) bool {
	var leaves bool

	ast.Inspect(loop, func(node ast.Node) bool {
		if _, isLit := node.(*ast.FuncLit); isLit || leaves {
			return false
		}

		leaves = bf.listLeavesAfter(stmtList(node), loop, pos)

		return true
	})

	return leaves
}

// listLeavesAfter reports whether list runs, after the statement holding pos,
// a statement that ends the function or breaks out of loop, and no branch
// sits between pos and that statement.
func (bf *bareReceiveFacts) listLeavesAfter(list []ast.Stmt, loop *ast.BlockStmt, pos token.Pos) bool {
	holder := slices.IndexFunc(list, func(stmt ast.Stmt) bool { return spans(stmt, pos) })
	if holder < 0 {
		return false
	}

	exit := slices.IndexFunc(list[holder+1:], func(stmt ast.Stmt) bool {
		return bf.stmtEndsFunction(stmt) || bf.leavesLoop(stmt, loop)
	})
	if exit < 0 {
		return false
	}

	exitPos := list[holder+1+exit].Pos()

	return !slices.ContainsFunc(bf.branches, func(branch *ast.BranchStmt) bool {
		return branch.Pos() > pos && branch.Pos() < exitPos
	})
}

// anyOnEveryPath reports whether one of goal.events, sitting before
// goal.until, runs on every select path that reaches goal.until.
func (bf *bareReceiveFacts) anyOnEveryPath(goal pathGoal) bool {
	return slices.ContainsFunc(goal.events, func(pos token.Pos) bool {
		return bf.onEveryPath(pos, nil, goal)
	})
}

// onEveryPath reports whether every path to goal.until through the selects
// inside scope, or all selects when scope is nil, runs the event at pos or
// another of goal.events. Go runs only the case a select picks. Branches of
// an if or a switch are not followed, so an event inside one still counts.
func (bf *bareReceiveFacts) onEveryPath(pos token.Pos, scope ast.Node, goal pathGoal) bool {
	return !slices.ContainsFunc(bf.selects, func(stmt *ast.SelectStmt) bool {
		eventCase := pickedCase(stmt, pos)
		if eventCase < 0 || (scope != nil && !spans(scope, stmt.Pos())) {
			return false
		}

		if untilCase := pickedCase(stmt, goal.until.pos); untilCase >= 0 {
			return untilCase != eventCase
		}

		return !bf.everyCaseCovers(stmt, pos, goal)
	})
}

// everyCaseCovers reports whether stmt cannot reach goal.until without an
// event: the case holding the event at pos reaches goal.until with no break
// or continue before pos going on toward it, and each other case leaves before
// goal.until or holds an event on every select path through it.
func (bf *bareReceiveFacts) everyCaseCovers(stmt *ast.SelectStmt, pos token.Pos, goal pathGoal) bool {
	eventCase := pickedCase(stmt, pos)

	for index, clause := range stmt.Body.List {
		comm, isComm := clause.(*ast.CommClause)
		if !isComm {
			continue
		}

		selCase := selectCase{stmt: stmt, comm: comm}

		leaves := bf.leavesBefore(selCase, goal.until.pos)
		if index == eventCase && (leaves || bf.jumpsToward(selCase, goal.until.pos, pos)) {
			return false
		}

		if index != eventCase && !leaves && !bf.caseHolds(stmt, index, goal) {
			return false
		}
	}

	return true
}

// caseHolds reports whether the case of stmt at index runs one of
// goal.events on every select path through it to goal.until. An event after a
// break or continue that can go on toward goal.until does not count, since
// that path skips it.
func (bf *bareReceiveFacts) caseHolds(stmt *ast.SelectStmt, index int, goal pathGoal) bool {
	comm, isComm := stmt.Body.List[index].(*ast.CommClause)
	if !isComm {
		return false
	}

	selCase := selectCase{stmt: stmt, comm: comm}

	return slices.ContainsFunc(goal.events, func(pos token.Pos) bool {
		return pickedCase(stmt, pos) == index && !bf.jumpsToward(selCase, goal.until.pos, pos) &&
			bf.onEveryPath(pos, comm, goal)
	})
}

// leavesBefore reports whether every path through selCase.comm ends the function
// or branches away from until.
func (bf *bareReceiveFacts) leavesBefore(selCase selectCase, until token.Pos) bool {
	if len(selCase.comm.Body) == 0 || bf.jumpsToward(selCase, until, selCase.comm.End()) {
		return false
	}

	if branch, isBranch := selCase.comm.Body[len(selCase.comm.Body)-1].(*ast.BranchStmt); isBranch {
		body := bf.branchedBody(branch)

		return bf.restartsEndless(selCase.stmt, branch) || (body != nil && spans(body, until))
	}

	return bf.stmtEndsFunction(selCase.comm.Body[len(selCase.comm.Body)-1])
}

// endsFunction reports whether selCase.comm ends in a statement that ends the
// function and holds no break that leaves selCase.stmt before it.
func (bf *bareReceiveFacts) endsFunction(selCase selectCase) bool {
	return len(selCase.comm.Body) > 0 && !bf.breaksSelect(selCase) && bf.stmtEndsFunction(selCase.comm.Body[len(selCase.comm.Body)-1])
}

// breaksSelect reports whether some break in selCase.comm ends selCase.stmt, labeled or
// not, since Go then goes on after selCase.stmt and skips the rest of the case.
func (bf *bareReceiveFacts) breaksSelect(selCase selectCase) bool {
	return slices.ContainsFunc(bf.breaks, func(branch *ast.BranchStmt) bool {
		return spans(selCase.comm, branch.Pos()) && bf.breakTarget(branch) == selCase.stmt.Body
	})
}

// jumpsToward reports whether some break or continue in selCase.comm, written
// before limit, goes on toward until and skips the rest of the case: a break
// that ends selCase.stmt, or a break or continue of a statement holding selCase.stmt
// whose body does not hold until, since Go goes on after it once it ends.
func (bf *bareReceiveFacts) jumpsToward(selCase selectCase, until, limit token.Pos) bool {
	return slices.ContainsFunc(slices.Concat(bf.breaks, bf.continues), func(branch *ast.BranchStmt) bool {
		if !spans(selCase.comm, branch.Pos()) || branch.Pos() >= limit {
			return false
		}

		if bf.restartsEndless(selCase.stmt, branch) {
			return false
		}

		target := bf.breakTarget(branch)
		if branch.Tok == token.CONTINUE {
			target = bf.branchedBody(branch)
		}

		return target == selCase.stmt.Body || (target != nil && spans(target, selCase.stmt.Pos()) && !spans(target, until))
	})
}

// breakTarget returns the body of the statement branch, a break, ends: the
// labeled statement for a break with a label, or else the innermost loop,
// switch, or select holding it.
func (bf *bareReceiveFacts) breakTarget(branch *ast.BranchStmt) *ast.BlockStmt {
	if branch.Label != nil {
		return bf.branchedBody(branch)
	}

	return innermostSpanning(bf.breakables, branch.Pos())
}

// stmtEndsFunction reports whether stmt is a return, a call to the built-in
// panic, or a testing call that stops the test goroutine, so nothing after it
// in the function runs. A local function named panic returns like any other
// call.
func (bf *bareReceiveFacts) stmtEndsFunction(stmt ast.Stmt) bool {
	switch typed := stmt.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.ExprStmt:
		call, isCall := typed.X.(*ast.CallExpr)

		return isCall && (isBuiltinCall(call, bf.info, builtinPanic) || isTestingMethodCall(call, bf.info, haltingFailMethods))
	}

	return false
}

// restartsEndless reports whether branch is a continue of a for loop with no
// condition whose next pass cannot leave the loop before reaching stmt again.
// An exit from the loop that a pass can reach without running stmt, such as
// one in an if above it, lets the continue go on past it.
func (bf *bareReceiveFacts) restartsEndless(stmt *ast.SelectStmt, branch *ast.BranchStmt) bool {
	loop := bf.branchedBody(branch)
	if branch.Tok != token.CONTINUE || !bf.endless[loop] {
		return false
	}

	return !slices.ContainsFunc(slices.Concat(bf.breaks, bf.continues), func(exit *ast.BranchStmt) bool {
		return spans(loop, exit.Pos()) && bf.exitsEndless(stmt, exit, loop) && !reachedThrough(stmt, loop, exit.Pos())
	})
}

// exitsEndless reports whether exit, a break or continue sitting in loop,
// leaves loop: a break that ends it, or a continue of a loop holding it, since
// Go goes on with that loop's next pass. A continue of an outer loop that has
// no condition and cannot leave before stmt comes back to stmt, so it does
// not count.
func (bf *bareReceiveFacts) exitsEndless(stmt *ast.SelectStmt, exit *ast.BranchStmt, loop *ast.BlockStmt) bool {
	if exit.Tok == token.BREAK {
		return bf.leavesLoop(exit, loop)
	}

	target := bf.branchedBody(exit)

	return target != nil && target != loop && spans(target, loop.Pos()) && !bf.restartsEndless(stmt, exit)
}

// branchedBody returns the body of the statement whose current pass branch
// cuts short: the labeled statement for a continue or break with a label, or
// else the innermost loop holding a continue. A break with no label returns
// nil, since breakTarget resolves it to the innermost loop, switch, or select.
func (bf *bareReceiveFacts) branchedBody(branch *ast.BranchStmt) *ast.BlockStmt {
	if branch.Label != nil && (branch.Tok == token.CONTINUE || branch.Tok == token.BREAK) {
		return bf.labeledBodies[bf.info.Uses[branch.Label]]
	}

	if branch.Tok != token.CONTINUE {
		return nil
	}

	return innermostSpanning(bf.loopBodies, branch.Pos())
}

// leavesLoop reports whether stmt, sitting inside loop, ends loop's pass
// whenever it runs: a return, a break whose innermost breakable statement is
// loop, or a labeled break of loop or a statement holding it. A break of an
// inner loop, switch, or select goes on in loop.
func (bf *bareReceiveFacts) leavesLoop(stmt ast.Stmt, loop *ast.BlockStmt) bool {
	switch typed := stmt.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.BranchStmt:
		if typed.Tok != token.BREAK {
			return false
		}

		if typed.Label == nil {
			return innermostSpanning(bf.breakables, typed.Pos()) == loop
		}

		target := bf.branchedBody(typed)

		return target != nil && spans(target, loop.Pos())
	}

	return false
}

// reportBareReceives reports each bare receive from a local channel that a
// path reaches with the channel unfired and a started goroutine's result
// unread.
func reportBareReceives(pass *analysis.Pass, facts *bareReceiveFacts) {
	for _, recv := range facts.receives {
		if !recv.bare || !facts.locals[recv.obj] {
			continue
		}

		started, result := facts.unreadAtWait(recv)
		if result == nil {
			continue
		}

		// The receive's own expression is in scope where the select would go,
		// while recv.obj can be a copy's source that a nearer declaration hides.
		waited := types.ExprString(facts.operands[recv.pos])
		visible := visibleAt(pass.Pkg, result, recv.pos)

		switch {
		// A wait on the result's own variable is reported only when that
		// variable holds a new channel by then, so a select on it would wait
		// on the new channel too.
		case result == recv.obj || result == recv.named:
			pass.Reportf(recv.pos,
				"bare receive from %[1]s can block until the test times out, since the goroutine sends on the channel %[2]s held before it was replaced; save that channel in another variable before replacing %[2]s and receive from it",
				waited, result.Name())
		case facts.mayReplaceResult(started, result, recv):
			pass.Reportf(recv.pos,
				"bare receive from %[1]s can block until the test times out if the goroutine ends first, because %[2]s can hold a different channel by the time of the receive; save the channel %[2]s held at launch and select on it and %[1]s%[3]s",
				waited, result.Name(), receiveNote(result))
		// A select needs a name for the result's channel at the receive, which
		// the result's own name is not where its scope has ended.
		case visible == nil:
			pass.Reportf(recv.pos,
				"bare receive from %[1]s can block until the test times out if the goroutine that sends on %[2]s ends first; %[2]s is out of scope here, so keep its channel in a variable this receive can see and select on that variable and %[1]s%[3]s",
				waited, result.Name(), receiveNote(result))
		// A select naming the result where another declaration hides it would
		// read that declaration instead, and could still hang.
		case visible != result:
			pass.Reportf(recv.pos,
				"bare receive from %[1]s can block until the test times out if the goroutine that sends on an outer %[2]s ends first; another declaration hides that %[2]s here, so save it under a new name before that declaration and select on the new name and %[1]s%[3]s",
				waited, result.Name(), receiveNote(result))
		default:
			pass.Reportf(recv.pos,
				"bare receive from %s can block until the test times out if the goroutine that sends on %s ends first; receive both in one select%s",
				waited, result.Name(), receiveNote(result))
		}
	}
}

// visibleAt returns the object result's name finds at pos: result itself,
// another declaration that hides it, or nil where result is out of scope,
// including past the end of its declaring scope, where the name can find an
// outer declaration that cannot hide it. An unknown scope returns result, so
// the plain advice stands.
func visibleAt(pkg *types.Package, result types.Object, pos token.Pos) types.Object {
	scope := pkg.Scope().Innermost(pos)
	if scope == nil {
		return result
	}

	if declared := result.Parent(); declared != nil && !declared.Contains(pos) {
		return nil
	}

	_, found := scope.LookupParent(result.Name(), pos)

	return found
}

// receiveNote returns the advice a result Go cannot receive from needs, since
// the select the diagnostic asks for would not compile. A type parameter's
// result permits a receive only when every channel its type set admits does,
// so C ~chan error | ~chan<- error needs the advice too. A result the test can
// receive from needs none.
func receiveNote(result types.Object) string {
	if onlyChannels(result.Type(), permitsReceive) {
		return ""
	}

	return "; Go rejects a receive from " + result.Name() + ", so keep a receive-capable channel for the result to select on"
}

// zeroVars returns the variables stmt declares when it is a var declaration
// that gives them no value, so each starts as its type's zero value.
func zeroVars(stmt ast.Stmt, info *types.Info) []types.Object {
	decl, isDecl := stmt.(*ast.DeclStmt)
	if !isDecl {
		return nil
	}

	gen, isGen := decl.Decl.(*ast.GenDecl)
	if !isGen || gen.Tok != token.VAR {
		return nil
	}

	var vars []types.Object

	for _, spec := range gen.Specs {
		if value, isValue := spec.(*ast.ValueSpec); isValue && len(value.Values) == 0 {
			vars = append(vars, objectsOf(value.Names, info)...)
		}
	}

	return vars
}

// objectsOf returns the variables names declare. It skips a blank name, which
// info.Defs still records an object for though no code can refer to it.
func objectsOf(names []*ast.Ident, info *types.Info) []types.Object {
	var vars []types.Object

	for _, name := range names {
		if obj := info.Defs[name]; obj != nil && name.Name != "_" {
			vars = append(vars, obj)
		}
	}

	return vars
}

// pointerVar returns the pointer variable expr refers to, or nil. It reads
// info.Uses, so an identifier that declares the pointer gives nil.
func pointerVar(expr ast.Expr, info *types.Info) types.Object {
	ident, isIdent := ast.Unparen(expr).(*ast.Ident)
	if !isIdent {
		return nil
	}

	source, isVar := info.Uses[ident].(*types.Var)
	if !isVar {
		return nil
	}

	if _, isPointer := source.Type().Underlying().(*types.Pointer); !isPointer {
		return nil
	}

	return source
}

// chanVar returns the channel variable expr names through any channel
// conversion, or nil.
func chanVar(expr ast.Expr, info *types.Info) types.Object {
	ident, isIdent := unconvertChan(expr, info).(*ast.Ident)
	if !isIdent {
		return nil
	}

	source, isVar := info.Uses[ident].(*types.Var)
	if !isVar {
		return nil
	}

	if !onlyChannels(source.Type(), anyChan) {
		return nil
	}

	return source
}

// unconvertChan strips parentheses and conversions to a channel type from
// expr. The spec says such a conversion changes only the type, so
// (<-chan error)(done) still holds done's channel and a converted make still
// makes a new one. A type parameter whose constraint's type set holds only
// channel types counts too, even one built by intersecting several unions.
func unconvertChan(expr ast.Expr, info *types.Info) ast.Expr {
	for {
		call, isCall := ast.Unparen(expr).(*ast.CallExpr)
		if !isCall || len(call.Args) != 1 || !info.Types[call.Fun].IsType() {
			return ast.Unparen(expr)
		}

		if !onlyChannels(info.Types[call.Fun].Type, anyChan) {
			return ast.Unparen(expr)
		}

		expr = call.Args[0]
	}
}

// onlyChannels reports whether typ's type set has members and every one is a
// channel that accept approves. any or io.Reader bound no term list, so they
// admit other types.
func onlyChannels(typ types.Type, accept func(*types.Chan) bool) bool {
	set := typeTerms(typ, map[types.Type]termSet{})

	return set.bounded && len(set.terms) > 0 && !slices.ContainsFunc(set.terms, func(term *types.Term) bool {
		ch, isChan := term.Type().Underlying().(*types.Chan)

		return !isChan || !accept(ch)
	})
}

// termSet holds the terms whose type sets together make a type set, with
// bounded false when no term list bounds it, as with any, io.Reader, or a
// union holding any.
type termSet struct {
	terms   []*types.Term
	bounded bool
}

// typeTerms returns typ's term set. A type parameter's underlying type is its
// constraint's interface, so the interface case reads constraints too. memo
// holds each set already computed, because a constraint embedded twice in
// each of a chain of interfaces would otherwise double the work per link.
// Sets in memo are shared, so callers never modify their terms.
func typeTerms(typ types.Type, memo map[types.Type]termSet) termSet {
	if set, seen := memo[typ]; seen {
		return set
	}

	var set termSet

	switch underlying := typ.Underlying().(type) {
	case *types.Union:
		set = unionTerms(underlying, memo)
	case *types.Interface:
		set = interfaceTerms(underlying, memo)
	default:
		set = termSet{terms: []*types.Term{types.NewTerm(false, typ)}, bounded: true}
	}

	memo[typ] = set

	return set
}

// unionTerms expands a term that names an interface, such as a named
// constraint, into that interface's terms, since a union admits the types of
// all its terms.
func unionTerms(union *types.Union, memo map[types.Type]termSet) termSet {
	var terms []*types.Term

	for term := range union.Terms() {
		if term.Tilde() {
			terms = append(terms, term)

			continue
		}

		expanded := typeTerms(term.Type(), memo)
		if !expanded.bounded {
			return termSet{}
		}

		terms = append(terms, expanded.terms...)
	}

	return termSet{terms: distinctTerms(terms), bounded: true}
}

// interfaceTerms intersects the terms of iface's elements, because the spec
// defines an interface's type set as the intersection of its elements' type
// sets. An unbounded element, such as a method list, only narrows the set
// the others bound, so it is skipped, except that comparable drops the terms
// that are not strictly comparable, as go/types does.
func interfaceTerms(iface *types.Interface, memo map[types.Type]termSet) termSet {
	var (
		set             termSet
		wantsComparable bool
	)

	for embedded := range iface.EmbeddedTypes() {
		element := typeTerms(embedded, memo)

		switch {
		case !element.bounded:
			wantsComparable = wantsComparable || demandsComparable(embedded)
		case !set.bounded:
			set = element
		default:
			set.terms = distinctTerms(append(coveredTerms(set.terms, element.terms), coveredTerms(element.terms, set.terms)...))
		}
	}

	if set.bounded && wantsComparable {
		set.terms = strictlyComparable(set.terms)
	}

	return set
}

// demandsComparable reports whether typ is an interface that bounds no term
// list but still admits only comparable types, as comparable does.
func demandsComparable(typ types.Type) bool {
	iface, isIface := typ.Underlying().(*types.Interface)

	return isIface && iface.IsComparable()
}

// strictlyComparable keeps the terms whose types are strictly comparable.
// types.Implements checks comparable that way, so a struct holding an
// interface field is dropped, while types.Comparable would keep it.
func strictlyComparable(terms []*types.Term) []*types.Term {
	comparableIface, _ := types.Universe.Lookup("comparable").Type().Underlying().(*types.Interface)

	return slices.DeleteFunc(slices.Clone(terms), func(term *types.Term) bool {
		return !types.Implements(term.Type(), comparableIface)
	})
}

// distinctTerms drops each term an earlier kept term covers, so a constraint
// that two elements share leaves one copy of its terms instead of two.
func distinctTerms(terms []*types.Term) []*types.Term {
	var kept []*types.Term

	for _, term := range terms {
		if !slices.ContainsFunc(kept, func(wide *types.Term) bool { return termCovers(wide, term) }) {
			kept = append(kept, term)
		}
	}

	return kept
}

// coveredTerms keeps the terms that some term in by covers. Two terms' type
// sets are either disjoint or nested, so the intersection of two term lists
// is the terms of each that the other covers.
func coveredTerms(terms, by []*types.Term) []*types.Term {
	return slices.DeleteFunc(slices.Clone(terms), func(narrow *types.Term) bool {
		return !slices.ContainsFunc(by, func(wide *types.Term) bool {
			return termCovers(wide, narrow)
		})
	})
}

// termCovers reports whether wide's type set holds narrow's. A ~T admits every
// type whose underlying type is T, and T is always an underlying type, so one
// comparison also handles ~T against ~U.
func termCovers(wide, narrow *types.Term) bool {
	if wide.Tilde() {
		return types.Identical(wide.Type(), narrow.Type().Underlying())
	}

	return !narrow.Tilde() && types.Identical(wide.Type(), narrow.Type())
}

// anyChan approves every channel, for onlyChannels callers that only need typ
// to hold a channel.
func anyChan(*types.Chan) bool { return true }

// permitsReceive reports whether code holding ch can receive from it, which
// a send-only type rules out.
func permitsReceive(ch *types.Chan) bool { return ch.Dir() != types.SendOnly }

// forPassStart skips the init statement because it runs only on entry.
func forPassStart(stmt *ast.ForStmt) token.Pos {
	if stmt.Init != nil {
		return stmt.Init.End()
	}

	return stmt.For
}

// derefPointer returns the variable p when expr is *p, looking through channel
// conversions, or nil.
func derefPointer(expr ast.Expr, info *types.Info) types.Object {
	star, isStar := unconvertChan(expr, info).(*ast.StarExpr)
	if !isStar {
		return nil
	}

	return info.Uses[identOf(ast.Unparen(star.X))]
}

// tookArg reports whether a goroutine's send or close took its channel from a
// go statement argument: reached resolved held, a parameter, to the argument
// resolved, or saved is the argument a save of that parameter took.
func tookArg(resolved, held, saved types.Object) bool {
	return resolved != held || saved != nil
}

// assignedValues returns the targets and values of an assignment or a var
// declaration, or nil for any other node.
func assignedValues(node ast.Node) ([]ast.Expr, []ast.Expr) {
	switch typed := node.(type) {
	case *ast.AssignStmt:
		return typed.Lhs, typed.Rhs
	case *ast.ValueSpec:
		names := make([]ast.Expr, len(typed.Names))
		for index, name := range typed.Names {
			names[index] = name
		}

		return names, typed.Values
	}

	return nil, nil
}

// isBuiltinCall reports whether call calls the predeclared function name, so a
// local that shadows the name does not match.
func isBuiltinCall(call *ast.CallExpr, info *types.Info, name string) bool {
	builtin, isBuiltin := typeutil.Callee(info, call).(*types.Builtin)

	return isBuiltin && builtin.Name() == name
}

// innermostSpanning returns the last of bodies holding pos, or nil. Bodies are
// recorded outermost first, so that one is the innermost.
func innermostSpanning(bodies []*ast.BlockStmt, pos token.Pos) *ast.BlockStmt {
	var innermost *ast.BlockStmt

	for _, body := range bodies {
		if spans(body, pos) {
			innermost = body
		}
	}

	return innermost
}

// stmtList returns the statements node holds directly when it is a block or
// a switch or select case, or nil.
func stmtList(node ast.Node) []ast.Stmt {
	switch typed := node.(type) {
	case *ast.BlockStmt:
		return typed.List
	case *ast.CaseClause:
		return typed.Body
	case *ast.CommClause:
		return typed.Body
	}

	return nil
}

// reachedThrough reports whether a pass of loop reaches pos only through stmt:
// pos sits in stmt, whose cases are checked on their own, or after stmt when
// stmt is a statement of loop's own list and so runs on every pass.
func reachedThrough(stmt *ast.SelectStmt, loop *ast.BlockStmt, pos token.Pos) bool {
	return spans(stmt, pos) || (pos >= stmt.End() && slices.Contains(loop.List, ast.Stmt(stmt)))
}

// breakableBody returns the body of node when a break can end it, as a loop,
// a switch, or a select, or nil.
func breakableBody(node ast.Node) *ast.BlockStmt {
	switch typed := node.(type) {
	case *ast.ForStmt:
		return typed.Body
	case *ast.RangeStmt:
		return typed.Body
	case *ast.SwitchStmt:
		return typed.Body
	case *ast.TypeSwitchStmt:
		return typed.Body
	case *ast.SelectStmt:
		return typed.Body
	}

	return nil
}

// otherCaseColons returns the colon of each case except the one at index
// picked. The colon stands for the point where that case's body starts.
func otherCaseColons(stmt *ast.SelectStmt, picked int) []token.Pos {
	var colons []token.Pos

	for index, clause := range stmt.Body.List {
		if comm, isComm := clause.(*ast.CommClause); isComm && index != picked {
			colons = append(colons, comm.Colon)
		}
	}

	return colons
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

// spans treats the end as exclusive, matching how go/ast defines a node's
// End.
func spans(node ast.Node, pos token.Pos) bool {
	return node.Pos() <= pos && pos < node.End()
}

// inStoredLiteral reports whether pos sits in a function literal within scope
// that no call runs where it is written, such as one stored or passed as an
// argument. Go runs that literal whenever its value is called, so
// source order says nothing about when pos runs. A go or defer statement calls
// its literal where it is written.
func inStoredLiteral(scope ast.Node, pos token.Pos) bool {
	called := map[*ast.FuncLit]bool{}

	var stored bool

	ast.Inspect(scope, func(node ast.Node) bool {
		if stored || node == nil || !spans(node, pos) {
			return false
		}

		switch typed := node.(type) {
		case *ast.CallExpr:
			if lit, isLit := ast.Unparen(typed.Fun).(*ast.FuncLit); isLit {
				called[lit] = true
			}
		case *ast.FuncLit:
			stored = !called[typed]
		}

		return !stored
	})

	return stored
}

// deferredCall is the body of a function literal a defer statement calls and
// runAt, the end of the function body holding that defer statement, since Go
// runs the literal only as that function returns. returnsAt is the closing
// parenthesis of a call that invokes that function where it is written, or
// token.NoPos when nothing does.
type deferredCall struct {
	body      *ast.BlockStmt
	runAt     token.Pos
	returnsAt token.Pos
}

// deferredBodies returns each function literal a defer statement in body
// calls, nested function literals included, outermost first.
func deferredBodies(body *ast.BlockStmt) []deferredCall {
	var calls []deferredCall

	// ast.Inspect visits a function literal before the statements inside it, so
	// the last body here holding a defer statement is the one it returns from.
	// It visits a defer or go statement before its call, and a call before the
	// literal it calls, so both maps are filled before a lookup needs them.
	funcBodies := []*ast.BlockStmt{body}
	scheduled := map[*ast.CallExpr]bool{}
	invoked := map[*ast.BlockStmt]token.Pos{}

	ast.Inspect(body, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.FuncLit:
			funcBodies = append(funcBodies, typed.Body)
		case *ast.GoStmt:
			scheduled[typed.Call] = true
		case *ast.CallExpr:
			if lit, isLit := ast.Unparen(typed.Fun).(*ast.FuncLit); isLit && !scheduled[typed] {
				invoked[lit.Body] = typed.Rparen
			}
		case *ast.DeferStmt:
			scheduled[typed.Call] = true

			if lit, isLit := ast.Unparen(typed.Call.Fun).(*ast.FuncLit); isLit {
				holder := innermostSpanning(funcBodies, typed.Pos())
				calls = append(calls, deferredCall{body: lit.Body, runAt: holder.End(), returnsAt: invoked[holder]})
			}
		}

		return true
	})

	return calls
}

// launchedLiteral is the body of a function literal a go statement calls and
// launchAt, where that go statement starts it. waits lists the receives after
// that go statement that only the literal can end.
type launchedLiteral struct {
	body     *ast.BlockStmt
	waits    []childWait
	launchAt token.Pos
}

// childWait is a receive the parent runs after launching a child, on a channel
// only that child fires on, so code past it runs after one of fires. after is
// where the receive returns, and until is the first point code can reach
// without it: the end of the go statement's list, or a label a goto reaches.
type childWait struct {
	fires []childFire
	after token.Pos
	until token.Pos
}

// childFire is where a child closes or sends on a channel its parent waits
// on. Go runs a close the child defers directly as the deferring function
// returns, so at is that function's closing brace, and ahead lists the
// literals that function defers after the close in the same call, which Go
// runs first.
type childFire struct {
	ahead []*ast.BlockStmt
	at    token.Pos
}

// gotoJump is where a goto statement sits and the label it jumps to.
type gotoJump struct {
	at    token.Pos
	label token.Pos
}

// launchedLiterals returns each function literal a go statement in body
// calls, nested function literals included. ast.Inspect reaches a statement
// list before the go statements in it, so waits is filled before the GoStmt
// check reads it. A go statement outside a list, such as a labeled one, gets
// no waits. deferred is what deferredBodies returns for body.
func launchedLiterals(body *ast.BlockStmt, deferred []deferredCall, info *types.Info) []launchedLiteral {
	var launched []launchedLiteral

	scan := waitScan{body: body, info: info, deferred: deferred, jumps: gotoJumps(body, info), loops: loopsIn(body, info)}
	waits := map[*ast.GoStmt][]childWait{}

	ast.Inspect(body, func(node ast.Node) bool {
		list := stmtList(node)
		for index, stmt := range list {
			if goStmt, isGo := stmt.(*ast.GoStmt); isGo {
				waits[goStmt] = scan.childWaits(goStmt, list[index+1:])
			}
		}

		goStmt, isGo := node.(*ast.GoStmt)
		if !isGo {
			return true
		}

		if lit, isLit := ast.Unparen(goStmt.Call.Fun).(*ast.FuncLit); isLit {
			launched = append(launched, launchedLiteral{body: lit.Body, launchAt: goStmt.Pos(), waits: waits[goStmt]})
		}

		return true
	})

	return launched
}

// gotoJumps returns each goto in body, nested function literals included.
func gotoJumps(body *ast.BlockStmt, info *types.Info) []gotoJump {
	var jumps []gotoJump

	ast.Inspect(body, func(node ast.Node) bool {
		if branch, isBranch := node.(*ast.BranchStmt); isBranch && branch.Tok == token.GOTO {
			jumps = append(jumps, gotoJump{at: branch.Pos(), label: info.Uses[branch.Label].Pos()})
		}

		return true
	})

	return jumps
}

// waitScan looks for child waits in body, the function literal
// launchedLiterals searches, with the literals body defers, its gotos, and its
// loops.
type waitScan struct {
	body     *ast.BlockStmt
	info     *types.Info
	deferred []deferredCall
	jumps    []gotoJump
	loops    []*ast.BlockStmt
}

// childWaits returns the waits among rest, the statements after goStmt in its
// list, on channels only goStmt's literal closes or sends on. A channel the
// literal never fires on, such as one time.After returns, can end the wait
// before the literal runs, so it gives no wait.
func (scan *waitScan) childWaits(goStmt *ast.GoStmt, rest []ast.Stmt) []childWait {
	lit, isLit := ast.Unparen(goStmt.Call.Fun).(*ast.FuncLit)
	if !isLit {
		return nil
	}

	var waits []childWait

	for _, stmt := range rest {
		receive := stmtReceive(stmt)
		if receive == nil {
			continue
		}

		if fires, onlyChild := scan.childFires(lit.Body, receive); onlyChild && len(fires) > 0 {
			waits = append(waits, childWait{fires: fires, after: stmt.End(), until: scan.waitedUntil(stmt.End(), rest[len(rest)-1].End())})
		}
	}

	return waits
}

// waitedUntil returns the first point from after up to end that code can
// reach without running the statement ending at after. A goto from before
// after skips that statement, and a goto from that landing or past it carries
// the skip back to its own label, so the landing moves back until no goto
// reaches earlier.
func (scan *waitScan) waitedUntil(after, end token.Pos) token.Pos {
	until := end

	for {
		next := scan.landing(after, until)
		if next == until {
			return until
		}

		until = next
	}
}

// landing returns the first label from after up to until that a goto before
// after or from until on jumps to, or until when there is none.
func (scan *waitScan) landing(after, until token.Pos) token.Pos {
	first := until

	for _, jump := range scan.jumps {
		if (jump.at < after || jump.at >= until) && after <= jump.label {
			first = min(first, jump.label)
		}
	}

	return first
}

// childFires returns where child closes or sends on the channel variable
// receive reads, and whether only those can end the wait. A channel from
// elsewhere can already be closed or hold a value, so body must declare the
// variable with make, which also shows every reference: an alias,
// reassignment, or other receive or fire rules the wait out.
func (scan *waitScan) childFires(child *ast.BlockStmt, receive *ast.UnaryExpr) ([]childFire, bool) {
	operand := ast.Unparen(receive.X)

	waited, isIdent := identObject(operand, scan.info)
	if !isIdent || !spans(scan.body, waited.Pos()) {
		return nil, false
	}

	fireAt := scan.firesIn(child)

	var (
		fires []childFire
		made  bool
	)

	onlyChild := true

	ast.Inspect(scan.body, func(node ast.Node) bool {
		made = made || scan.makes(node, waited)

		ident, isIdent := node.(*ast.Ident)
		if !isIdent || scan.info.Uses[ident] != waited || ident == operand {
			return true
		}

		fire, fired := fireAt[ident]
		if !fired {
			onlyChild = false

			return false
		}

		fires = append(fires, fire)

		return true
	})

	return fires, onlyChild && made
}

// makes reports whether node gives waited a new channel from make. Any later
// write to waited is a reference childFires rejects, so this only has to
// recognize the declaration.
func (scan *waitScan) makes(node ast.Node, waited types.Object) bool {
	targets, values := assignedValues(node)
	if len(targets) != len(values) {
		return false
	}

	for index, target := range targets {
		obj, _ := identObject(target, scan.info)
		call, isCall := unconvertChan(values[index], scan.info).(*ast.CallExpr)

		if obj == waited && isCall && isBuiltinCall(call, scan.info, "make") {
			return true
		}
	}

	return false
}

// firesIn maps the identifier each close or send in child names to where
// that fire runs. ast.Inspect reaches a function literal before the defer
// statements in it and a defer statement before its call, so the deferring
// function and the deferred placement are both recorded before a lookup.
func (scan *waitScan) firesIn(child *ast.BlockStmt) map[*ast.Ident]childFire {
	fireAt := map[*ast.Ident]childFire{}
	funcBodies := []*ast.BlockStmt{child}
	deferredAt := map[ast.Node]childFire{}

	ast.Inspect(child, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.FuncLit:
			funcBodies = append(funcBodies, typed.Body)
		case *ast.DeferStmt:
			deferredAt[typed.Call] = scan.deferredFire(typed, innermostSpanning(funcBodies, typed.Pos()))
		}

		operand := fireOperand(node, scan.info)
		if operand == nil {
			return true
		}

		fire, isDeferred := deferredAt[node]
		if !isDeferred {
			fire = childFire{at: node.Pos()}
		}

		fireAt[operand] = fire

		return true
	})

	return fireAt
}

// deferredFire places a close deferStmt calls directly, which Go runs as
// holder, the body of the function deferring it, returns. Go runs one call's
// deferred calls last first, so a literal deferred after the close in the same
// call, which followsInCall checks, runs ahead of it.
func (scan *waitScan) deferredFire(deferStmt *ast.DeferStmt, holder *ast.BlockStmt) childFire {
	fire := childFire{at: holder.Rbrace}

	for _, call := range scan.deferred {
		if call.runAt == holder.End() && scan.followsInCall(holder, deferStmt, call.body.Pos()) {
			fire.ahead = append(fire.ahead, call.body)
		}
	}

	return fire
}

// followsInCall reports whether every call of holder that reaches later has
// run deferStmt first and will not run it again. A loop or goto outside
// holder makes a new call, so it changes neither. Gotos that reach later
// without passing deferStmt skip it, and a loop or goto in holder back to
// deferStmt from later repeats it.
func (scan *waitScan) followsInCall(holder *ast.BlockStmt, deferStmt *ast.DeferStmt, later token.Pos) bool {
	first := deferStmt.Pos()

	inLoop := slices.ContainsFunc(scan.loops, func(loop *ast.BlockStmt) bool {
		return spans(holder, loop.Pos()) && spans(loop, first) && spans(loop, later)
	})
	repeats := slices.ContainsFunc(scan.jumps, func(jump gotoJump) bool {
		return spans(holder, jump.at) && jump.label <= first && first < jump.at
	})
	until := scan.waitedUntil(deferStmt.End(), listEnd(holder, first))

	return deferStmt.End() <= later && later < until && !inLoop && !repeats
}

// listEnd returns the end of the innermost statement list in holder with a
// statement holding pos. A block standing as a statement of its own, labeled
// or not, adds no branch, since code entering it runs through it into the
// statements after it, so its list is passed over for the one holding it.
func listEnd(holder *ast.BlockStmt, pos token.Pos) token.Pos {
	end := holder.End()

	ast.PreorderStack(holder, nil, func(node ast.Node, stack []ast.Node) bool {
		if _, isBlock := node.(*ast.BlockStmt); isBlock && len(stack) > 0 {
			parent := stack[len(stack)-1]
			if _, labeled := parent.(*ast.LabeledStmt); labeled || stmtList(parent) != nil {
				return spans(node, pos)
			}
		}

		list := stmtList(node)
		if len(list) > 0 && list[0].Pos() <= pos && pos < list[len(list)-1].End() {
			end = list[len(list)-1].End()
		}

		return spans(node, pos)
	})

	return end
}

// fireOperand returns the identifier node closes or sends on, when node is a
// builtin close or a send on a plain identifier.
func fireOperand(node ast.Node, info *types.Info) *ast.Ident {
	channel := sentArg(node)
	if channel == nil {
		channel = closedArg(node, info)
	}

	ident, _ := ast.Unparen(channel).(*ast.Ident)

	return ident
}

// addressRunsFirst reports whether an address taken at addressedAt can
// redirect a parameter before a use at usedAt, on this or a later loop pass.
// A child goroutine runs alongside its parent, so a use inside one can follow
// an address the parent takes after launching it, unless the parent waits for
// a fire the child makes only after the use.
func addressRunsFirst(children []launchedLiteral, addressedAt, usedAt token.Pos, runsFirst func(writtenAt, firesAt token.Pos) (bool, bool)) bool {
	firesFirst := func(fire childFire) bool {
		if slices.ContainsFunc(fire.ahead, func(body *ast.BlockStmt) bool { return spans(body, usedAt) }) {
			return false
		}

		samePass, laterPass := runsFirst(fire.at, usedAt)

		return samePass || laterPass
	}

	waitedOn := func(wait childWait) bool {
		return wait.after <= addressedAt && addressedAt < wait.until && !slices.ContainsFunc(wait.fires, firesFirst)
	}

	launchedFirst := func(child launchedLiteral) bool {
		if !spans(child.body, usedAt) || spans(child.body, addressedAt) {
			return false
		}

		samePass, laterPass := runsFirst(child.launchAt, addressedAt)

		// A use in a literal the child stores or passes, or in a goroutine the
		// child starts, can run after the fire the parent waits for, so that
		// wait gives it no exemption.
		ownUse := !inStoredLiteral(child.body, usedAt) && !startedBy(children, child, usedAt)
		if samePass && ownUse && slices.ContainsFunc(child.waits, waitedOn) {
			return false
		}

		return samePass || laterPass
	}

	samePass, laterPass := runsFirst(addressedAt, usedAt)

	return samePass || laterPass || slices.ContainsFunc(children, launchedFirst)
}

// startedBy reports whether pos sits in a goroutine that child, one of
// children, starts itself. That goroutine runs on its own schedule, so it can
// still be waiting after every fire in child's own code.
func startedBy(children []launchedLiteral, child launchedLiteral, pos token.Pos) bool {
	return slices.ContainsFunc(children, func(nested launchedLiteral) bool {
		return nested.body != child.body && spans(child.body, nested.launchAt) && spans(nested.body, pos)
	})
}

// deferredAhead reports whether pos sits in a literal that the function
// deferring later deferred ahead of it, so Go runs that literal after later
// returns. A shared runAt marks the same deferring function, and source order
// stands for the order the defer statements ran.
func deferredAhead(deferred []deferredCall, later *deferredCall, pos token.Pos) bool {
	return slices.ContainsFunc(deferred, func(call deferredCall) bool {
		return call.runAt == later.runAt && call.body.Pos() < later.body.Pos() && spans(call.body, pos)
	})
}

// innermostDeferred returns the last of deferred whose body holds pos, or nil.
// deferredBodies records them outermost first, so that one is the innermost.
func innermostDeferred(deferred []deferredCall, pos token.Pos) *deferredCall {
	var innermost *deferredCall

	for index := range deferred {
		if spans(deferred[index].body, pos) {
			innermost = &deferred[index]
		}
	}

	return innermost
}

// outermostDeferredIn returns the first of deferred whose body holds pos and
// sits inside outer's body, or anywhere when outer is nil. The outermost one
// decides when pos runs, since the literals nested in it run before it returns.
func outermostDeferredIn(deferred []deferredCall, outer *deferredCall, pos token.Pos) *deferredCall {
	for index := range deferred {
		call := &deferred[index]
		inside := outer == nil || (call != outer && spans(outer.body, call.body.Pos()))

		if inside && spans(call.body, pos) {
			return call
		}
	}

	return nil
}

// postEnds maps each for loop post statement in body, nested function
// literals included, to the end of its loop's body, where Go runs it.
func postEnds(body *ast.BlockStmt) map[ast.Stmt]token.Pos {
	ends := map[ast.Stmt]token.Pos{}

	ast.Inspect(body, func(node ast.Node) bool {
		if loop, isFor := node.(*ast.ForStmt); isFor && loop.Post != nil {
			ends[loop.Post] = loop.Body.End()
		}

		return true
	})

	return ends
}

// selectsIn returns each select statement in body, nested function literals
// included.
func selectsIn(body *ast.BlockStmt) []*ast.SelectStmt {
	var selects []*ast.SelectStmt

	ast.Inspect(body, func(node ast.Node) bool {
		if sel, isSelect := node.(*ast.SelectStmt); isSelect {
			selects = append(selects, sel)
		}

		return true
	})

	return selects
}

// siblingCases returns the select among selects that holds writtenAt and
// firesAt in different cases, with the index of the case holding writtenAt,
// or nil when no select splits them that way.
func siblingCases(selects []*ast.SelectStmt, writtenAt, firesAt token.Pos) (*ast.SelectStmt, int) {
	for _, sel := range selects {
		picked := pickedCase(sel, writtenAt)
		if picked >= 0 && spans(sel, firesAt) && pickedCase(sel, firesAt) != picked {
			return sel, picked
		}
	}

	return nil, -1
}

// firesAboveWrite reports whether a statement list in loop holds a send or
// expression statement at runsAt above the statement holding writtenAt, so a
// pass reaches the write only after the fire.
func firesAboveWrite(loop *ast.BlockStmt, writtenAt, runsAt token.Pos) bool {
	var above bool

	ast.Inspect(loop, func(node ast.Node) bool {
		if _, isLit := node.(*ast.FuncLit); isLit || above {
			return false
		}

		list := stmtList(node)
		write := slices.IndexFunc(list, func(stmt ast.Stmt) bool { return spans(stmt, writtenAt) })
		above = write > 0 && plainStmtAt(list[:write], runsAt)

		return true
	})

	return above
}

// plainStmtAt reports whether list holds a send or expression statement at
// pos, which a run of the list reaches before any statement below it.
func plainStmtAt(list []ast.Stmt, pos token.Pos) bool {
	return slices.ContainsFunc(list, func(stmt ast.Stmt) bool {
		switch stmt.(type) {
		case *ast.SendStmt, *ast.ExprStmt:
			return stmt.Pos() == pos
		}

		return false
	})
}

// loopsIn returns the body of each for and range loop in body, nested
// function literals included, outer loops ahead of the loops they hold. It
// leaves out a range over a constant of one or less, which runs its body once
// at most, so nothing in it comes back on a later pass.
func loopsIn(body *ast.BlockStmt, info *types.Info) []*ast.BlockStmt {
	var loops []*ast.BlockStmt

	ast.Inspect(body, func(node ast.Node) bool {
		if ranged, isRange := node.(*ast.RangeStmt); isRange && rangesOnceAtMost(ranged, info) {
			return true
		}

		switch typed := node.(type) {
		case *ast.ForStmt:
			loops = append(loops, typed.Body)
		case *ast.RangeStmt:
			loops = append(loops, typed.Body)
		}

		return true
	})

	return loops
}

// labeledBreakTarget returns the statement in body that stmt breaks when stmt
// is a break naming a label, or nil. The test body's label facts skip function
// literals, so this looks the label up in body itself.
func labeledBreakTarget(body *ast.BlockStmt, stmt ast.Stmt, info *types.Info) ast.Stmt {
	branch, isBranch := stmt.(*ast.BranchStmt)
	if !isBranch || branch.Tok != token.BREAK || branch.Label == nil {
		return nil
	}

	var target ast.Stmt

	ast.Inspect(body, func(node ast.Node) bool {
		if labeled, isLabeled := node.(*ast.LabeledStmt); isLabeled && info.Defs[labeled.Label] == info.Uses[branch.Label] {
			target = labeled.Stmt
		}

		return target == nil
	})

	return target
}

// selectBreaks maps each select in body, nested function literals included,
// to where the breaks that end it sit: a break naming the select's label, or
// one with no label whose innermost loop, switch, or select is that select.
func selectBreaks(body *ast.BlockStmt, info *types.Info) map[*ast.SelectStmt][]token.Pos {
	exits := map[*ast.SelectStmt][]token.Pos{}
	selects := map[*ast.BlockStmt]*ast.SelectStmt{}
	labeled := map[types.Object]*ast.SelectStmt{}

	// ast.Inspect visits a statement before the statements inside it, so the
	// last body here holding a break is the innermost one, and a label is
	// recorded before any break that names it.
	var breakables []*ast.BlockStmt

	ast.Inspect(body, func(node ast.Node) bool {
		if found := breakableBody(node); found != nil {
			breakables = append(breakables, found)
		}

		switch typed := node.(type) {
		case *ast.SelectStmt:
			selects[typed.Body] = typed
		case *ast.LabeledStmt:
			if sel, isSelect := typed.Stmt.(*ast.SelectStmt); isSelect {
				labeled[info.Defs[typed.Label]] = sel
			}
		case *ast.BranchStmt:
			if typed.Tok != token.BREAK {
				return true
			}

			target := selects[innermostSpanning(breakables, typed.Pos())]
			if typed.Label != nil {
				target = labeled[info.Uses[typed.Label]]
			}

			if target != nil {
				exits[target] = append(exits[target], typed.Pos())
			}
		}

		return true
	})

	return exits
}

// effectIn returns where code written at pos runs given posts from postEnds:
// after the loop body for code in a post statement, or else pos. Taking the
// latest end keeps map order out of it, since a post nested in another runs
// after the outer loop's body too.
func effectIn(posts map[ast.Stmt]token.Pos, pos token.Pos) token.Pos {
	runsAt := pos

	for post, end := range posts {
		if spans(post, pos) {
			runsAt = max(runsAt, end)
		}
	}

	return runsAt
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
// that comes first. It skips unevaluated calls, as collectBodyFacts does, so
// a close inside unsafe.Sizeof(func() int { ... }()) never counts.
func inspectBounded(body *ast.BlockStmt, bound token.Pos, info *types.Info, visit func(node ast.Node, bound token.Pos)) {
	bound = min(bound, ownFirstReturn(body))

	ast.Inspect(body, func(node ast.Node) bool {
		if unevaluatedCall(node, info) {
			return false
		}

		if nested, isLit := node.(*ast.FuncLit); isLit {
			inspectBounded(nested.Body, bound, info, visit)

			return false
		}

		visit(node, bound)

		return true
	})
}

// unevaluatedCall reports whether node is a call whose operands never run: a
// call the spec makes a compile-time constant, or unsafe.Alignof, Offsetof,
// or Sizeof, whose value the compiler builds from the operand's type alone
// even when a type parameter keeps it from being constant.
func unevaluatedCall(node ast.Node, info *types.Info) bool {
	call, isCall := node.(*ast.CallExpr)
	if !isCall {
		return false
	}

	if info.Types[call].Value != nil {
		return true
	}

	builtin, ok := typeutil.Callee(info, call).(*types.Builtin)
	if !ok {
		return false
	}

	switch builtin.Name() {
	case "Alignof", "Offsetof", "Sizeof":
		return true
	default:
		return false
	}
}

// caseOperands returns the expressions a select case evaluates on entering
// the select: the channel and value of a send, or the channel of a receive.
func caseOperands(comm ast.Stmt) []ast.Expr {
	if send, isSend := comm.(*ast.SendStmt); isSend {
		return []ast.Expr{send.Chan, send.Value}
	}

	if recv := stmtReceive(comm); recv != nil {
		return []ast.Expr{recv.X}
	}

	return nil
}

// stmtReceive returns the receive expression stmt runs when it is a receive
// statement or an assignment from one receive, the forms a select case's
// communication takes, or nil.
func stmtReceive(stmt ast.Stmt) *ast.UnaryExpr {
	var expr ast.Expr

	switch typed := stmt.(type) {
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
// names the channel by identifier, looking through channel conversions since
// they change only the type.
func receivedChan(expr *ast.UnaryExpr, info *types.Info) types.Object {
	if expr.Op != token.ARROW {
		return nil
	}

	obj, _ := identObject(unconvertChan(expr.X, info), info)

	return obj
}

// rangedChan returns the channel a range statement reads from when it
// names the channel by identifier, looking through channel conversions since
// they change only the type.
func rangedChan(stmt *ast.RangeStmt, info *types.Info) types.Object {
	obj, _ := identObject(unconvertChan(stmt.X, info), info)
	if obj == nil {
		return nil
	}

	if !onlyChannels(obj.Type(), anyChan) {
		return nil
	}

	return obj
}

// sentChan returns the channel node sends on when it is a send statement
// naming the channel by identifier, looking through channel conversions since
// they change only the type.
func sentChan(node ast.Node, info *types.Info) types.Object {
	send, isSend := node.(*ast.SendStmt)
	if !isSend {
		return nil
	}

	obj, _ := identObject(unconvertChan(send.Chan, info), info)

	return obj
}

// sentArg returns the channel expression of a send statement, or nil when
// node is anything else.
func sentArg(node ast.Node) ast.Expr {
	send, isSend := node.(*ast.SendStmt)
	if !isSend {
		return nil
	}

	return send.Chan
}

// closedArg returns the channel passed to the builtin close. A local
// function that shadows close does not count.
func closedArg(node ast.Node, info *types.Info) ast.Expr {
	call, isCall := node.(*ast.CallExpr)
	if !isCall || len(call.Args) != 1 || !isBuiltinCall(call, info, "close") {
		return nil
	}

	return call.Args[0]
}

// rangesOnceAtMost reports whether stmt ranges over an integer constant of one
// or less, since Go runs such a loop for the values 0 through n-1 and so never
// starts a second pass.
func rangesOnceAtMost(stmt *ast.RangeStmt, info *types.Info) bool {
	bound := info.Types[stmt.X].Value
	if bound == nil || bound.Kind() != constant.Int {
		return false
	}

	return constant.Compare(bound, token.LEQ, constant.MakeInt64(1))
}

// firstCheckHolds reports whether the loop's condition is true when Go first
// checks it, so the loop runs at least one pass. A condition that reads a
// variable the init statement sets, such as pass < 1 after pass := 0, folds
// with that variable's starting value.
func firstCheckHolds(stmt *ast.ForStmt, info *types.Info) bool {
	if stmt.Cond == nil {
		return true
	}

	value := constantWith(stmt.Cond, initConstants(stmt.Init, info), info)

	return value != nil && value.Kind() == constant.Bool && constant.BoolVal(value)
}

// initConstants returns the constant each variable an = or := init statement
// sets starts with, leaving out any variable given a value that is not
// constant.
func initConstants(init ast.Stmt, info *types.Info) map[types.Object]constant.Value {
	assign, isAssign := init.(*ast.AssignStmt)
	if !isAssign || len(assign.Lhs) != len(assign.Rhs) {
		return nil
	}

	// x op= y means x = x op y, and the init statement does not show the value
	// x held before it.
	if assign.Tok != token.ASSIGN && assign.Tok != token.DEFINE {
		return nil
	}

	values := make(map[types.Object]constant.Value, len(assign.Lhs))

	for index, target := range assign.Lhs {
		obj, _ := identObject(ast.Unparen(target), info)
		if value := info.Types[assign.Rhs[index]].Value; obj != nil && value != nil {
			values[obj] = value
		}
	}

	return values
}

// constantWith folds expr to a constant, reading each variable in values as
// its constant, or returns nil. Only comparisons fold beyond what the type
// checker already did, since a loop condition is usually one comparison.
func constantWith(expr ast.Expr, values map[types.Object]constant.Value, info *types.Info) constant.Value {
	if value := info.Types[expr].Value; value != nil {
		return value
	}

	switch typed := ast.Unparen(expr).(type) {
	case *ast.Ident:
		return values[info.ObjectOf(typed)]
	case *ast.BinaryExpr:
		// An interface comparison also checks dynamic types, which a constant
		// does not carry: int 1 and float 1.0 match as constants but not as any.
		// constant.Compare also panics on mismatched kinds, such as a bool and a
		// string.
		if !isComparison(typed.Op) || types.IsInterface(info.TypeOf(typed.X)) || types.IsInterface(info.TypeOf(typed.Y)) {
			return nil
		}

		left, right := constantWith(typed.X, values, info), constantWith(typed.Y, values, info)
		if left == nil || right == nil {
			return nil
		}

		return constant.MakeBool(constant.Compare(left, typed.Op, right))
	}

	return nil
}

// isComparison covers ordering operators as well as equality, because each
// of them yields a bool from two operands.
func isComparison(op token.Token) bool {
	return slices.Contains([]token.Token{token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ}, op)
}
