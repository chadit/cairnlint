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
		byValue:     stringConstsByValue(pass, insp),
		constraints: constraintKeys(pass),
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

		conversion := conversionTarget(pass.TypesInfo, node)
		for _, expr := range valueOperands(node) {
			checker.report(expr, conversion)
		}

		return true
	})

	return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
}

// stringConstsByValue maps each string value to the constants this package's
// non-test files declare with it, local ones included, earliest first,
// keeping only those that literals alone set (see readsNamedConst). A
// constant a test file declares is left out: the test build of the package
// would otherwise let it claim a value the production code owns.
func stringConstsByValue(pass *analysis.Pass, insp *inspector.Inspector) map[string][]*types.Const {
	byValue := make(map[string][]*types.Const, len(pass.TypesInfo.Defs))

	insp.Preorder([]ast.Node{(*ast.ValueSpec)(nil)}, func(node ast.Node) {
		spec, isSpec := node.(*ast.ValueSpec)
		if !isSpec || len(spec.Values) != len(spec.Names) || isTestFile(pass, spec) {
			return
		}

		for index, name := range spec.Names {
			strConst, isConst := pass.TypesInfo.Defs[name].(*types.Const)
			if !isConst || strConst.Val().Kind() != constant.String || readsNamedConst(pass.TypesInfo, spec.Values[index]) {
				continue
			}

			text := constant.StringVal(strConst.Val())
			byValue[text] = append(byValue[text], strConst)
		}
	})

	for _, consts := range byValue {
		slices.SortFunc(consts, func(left, right *types.Const) int {
			return cmp.Compare(left.Pos(), right.Pos())
		})
	}

	return byValue
}

// readsNamedConst reports whether expr reads a constant other than iota, true,
// or false. Such a constant can take its value from the build, as
// runtime.GOOS does, so a literal equal to it on one platform is a different
// value on another. Proving a same-package constant fixed would mean following
// it across files, so derived constants are dropped too.
func readsNamedConst(info *types.Info, expr ast.Expr) bool {
	var found bool

	ast.Inspect(expr, func(node ast.Node) bool {
		if ident, isIdent := node.(*ast.Ident); isIdent {
			named, isConst := info.Uses[ident].(*types.Const)
			found = found || (isConst && named.Pkg() != nil)
		}

		return !found
	})

	return found
}

// constraintKeys maps each file of the package to a key for the builds that
// include it: "" for a file in every build, the same key for files under the
// same build lines, and a key of its own for a file a name suffix or cgo
// limits, since nothing here proves two of those build together.
func constraintKeys(pass *analysis.Pass) map[*token.File]string {
	keys := make(map[*token.File]string, len(pass.Files))

	for _, file := range pass.Files {
		tokFile := pass.Fset.File(file.Pos())
		keys[tokFile] = constraintKey(file, tokFile.Name())
	}

	return keys
}

func constraintKey(file *ast.File, name string) string {
	if usesCgo(file) || nameNamesPlatform(filepath.Base(name)) {
		return "file:" + name
	}

	lines := buildLines(file)
	if len(lines) == 0 {
		return ""
	}

	return "build:" + strings.Join(lines, "\n")
}

// buildLines returns each build constraint line before the package clause,
// the only place the go command reads one, normalized so spacing and
// redundant parentheses do not split two files that build together.
func buildLines(file *ast.File) []string {
	var lines []string

	for _, group := range file.Comments {
		if group.Pos() > file.Package {
			break
		}

		for _, comment := range group.List {
			if isBuildLine(comment) {
				lines = append(lines, normalizedBuildLine(comment.Text))
			}
		}
	}

	return lines
}

func isBuildLine(comment *ast.Comment) bool {
	return constraint.IsGoBuild(comment.Text) || constraint.IsPlusBuild(comment.Text)
}

func normalizedBuildLine(text string) string {
	expr, err := constraint.Parse(text)
	if err != nil {
		return text
	}

	return expr.String()
}

// cgoHeader opens every Go file cmd/cgo writes, and both go vet and
// go/packages hand an analyzer those files in place of the source that
// imports "C". The -godefs header reads differently, so a committed godefs
// output, which builds without cgo, does not match.
const cgoHeader = "// Code generated by cmd/cgo; DO NOT EDIT."

// usesCgo reports whether file builds only with cgo enabled: a source file
// importing "C", or the output cgo rewrote it into.
func usesCgo(file *ast.File) bool {
	if len(file.Comments) > 0 && file.Comments[0].Pos() < file.Package && file.Comments[0].List[0].Text == cgoHeader {
		return true
	}

	return slices.ContainsFunc(file.Imports, func(spec *ast.ImportSpec) bool {
		return spec.Path.Value == `"C"`
	})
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

// conversionTarget returns T when node is a conversion T(x) to a type that
// is not an interface, and nil otherwise. An interface target is left out
// because converting a typed constant there changes the dynamic type.
func conversionTarget(info *types.Info, node ast.Node) types.Type {
	call, isCall := node.(*ast.CallExpr)
	if !isCall || len(call.Args) != 1 {
		return nil
	}

	fun := info.Types[call.Fun]
	if !fun.IsType() || types.IsInterface(fun.Type) {
		return nil
	}

	return fun.Type
}

// dupConstChecker holds the package's string constants for one pass.
type dupConstChecker struct {
	pass        *analysis.Pass
	byValue     map[string][]*types.Const
	constraints map[*token.File]string
}

// report flags expr when it is a string literal a constant already holds.
// conversion is the target type when expr is the sole argument of a
// conversion, and nil otherwise.
func (dc *dupConstChecker) report(expr ast.Expr, conversion types.Type) {
	lit, isLit := ast.Unparen(expr).(*ast.BasicLit)
	if !isLit || lit.Kind != token.STRING {
		return
	}

	match := dc.duplicateOf(lit, conversion)
	if match == nil {
		return
	}

	dc.pass.Reportf(lit.Pos(), "string literal %s duplicates constant %s", lit.Value, match.Name())
}

// duplicateOf returns a constant that holds lit's value, can replace lit, and
// whose name reaches it at lit, preferring the innermost scope, then the earliest
// declaration. Requiring the name to resolve skips a shadowed constant and a
// local one declared after lit or in a block that does not enclose it.
func (dc *dupConstChecker) duplicateOf(lit *ast.BasicLit, conversion types.Type) *types.Const {
	typeAndValue := dc.pass.TypesInfo.Types[lit]
	if typeAndValue.Value == nil || typeAndValue.Value.Kind() != constant.String {
		return nil
	}

	sameValue := dc.byValue[constant.StringVal(typeAndValue.Value)]
	innermost := dc.pass.Pkg.Scope().Innermost(lit.Pos())

	visible := slices.DeleteFunc(slices.Clone(sameValue), func(candidate *types.Const) bool {
		_, found := innermost.LookupParent(candidate.Name(), lit.Pos())

		return found != candidate || !dc.replaces(candidate, lit, conversion)
	})
	if len(visible) == 0 {
		return nil
	}

	for scope := innermost; scope != nil; scope = scope.Parent() {
		if match := resolvedIn(scope, visible); match != nil {
			return match
		}
	}

	return nil
}

// replaces reports whether candidate can stand in for lit in every build
// that compiles lit. A constant from a file under other constraints than
// lit's is missing from some of those builds.
func (dc *dupConstChecker) replaces(candidate *types.Const, lit *ast.BasicLit, conversion types.Type) bool {
	if !typeFits(candidate.Type(), dc.pass.TypesInfo.Types[lit].Type, conversion) {
		return false
	}

	declKey := dc.constraints[dc.pass.Fset.File(candidate.Pos())]

	return declKey == "" || declKey == dc.constraints[dc.pass.Fset.File(lit.Pos())]
}

// typeFits reports whether a constant of type candidate compiles in place of
// a literal the checker recorded as litType without changing its meaning. A
// constant of another named type would not compile there or would change an
// inferred type. A conversion to a non-constant type such as []byte records
// plain string, so there the conversion itself decides.
func typeFits(candidate, litType, conversion types.Type) bool {
	if conversion != nil && types.Identical(litType, types.Typ[types.String]) {
		return types.ConvertibleTo(candidate, conversion)
	}

	return types.AssignableTo(candidate, litType)
}

// resolvedIn returns the first of candidates declared in scope. Each one
// already resolves to itself at the literal, so the innermost scope wins.
func resolvedIn(scope *types.Scope, candidates []*types.Const) *types.Const {
	for _, candidate := range candidates {
		if candidate.Parent() == scope {
			return candidate
		}
	}

	return nil
}
