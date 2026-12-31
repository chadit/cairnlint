package analyzers

import (
	"go/ast"
	"go/types"
	"sync"

	"golang.org/x/tools/go/analysis"
)

// cleanupScope is the set of function bodies in one package that run as
// testing Cleanup callbacks, plus everything they call. t.Context() is
// canceled before Cleanup runs, so advice to use it must stay out of these
// bodies. A function also called earlier in the test still belongs, because a
// t.Context() there would be dead on the Cleanup path.
type cleanupScope struct {
	lits  map[*ast.FuncLit]bool
	funcs map[*types.Func]bool
}

// cleanupScopeCache memoizes one cleanupScope per package, because the three
// analyzers that suggest t.Context() each run on every package and the scope
// costs a walk of every file.
//
//nolint:gochecknoglobals // process-wide cache shared by every t.Context() analyzer
var cleanupScopeCache sync.Map

// cleanupScopeFor returns the package's cleanupScope, building it once.
func cleanupScopeFor(pass *analysis.Pass) *cleanupScope {
	if cached, ok := cleanupScopeCache.Load(pass.Pkg); ok {
		if scope, ok := cached.(*cleanupScope); ok {
			return scope
		}
	}

	scope := buildCleanupScope(pass)
	cleanupScopeCache.Store(pass.Pkg, scope)

	return scope
}

// contains reports whether the node on top of stack sits inside a Cleanup
// body.
func (cs *cleanupScope) contains(stack []ast.Node, info *types.Info) bool {
	for _, node := range stack {
		switch funcNode := node.(type) {
		case *ast.FuncLit:
			if cs.lits[funcNode] {
				return true
			}
		case *ast.FuncDecl:
			if obj, isFunc := info.Defs[funcNode.Name].(*types.Func); isFunc && cs.funcs[obj] {
				return true
			}
		}
	}

	return false
}

// cleanupBuilder carries the lookups buildCleanupScope needs while it walks
// the package.
type cleanupBuilder struct {
	scope     *cleanupScope
	info      *types.Info
	decls     map[*types.Func]*ast.FuncDecl
	litsByVar map[*types.Var]*ast.FuncLit
}

// buildCleanupScope indexes every file before it follows a Cleanup call,
// because the callback can be declared in a later file.
func buildCleanupScope(pass *analysis.Pass) *cleanupScope {
	builder := &cleanupBuilder{
		scope:     &cleanupScope{lits: map[*ast.FuncLit]bool{}, funcs: map[*types.Func]bool{}},
		info:      pass.TypesInfo,
		decls:     map[*types.Func]*ast.FuncDecl{},
		litsByVar: map[*types.Var]*ast.FuncLit{},
	}

	for _, file := range pass.Files {
		builder.indexFile(file)
	}

	for _, file := range pass.Files {
		ast.Inspect(file, builder.visitCleanupCall)
	}

	return builder.scope
}

// indexFile records every function declaration by its object and every
// function literal bound to a variable, so a Cleanup argument given by name
// can be followed to its body.
func (cb *cleanupBuilder) indexFile(file *ast.File) {
	ast.Inspect(file, func(node ast.Node) bool {
		switch stmt := node.(type) {
		case *ast.FuncDecl:
			cb.indexDecl(stmt)
		case *ast.AssignStmt:
			cb.indexBindings(stmt.Lhs, stmt.Rhs)
		case *ast.ValueSpec:
			cb.indexBindings(identsAsExprs(stmt.Names), stmt.Values)
		}

		return true
	})
}

// indexDecl keys the declaration by its *types.Func, so a method and a
// function that share a name stay apart.
func (cb *cleanupBuilder) indexDecl(decl *ast.FuncDecl) {
	if obj, isFunc := cb.info.Defs[decl.Name].(*types.Func); isFunc {
		cb.decls[obj] = decl
	}
}

// indexBindings pairs each left-hand identifier with a function literal on
// the right, for both `f := func() {...}` and `var f = func() {...}`.
func (cb *cleanupBuilder) indexBindings(lhs, rhs []ast.Expr) {
	for idx, target := range lhs {
		if idx >= len(rhs) {
			return
		}

		lit, isLit := rhs[idx].(*ast.FuncLit)
		ident, isIdent := target.(*ast.Ident)

		if !isLit || !isIdent {
			continue
		}

		if obj, isVar := cb.info.ObjectOf(ident).(*types.Var); isVar {
			cb.litsByVar[obj] = lit
		}
	}
}

// visitCleanupCall adds the callback of every Cleanup call to the scope.
func (cb *cleanupBuilder) visitCleanupCall(node ast.Node) bool {
	call, isCall := node.(*ast.CallExpr)
	if !isCall || len(call.Args) != 1 || !isTestingCleanupCall(call, cb.info) {
		return true
	}

	cb.addCallback(call.Args[0])

	return true
}

// addCallback follows a Cleanup argument to the body it names.
func (cb *cleanupBuilder) addCallback(arg ast.Expr) {
	if lit, isLit := arg.(*ast.FuncLit); isLit {
		cb.addLit(lit)

		return
	}

	switch obj := calleeObject(arg, cb.info).(type) {
	case *types.Func:
		cb.addFunc(obj)
	case *types.Var:
		if lit := cb.litsByVar[obj]; lit != nil {
			cb.addLit(lit)
		}
	}
}

// addLit stops at a literal already in scope, so one that two Cleanup calls
// register is walked once.
func (cb *cleanupBuilder) addLit(lit *ast.FuncLit) {
	if cb.scope.lits[lit] {
		return
	}

	cb.scope.lits[lit] = true
	cb.addCallees(lit.Body)
}

// addFunc stops at a function already in scope to end recursion. A function
// from another package has no body here, so its callees are not followed.
func (cb *cleanupBuilder) addFunc(funcObj *types.Func) {
	if cb.scope.funcs[funcObj] {
		return
	}

	cb.scope.funcs[funcObj] = true

	if decl := cb.decls[funcObj]; decl != nil && decl.Body != nil {
		cb.addCallees(decl.Body)
	}
}

// addCallees adds every function or method called from body, since those
// run on the Cleanup path too.
func (cb *cleanupBuilder) addCallees(body *ast.BlockStmt) {
	ast.Inspect(body, func(node ast.Node) bool {
		call, isCall := node.(*ast.CallExpr)
		if !isCall {
			return true
		}

		if callee, isFunc := calleeObject(call.Fun, cb.info).(*types.Func); isFunc {
			cb.addFunc(callee)
		}

		return true
	})
}

// calleeObject resolves a plain identifier or a selector to the object it
// names, or nil for any other expression.
func calleeObject(expr ast.Expr, info *types.Info) types.Object {
	switch fun := expr.(type) {
	case *ast.Ident:
		return info.ObjectOf(fun)
	case *ast.SelectorExpr:
		return info.ObjectOf(fun.Sel)
	default:
		return nil
	}
}

// isTestingCleanupCall reports whether call is Cleanup on a testing.T, B, F,
// or TB value.
func isTestingCleanupCall(call *ast.CallExpr, info *types.Info) bool {
	sel, isSel := call.Fun.(*ast.SelectorExpr)

	return isSel && sel.Sel.Name == "Cleanup" && isTestingType(info.TypeOf(sel.X))
}

// identsAsExprs widens a ValueSpec name list to the expression list that
// indexBindings takes.
func identsAsExprs(names []*ast.Ident) []ast.Expr {
	exprs := make([]ast.Expr, len(names))
	for idx, name := range names {
		exprs[idx] = name
	}

	return exprs
}
