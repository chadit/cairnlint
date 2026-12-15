package analyzers

import (
	"go/ast"
	"go/token"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

// testInlineErrorAnalyzer returns an analyzer that flags an errors.New call
// on a string literal returned from a _test.go file. Production files stay
// with err113. The two report the same line only when err113 also runs on
// that test file. nogenericerror can still report the same call when the
// message is vague.
func testInlineErrorAnalyzer() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name:     "testinlineerror",
		Doc:      "flags errors.New(\"...\") returned inline in test files; return a sentinel error or wrap one with fmt.Errorf and %w",
		Requires: []*analysis.Analyzer{inspect.Analyzer},
		Run:      runTestInlineError,
	}
}

func runTestInlineError(pass *analysis.Pass) (any, error) {
	if !hasTestFiles(pass) {
		return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
	}

	insp, castOK := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	if !castOK {
		return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
	}

	insp.Preorder([]ast.Node{(*ast.ReturnStmt)(nil)}, func(node ast.Node) {
		ret, isRet := node.(*ast.ReturnStmt)
		if !isRet || !isTestFile(pass, ret) {
			return
		}

		for _, result := range ret.Results {
			if isLiteralErrorsNew(pass, result) {
				pass.Reportf(result.Pos(), "inline errors.New returned in a test; return a sentinel error or wrap one with fmt.Errorf and %%w")
			}
		}
	})

	return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
}

// isLiteralErrorsNew reports whether expr is a call to the standard errors.New
// whose message is a string literal.
func isLiteralErrorsNew(pass *analysis.Pass, expr ast.Expr) bool {
	call, isCall := expr.(*ast.CallExpr)
	if !isCall || len(call.Args) != 1 || !isCallTo(call, pass.TypesInfo, callMatcher{pkgPath: errorsPkgPath, funcName: newFunc}) {
		return false
	}

	lit, isLit := call.Args[0].(*ast.BasicLit)

	return isLit && lit.Kind == token.STRING
}
