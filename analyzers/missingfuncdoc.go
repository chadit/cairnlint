package analyzers

import (
	"go/ast"
	"strings"

	"golang.org/x/tools/go/analysis"
)

// missingFuncDocAnalyzer returns an analyzer that flags functions and methods
// without doc comment text, except the test functions and methods that
// isNamedTest recognizes in _test.go files. The size and content of the body
// never matter, so a one-line helper is reported too. Whether an existing
// comment is useful stays with review.
func missingFuncDocAnalyzer() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "missingfuncdoc",
		Doc:  "flags functions and methods with no doc comment text, except test functions in _test.go files",
		Run:  runPerDecl(checkFuncDoc),
	}
}

// checkFuncDoc reports at the func keyword, because a receiver split over
// several lines puts the name below the line where the comment belongs.
func checkFuncDoc(pass *analysis.Pass, decl ast.Decl) {
	funcDecl, ok := decl.(*ast.FuncDecl)
	if !ok || hasDocText(funcDecl) || isNamedTest(pass, funcDecl) {
		return
	}

	pass.Reportf(funcDecl.Pos(),
		"%s %s has no doc comment; add one that says what the name does not, such as why it exists or what a caller must know",
		kindOf(funcDecl), funcDecl.Name.Name)
}

// hasDocText reports whether any text remains after removing directives.
// CommentGroup.Text drops Go directives but keeps a nolint directive when
// a space follows the colon.
func hasDocText(funcDecl *ast.FuncDecl) bool {
	if funcDecl.Doc == nil {
		return false
	}

	for _, comment := range funcDecl.Doc.List {
		if suppressPattern.MatchString(comment.Text) {
			continue
		}

		group := ast.CommentGroup{List: []*ast.Comment{comment}}
		if strings.TrimSpace(group.Text()) != "" {
			return true
		}
	}

	return false
}

// isNamedTest reports whether funcDecl is a test function in a _test.go file.
// Those are left to review, because a name can already say what the test
// checks. Methods match on the bare prefix because that is how testify picks
// suite methods. TestMain is package setup, so it needs a comment like any
// other function.
func isNamedTest(pass *analysis.Pass, funcDecl *ast.FuncDecl) bool {
	if !isTestFile(pass, funcDecl) {
		return false
	}

	name := funcDecl.Name.Name
	if funcDecl.Recv != nil {
		return strings.HasPrefix(name, testPrefix)
	}

	return name != testMainFunc && hasGoTestPrefix(name, testPrefix, benchmarkPrefix, fuzzPrefix, examplePrefix)
}
