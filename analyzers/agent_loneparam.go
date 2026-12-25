package analyzers

import (
	"go/ast"
	"go/types"

	"golang.org/x/tools/go/analysis"
)

// nilArgument is the key a nil argument contributes to the shared-value
// comparison, since an untyped nil carries no constant.Value to compare.
const nilArgument = "nil"

// constantArg is one call-site argument known at compile time. key is the
// exact text, so arguments that differ anywhere never compare equal; display
// is the short form printed in the diagnostic.
type constantArg struct {
	key     string
	display string
}

type calleeUsage struct {
	decl    *ast.FuncDecl
	callSet [][]ast.Expr
	escapes bool
}

// agentLoneParamAnalyzer flags a parameter that receives the same constant at
// every call site in the package. The branch it selects never varies, so the
// parameter and the dead half of the body can go. It is agent-only because the
// count is package-scoped: exported callees and callees used outside a call are
// skipped, and an LLM confirms the value never varies.
func agentLoneParamAnalyzer() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "agentloneparam",
		Doc:  "[agent] flags parameters that receive the same constant at every call site in the package",
		Run:  runAgentLoneParam,
	}
}

// runAgentLoneParam runs recordReferences over the whole package before it
// reports, because one call that passes a different value clears a parameter.
func runAgentLoneParam(pass *analysis.Pass) (any, error) {
	if skipUncountablePass(pass) {
		return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
	}

	usage := collectCallees(pass)
	recordReferences(pass, usage)

	for callee, seen := range usage {
		reportLoneParams(pass, callee, seen)
	}

	return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
}

// collectCallees returns an empty usage record for each function addCallee
// accepts. Declarations come from production files only, so a helper that
// exists to serve a test is not reported, while recordReferences still counts
// call sites in test files.
func collectCallees(pass *analysis.Pass) map[*types.Func]*calleeUsage {
	usage := make(map[*types.Func]*calleeUsage)

	for _, file := range pass.Files {
		if isTestFile(pass, file) {
			continue
		}

		for _, decl := range file.Decls {
			addCallee(pass, decl, usage)
		}
	}

	return usage
}

// addCallee tracks an unexported function or method that has a body and at
// least one parameter. It leaves out variadic ones and ones that declare type
// parameters of their own. A call to a tracked method through an interface is
// not counted.
func addCallee(pass *analysis.Pass, decl ast.Decl, usage map[*types.Func]*calleeUsage) {
	funcDecl, isFunc := decl.(*ast.FuncDecl)
	if !isFunc || funcDecl.Body == nil || funcDecl.Name.IsExported() {
		return
	}

	if funcDecl.Type.Params.NumFields() == 0 || funcDecl.Type.TypeParams != nil || isVariadic(funcDecl) {
		return
	}

	obj, defined := pass.TypesInfo.Defs[funcDecl.Name].(*types.Func)
	if defined {
		usage[obj] = &calleeUsage{decl: funcDecl}
	}
}

// isVariadic reports whether funcDecl ends in a variadic parameter, which has
// no fixed argument position to compare across call sites.
func isVariadic(funcDecl *ast.FuncDecl) bool {
	params := funcDecl.Type.Params.List
	if len(params) == 0 {
		return false
	}

	_, isEllipsis := params[len(params)-1].Type.(*ast.Ellipsis)

	return isEllipsis
}

// recordReferences records the arguments of every call to a tracked callee
// and marks a callee whose name appears outside a call. Arguments are only
// visible where the call is written out, so a callee passed as a value could
// be invoked with anything and is dropped.
func recordReferences(pass *analysis.Pass, usage map[*types.Func]*calleeUsage) {
	callees := make(map[*ast.Ident]bool)

	for _, file := range pass.Files {
		ast.Inspect(file, func(node ast.Node) bool {
			call, isCall := node.(*ast.CallExpr)
			if !isCall {
				return true
			}

			if ident := identOf(call.Fun); ident != nil {
				callees[ident] = true
			}

			markCall(pass, call, usage)

			return true
		})
	}

	markEscapes(pass, callees, usage)
}

// markCall records the arguments of a call to a tracked function. A call
// through a function value resolves to no function and is ignored.
func markCall(pass *analysis.Pass, call *ast.CallExpr, usage map[*types.Func]*calleeUsage) {
	ident := identOf(call.Fun)
	if ident == nil {
		return
	}

	obj, isFunc := pass.TypesInfo.Uses[ident].(*types.Func)
	if !isFunc {
		return
	}

	seen, tracked := usage[obj]
	if tracked {
		seen.callSet = append(seen.callSet, call.Args)
	}
}

// markEscapes passes markEscape each identifier that callees does not hold.
// The callees set has the identifiers written directly in call position, so a
// function called in parentheses counts as an escape.
func markEscapes(pass *analysis.Pass, callees map[*ast.Ident]bool, usage map[*types.Func]*calleeUsage) {
	for _, file := range pass.Files {
		ast.Inspect(file, func(node ast.Node) bool {
			ident, isIdent := node.(*ast.Ident)
			if isIdent && !callees[ident] {
				markEscape(pass, ident, usage)
			}

			return true
		})
	}
}

// markEscape marks a tracked function whose name appears outside call
// position, because the arguments it may get through that use are not
// recorded.
func markEscape(pass *analysis.Pass, ident *ast.Ident, usage map[*types.Func]*calleeUsage) {
	obj, isFunc := pass.TypesInfo.Uses[ident].(*types.Func)
	if !isFunc {
		return
	}

	seen, tracked := usage[obj]
	if tracked {
		seen.escapes = true
	}
}

// identOf returns expr when it is an identifier, or the selected name of a
// selector such as pkg.F. Any other expression, a parenthesized one included,
// gives nil.
func identOf(expr ast.Expr) *ast.Ident {
	switch node := expr.(type) {
	case *ast.Ident:
		return node
	case *ast.SelectorExpr:
		return node.Sel
	}

	return nil
}

// reportLoneParams reports each parameter of callee that receives the same
// constant at every call site, once callee has two or more call sites and is
// never used as a value. A single call site proves nothing about variation, so
// two are the minimum before "always receives" means anything.
func reportLoneParams(pass *analysis.Pass, callee *types.Func, seen *calleeUsage) {
	if seen.escapes || len(seen.callSet) < 2 {
		return
	}

	for index, name := range paramPositions(seen.decl) {
		shared, fixed := sharedConstant(pass, seen.callSet, index)
		if !fixed {
			continue
		}

		pass.Reportf(name.Pos(), "[agent] parameter %s of %s receives %s at all %d call sites in this package; the choice it encodes is never made", name.Name, callee.Name(), shared, len(seen.callSet))
	}
}

// paramPositions maps the argument index of each named parameter to its
// identifier. A blank parameter the body cannot read is already another
// linter's finding, so it is left out instead of being reported twice.
func paramPositions(funcDecl *ast.FuncDecl) map[int]*ast.Ident {
	positions := make(map[int]*ast.Ident)

	var index int

	for _, field := range funcDecl.Type.Params.List {
		for _, name := range field.Names {
			if name.Name != "_" {
				positions[index] = name
			}

			index++
		}
	}

	return positions
}

// sharedConstant returns the display text of the constant or nil that every
// call in callSet passes at index. It answers false when one call passes
// something else or has too few arguments.
func sharedConstant(pass *analysis.Pass, callSet [][]ast.Expr, index int) (string, bool) {
	var shared constantArg

	for _, args := range callSet {
		if index >= len(args) {
			return "", false
		}

		arg, isConst := constantOf(pass, args[index])
		if !isConst || (shared.key != "" && arg.key != shared.key) {
			return "", false
		}

		shared = arg
	}

	return shared.display, shared.key != ""
}

// constantOf returns the comparison key and display text of arg when it is a
// constant or nil. The display uses String instead of ExactString, so a
// rational prints as a decimal instead of a fraction and a string over 72
// characters is cut with "...".
func constantOf(pass *analysis.Pass, arg ast.Expr) (constantArg, bool) {
	info, known := pass.TypesInfo.Types[arg]
	if !known {
		return constantArg{}, false
	}

	if info.Value != nil {
		return constantArg{key: info.Value.ExactString(), display: info.Value.String()}, true
	}

	if info.IsNil() {
		return constantArg{key: nilArgument, display: nilArgument}, true
	}

	return constantArg{}, false
}
