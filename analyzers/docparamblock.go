package analyzers

import (
	"go/ast"
	"regexp"

	"golang.org/x/tools/go/analysis"
)

// docParamBlockPattern matches Javadoc-style Parameters: and Returns:
// section headers in Go doc comments. Anchoring to the start of the
// comment line keeps prose mentions like "the parameters we accept..."
// from matching; the trailing colon is what distinguishes a section
// header from ordinary prose.
var docParamBlockPattern = regexp.MustCompile(`^//\s*(Parameters|Returns)\s*:`)

// docParamBlockAnalyzer returns an analyzer that flags Javadoc-style
// `Parameters:` / `Returns:` headers in non-test function doc comments.
// Go convention weaves parameter and return information into prose, and
// godoc renders these headers as plain text without extra structure.
func docParamBlockAnalyzer() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "docparamblock",
		Doc:  "flags Javadoc-style Parameters: / Returns: blocks in non-test function doc comments",
		Run:  runPerDecl(checkDocParamBlock),
	}
}

// checkDocParamBlock reports each section header line in a function's doc
// comment. It skips test functions by name, because the rule against these
// blocks covers non-test functions only.
func checkDocParamBlock(pass *analysis.Pass, decl ast.Decl) {
	funcDecl, ok := decl.(*ast.FuncDecl)
	if !ok || funcDecl.Doc == nil {
		return
	}

	if isTestFrameworkFunc(funcDecl.Name.Name) {
		return
	}

	for _, comment := range funcDecl.Doc.List {
		if docParamBlockPattern.MatchString(comment.Text) {
			pass.Reportf(comment.Pos(),
				"Javadoc-style section header in doc comment; weave parameters and returns into prose")
		}
	}
}

// runPerDecl returns an analyzer Run function that calls check for each
// top-level declaration of each file. Analyzers that judge one declaration at
// a time share it, so the walk is written once. The result is nil because the
// analysis driver returns an error when an analyzer that declares no ResultType
// produces a non-nil result.
func runPerDecl(check func(*analysis.Pass, ast.Decl)) func(*analysis.Pass) (any, error) {
	return func(pass *analysis.Pass) (any, error) {
		for _, file := range pass.Files {
			for _, decl := range file.Decls {
				check(pass, decl)
			}
		}

		return nil, nil
	}
}
