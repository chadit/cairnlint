package analyzers

import (
	"cmp"
	"go/ast"
	"go/build"
	"go/build/constraint"
	"go/constant"
	"go/token"
	"go/types"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

// dupConstLiteralAnalyzer returns an analyzer that flags a string literal
// used whole as a value when a string constant of the same package, in scope
// at the literal, already holds that value. goconst counts repeats before it
// looks at constants, so a single literal beside its constant slips past it.
func dupConstLiteralAnalyzer() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name:     "dupconstliteral",
		Doc:      "flags a string literal that equals a string constant of the same package in scope at the literal; use the constant",
		Requires: []*analysis.Analyzer{inspect.Analyzer},
		Run:      runDupConstLiteral,
	}
}

func runDupConstLiteral(pass *analysis.Pass) (any, error) {
	insp, castOK := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	if !castOK {
		return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
	}

	checker := &dupConstChecker{
		pass:        pass,
		byValue:     stringConstsByValue(pass),
		constrained: constrainedFiles(pass),
	}

	nodeFilter := []ast.Node{
		(*ast.File)(nil),
		(*ast.GenDecl)(nil),
		(*ast.CompositeLit)(nil),
		(*ast.AssignStmt)(nil),
		(*ast.CallExpr)(nil),
		(*ast.BinaryExpr)(nil),
		(*ast.CaseClause)(nil),
		(*ast.ReturnStmt)(nil),
		(*ast.ValueSpec)(nil),
		(*ast.IndexExpr)(nil),
	}

	insp.Nodes(nodeFilter, func(node ast.Node, push bool) bool {
		if !push {
			return true
		}

		// A test file keeps its expected values as its own literals, and a
		// const declaration is where the value gets its name, so the walk
		// skips both, nested literals such as len("thaw") included.
		switch typed := node.(type) {
		case *ast.File:
			return !isTestFile(pass, typed)
		case *ast.GenDecl:
			return typed.Tok != token.CONST
		}

		for _, expr := range valueOperands(node) {
			checker.report(expr)
		}

		return true
	})

	return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
}

// stringConstsByValue maps each string value to the constants this package's
// non-test files declare with it, local ones included, earliest first. A
// constant a test file declares is left out: the test build of the package
// would otherwise let it claim a value the production code owns.
func stringConstsByValue(pass *analysis.Pass) map[string][]*types.Const {
	byValue := make(map[string][]*types.Const, len(pass.TypesInfo.Defs))

	for ident, obj := range pass.TypesInfo.Defs {
		strConst, isConst := obj.(*types.Const)
		if !isConst || strConst.Val().Kind() != constant.String || isTestFile(pass, ident) {
			continue
		}

		text := constant.StringVal(strConst.Val())
		byValue[text] = append(byValue[text], strConst)
	}

	for _, consts := range byValue {
		slices.SortFunc(consts, func(left, right *types.Const) int {
			return cmp.Compare(left.Pos(), right.Pos())
		})
	}

	return byValue
}

// constrainedFiles returns the files of the package that a build constraint
// keeps out of some builds, by a //go:build or // +build line or by a GOOS or
// GOARCH suffix in the file name.
func constrainedFiles(pass *analysis.Pass) map[*token.File]bool {
	constrained := make(map[*token.File]bool, len(pass.Files))

	for _, file := range pass.Files {
		tokFile := pass.Fset.File(file.Pos())
		if hasBuildLine(file) || nameNamesPlatform(filepath.Base(tokFile.Name())) {
			constrained[tokFile] = true
		}
	}

	return constrained
}

// hasBuildLine reports whether a build constraint line comes before the
// package clause, the only place the go command reads one.
func hasBuildLine(file *ast.File) bool {
	for _, group := range file.Comments {
		if group.Pos() > file.Package {
			return false
		}

		if slices.ContainsFunc(group.List, isBuildLine) {
			return true
		}
	}

	return false
}

func isBuildLine(comment *ast.Comment) bool {
	return constraint.IsGoBuild(comment.Text) || constraint.IsPlusBuild(comment.Text)
}

// nameNamesPlatform reports whether a file name carries a GOOS or GOARCH
// suffix, such as names_linux.go. The context matches no GOOS or GOARCH and
// reads every file as a bare package clause, so MatchFile turns a file down
// only for its name, and go/build keeps the list of suffixes current.
func nameNamesPlatform(name string) bool {
	noPlatform := build.Context{
		GOOS:   "none",
		GOARCH: "none",
		OpenFile: func(string) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("package p\n")), nil
		},
	}

	match, err := noPlatform.MatchFile("", name)

	return err == nil && !match
}

// valueOperands returns the expressions of node that take a value whole. A
// map-literal key, a + operand, and a switch tag are left out on purpose,
// while the right side of += is a whole value like any assignment's. A type
// switch case and a generic instantiation hold types, never a literal.
func valueOperands(node ast.Node) []ast.Expr {
	switch typed := node.(type) {
	case *ast.CompositeLit:
		return elementValues(typed)
	case *ast.AssignStmt:
		return typed.Rhs
	case *ast.CallExpr:
		return typed.Args
	case *ast.BinaryExpr:
		if typed.Op == token.EQL || typed.Op == token.NEQ {
			return []ast.Expr{typed.X, typed.Y}
		}
	case *ast.CaseClause:
		return typed.List
	case *ast.ReturnStmt:
		return typed.Results
	case *ast.ValueSpec:
		return typed.Values
	case *ast.IndexExpr:
		return []ast.Expr{typed.Index}
	}

	return nil
}

// elementValues returns each element of lit, taking the value of a keyed
// element and never its key.
func elementValues(lit *ast.CompositeLit) []ast.Expr {
	values := make([]ast.Expr, 0, len(lit.Elts))

	for _, elt := range lit.Elts {
		if keyValue, isKeyed := elt.(*ast.KeyValueExpr); isKeyed {
			values = append(values, keyValue.Value)

			continue
		}

		values = append(values, elt)
	}

	return values
}

// dupConstChecker holds the package's string constants for one pass.
type dupConstChecker struct {
	pass        *analysis.Pass
	byValue     map[string][]*types.Const
	constrained map[*token.File]bool
}

// report flags expr when it is a string literal a constant already holds.
func (dc *dupConstChecker) report(expr ast.Expr) {
	lit, isLit := ast.Unparen(expr).(*ast.BasicLit)
	if !isLit || lit.Kind != token.STRING {
		return
	}

	match := dc.duplicateOf(lit)
	if match == nil {
		return
	}

	dc.pass.Reportf(lit.Pos(), "string literal %s duplicates constant %s", lit.Value, match.Name())
}

// duplicateOf returns a constant that holds lit's value, can replace lit, and
// whose name reaches it at lit, preferring the innermost scope, then the earliest
// declaration. Requiring the name to resolve skips a shadowed constant and a
// local one declared after lit or in a block that does not enclose it.
func (dc *dupConstChecker) duplicateOf(lit *ast.BasicLit) *types.Const {
	typeAndValue := dc.pass.TypesInfo.Types[lit]
	if typeAndValue.Value == nil || typeAndValue.Value.Kind() != constant.String {
		return nil
	}

	sameValue := dc.byValue[constant.StringVal(typeAndValue.Value)]

	candidates := slices.DeleteFunc(slices.Clone(sameValue), func(candidate *types.Const) bool {
		return !dc.replaces(candidate, lit, typeAndValue.Type)
	})
	if len(candidates) == 0 {
		return nil
	}

	innermost := dc.pass.Pkg.Scope().Innermost(lit.Pos())
	for scope := innermost; scope != nil; scope = scope.Parent() {
		if match := dc.resolvedIn(scope, lit.Pos(), candidates); match != nil {
			return match
		}
	}

	return nil
}

// replaces reports whether candidate can stand in for lit in every build
// that compiles lit. The checker records the type lit was converted to, and a
// constant of another named type would not compile there or would change an
// inferred type. A constant from a constrained file other than lit's is
// missing from some of those builds.
func (dc *dupConstChecker) replaces(candidate *types.Const, lit *ast.BasicLit, litType types.Type) bool {
	if !types.AssignableTo(candidate.Type(), litType) {
		return false
	}

	declFile := dc.pass.Fset.File(candidate.Pos())

	return declFile == dc.pass.Fset.File(lit.Pos()) || !dc.constrained[declFile]
}

// resolvedIn returns the first candidate declared in scope whose name, looked
// up at pos from the scope enclosing pos, finds that candidate.
func (dc *dupConstChecker) resolvedIn(scope *types.Scope, pos token.Pos, candidates []*types.Const) *types.Const {
	innermost := dc.pass.Pkg.Scope().Innermost(pos)

	for _, candidate := range candidates {
		if candidate.Parent() != scope {
			continue
		}

		if _, found := innermost.LookupParent(candidate.Name(), pos); found == candidate {
			return candidate
		}
	}

	return nil
}
