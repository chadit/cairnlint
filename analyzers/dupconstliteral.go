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
	"iter"
	"path/filepath"
	"reflect"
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

// runDupConstLiteral indexes the package's constants and inferred types
// before it judges any literal, because a literal can come before the
// constant it repeats.
func runDupConstLiteral(pass *analysis.Pass) (any, error) {
	insp, castOK := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	if !castOK {
		return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
	}

	checker := &dupConstChecker{
		pass:           pass,
		constraints:    constraintKeys(pass),
		initializers:   make(map[*types.Const]ast.Expr),
		typeDefs:       make(map[*types.TypeName]ast.Expr),
		inferred:       make(map[types.Object]inferredSource),
		fixedConsts:    make(map[*types.Const]bool),
		elidedNarrower: make(map[*ast.CompositeLit]bool),
	}
	checker.collectInitializers(insp)
	checker.collectTypeDefinitions(insp)
	checker.collectInferred(insp)
	checker.byValue = checker.stringConstsByValue()

	nodeFilter := []ast.Node{
		(*ast.File)(nil),
		(*ast.GenDecl)(nil),
		(*ast.CompositeLit)(nil),
		(*ast.AssignStmt)(nil),
		(*ast.CallExpr)(nil),
		(*ast.BinaryExpr)(nil),
		(*ast.SwitchStmt)(nil),
		(*ast.ReturnStmt)(nil),
		(*ast.ValueSpec)(nil),
		(*ast.IndexExpr)(nil),
	}

	insp.WithStack(nodeFilter, func(node ast.Node, push bool, stack []ast.Node) bool {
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
		narrower := checker.narrowerValues(node)
		sources := typeSources(pass.TypesInfo, node, stack)
		deciders, untypedOnly := checker.typeDeciders(node)
		slots := slotTypes(pass.TypesInfo, node)

		var callee ast.Expr
		if call, isCall := node.(*ast.CallExpr); isCall {
			callee = call.Fun
		}

		for _, expr := range valueOperands(node) {
			narrowerSlot := !checker.typeBuildsWith(slots[expr], expr.Pos()) ||
				!checker.interfaceSlotBuildsWith(slots[expr], expr.Pos())

			checker.report(expr, &replacementContext{
				source:      sources[expr],
				conversion:  conversion,
				deciders:    deciders[expr],
				callee:      callee,
				untypedOnly: untypedOnly[expr] || narrower[expr] || narrowerSlot,
			})
		}

		return true
	})

	return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
}

// inferredSource distinguishes results of the same call because different
// arguments can determine their types. Range variables depend on the types
// yielded by iteration, which can vary even when the container name stays fixed.
type inferredSource struct {
	value  ast.Expr
	result int
	ranged bool
}

// dupConstChecker holds the package's string constants for one pass.
type dupConstChecker struct {
	pass         *analysis.Pass
	byValue      map[string][]*types.Const
	constraints  map[*token.File]string
	initializers map[*types.Const]ast.Expr
	typeDefs     map[*types.TypeName]ast.Expr
	inferred     map[types.Object]inferredSource
	fixedConsts  map[*types.Const]bool
	// elidedNarrower marks each inner literal that omits its type, such as
	// {"a"} in Rows{{"a"}} or Keys{{"a"}: 1}, inside a literal narrowerValues
	// found narrower.
	// The inner literal takes the outer one's type, and the inspector visits
	// the outer literal first.
	elidedNarrower map[*ast.CompositeLit]bool
}

// collectInitializers records the expression that sets each constant the
// package declares, including local ones and those in test files. A spec
// without values repeats the last list above it, and its type, as Go does, so
// an implicitly repeated constant reads the same expression its predecessor
// does.
func (dc *dupConstChecker) collectInitializers(insp *inspector.Inspector) {
	insp.Preorder([]ast.Node{(*ast.GenDecl)(nil)}, func(node ast.Node) {
		decl, isDecl := node.(*ast.GenDecl)
		if !isDecl || decl.Tok != token.CONST {
			return
		}

		var (
			values  []ast.Expr
			written ast.Expr
		)

		for _, spec := range decl.Specs {
			valueSpec, isValueSpec := spec.(*ast.ValueSpec)
			if !isValueSpec {
				continue
			}

			if len(valueSpec.Values) > 0 {
				values, written = valueSpec.Values, valueSpec.Type
			}

			dc.recordInitializers(valueSpec.Names, values, written == nil)
		}
	})
}

// recordInitializers also records a constant declared without a type in
// inferred, since it takes its initializer's type: const current =
// labelDefault is untyped in linux builds and a Phase in others.
func (dc *dupConstChecker) recordInitializers(names []*ast.Ident, values []ast.Expr, typeInferred bool) {
	for index, name := range names {
		named, isConst := dc.pass.TypesInfo.Defs[name].(*types.Const)
		if !isConst || index >= len(values) {
			continue
		}

		dc.initializers[named] = values[index]

		if typeInferred {
			dc.inferred[named] = inferredSource{value: values[index]}
		}
	}
}

// collectTypeDefinitions preserves the names that go/types drops when it
// computes an underlying type. Another build can define those names differently.
func (dc *dupConstChecker) collectTypeDefinitions(insp *inspector.Inspector) {
	insp.Preorder([]ast.Node{(*ast.TypeSpec)(nil)}, func(node ast.Node) {
		spec, isSpec := node.(*ast.TypeSpec)
		if !isSpec || spec.Assign.IsValid() {
			return
		}

		if typeName, isTypeName := dc.pass.TypesInfo.Defs[spec.Name].(*types.TypeName); isTypeName {
			dc.typeDefs[typeName] = spec.Type
		}
	})
}

// collectInferred tracks why a variable's type can vary across builds.
// For example, pick may return a string on one platform and a Phase on another.
func (dc *dupConstChecker) collectInferred(insp *inspector.Inspector) {
	nodeFilter := []ast.Node{(*ast.AssignStmt)(nil), (*ast.ValueSpec)(nil), (*ast.RangeStmt)(nil)}

	insp.Preorder(nodeFilter, func(node ast.Node) {
		switch typed := node.(type) {
		case *ast.AssignStmt:
			if typed.Tok == token.DEFINE {
				dc.recordInferred(typed.Lhs, typed.Rhs, false)
			}
		case *ast.ValueSpec:
			if typed.Type == nil {
				dc.recordInferred(typed.Names, typed.Values, false)
			}
		case *ast.RangeStmt:
			if typed.Tok == token.DEFINE {
				dc.recordInferred([]ast.Expr{typed.Key, typed.Value}, []ast.Expr{typed.X}, true)
			}
		}
	})
}

// recordInferred uses Defs because a redeclared variable keeps its original
// type. When one expression supplies several variables, the target position
// selects the result that determines each variable's type.
func (dc *dupConstChecker) recordInferred[Target ast.Expr](targets []Target, values []ast.Expr, ranged bool) {
	for index, target := range targets {
		ident, _ := ast.Expr(target).(*ast.Ident)

		variable, isVar := dc.pass.TypesInfo.Defs[ident].(*types.Var)
		if !isVar {
			continue
		}

		valueIndex := min(index, len(values)-1)
		dc.inferred[variable] = inferredSource{value: values[valueIndex], result: index - valueIndex, ranged: ranged}
	}
}

// stringConstsByValue maps each string value to the constants this package's
// non-test files declare with it, local ones included, earliest first,
// keeping only those whose value no build can change (see fixed). A
// constant a test file declares is left out: the test build of the package
// would otherwise let it claim a value the production code owns.
func (dc *dupConstChecker) stringConstsByValue() map[string][]*types.Const {
	byValue := make(map[string][]*types.Const, len(dc.initializers))

	for ident, object := range dc.pass.TypesInfo.Defs {
		strConst, isConst := object.(*types.Const)
		if !isConst || strConst.Val().Kind() != constant.String || isTestFile(dc.pass, ident) || !dc.fixed(strConst) {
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

// fixed reports whether named holds one value and type in every build that
// compiles its file. A declared type or initializer that reads runtime.GOOS,
// the word size, an array's length, or a type another build declares, an
// imported alias included, breaks that, so a matching literal may differ or
// fail to compile elsewhere. Results are cached because constants chain.
func (dc *dupConstChecker) fixed(named *types.Const) bool {
	if known, seen := dc.fixedConsts[named]; seen {
		return known
	}

	// A shadowing constant can make an inherited initializer read the constant
	// being checked, so a re-entry answers false instead of recursing.
	dc.fixedConsts[named] = false

	initializer, declared := dc.initializers[named]
	isFixed := declared && dc.typeBuildsWith(named.Type(), named.Pos()) && dc.fixedExpr(initializer, named.Pos())
	dc.fixedConsts[named] = isFixed

	return isFixed
}

// fixedExpr stops at the first part a build can change, since one such part
// is enough to make the value vary.
func (dc *dupConstChecker) fixedExpr(expr ast.Expr, declared token.Pos) bool {
	isFixed := true

	ast.Inspect(expr, func(node ast.Node) bool {
		isFixed = isFixed && dc.fixedNode(node, declared)

		return isFixed
	})

	return isFixed
}

// fixedNode reports whether node, part of a constant's initializer, reads
// nothing a build can change. iota, true, and false never vary. Another
// package's constant can, as runtime.GOOS does, and so can the word size and
// array lengths. This package's constant or type is fixed when its file
// builds wherever the reader does, a constant only if its initializer is too.
func (dc *dupConstChecker) fixedNode(node ast.Node, declared token.Pos) bool {
	expr, isExpr := node.(ast.Expr)
	if !isExpr {
		return true
	}

	if wordSized(dc.pass.TypesInfo.TypeOf(expr)) || arrayLength(dc.pass.TypesInfo, expr) ||
		dc.importedComplement(expr) || dc.importedFloatOrComplex(expr) || dc.importedInexactInteger(expr) ||
		dc.importedQuotient(expr) || dc.importedSum(expr) || dc.importedMinMax(expr) || dc.importedRuneConversion(expr) {
		return false
	}

	ident, isIdent := expr.(*ast.Ident)
	if !isIdent {
		return true
	}

	if !dc.resolvesAt(ident, declared) {
		return false
	}

	if typeName, isTypeName := dc.pass.TypesInfo.Uses[ident].(*types.TypeName); isTypeName {
		return dc.typeBuildsWith(typeName.Type(), ident.Pos())
	}

	named, isConst := dc.pass.TypesInfo.Uses[ident].(*types.Const)
	if !isConst || named.Pkg() == nil {
		return true
	}

	return named.Pkg() == dc.pass.Pkg && dc.buildsWith(named.Pos(), ident.Pos()) && dc.fixed(named)
}

// resolvesAt reports whether ident names, at declared, the object go/types
// recorded. A spec without values reuses the expressions above it, and
// go/types records only their last binding, which in a local block can be a
// constant declared between the specs. Another package's name, a field, or a
// method is not found through this package's scopes, so it passes.
func (dc *dupConstChecker) resolvesAt(ident *ast.Ident, declared token.Pos) bool {
	object := dc.pass.TypesInfo.Uses[ident]
	if object == nil || object.Parent() == nil || (object.Pkg() != nil && object.Pkg() != dc.pass.Pkg) {
		return true
	}

	_, found := dc.pass.Pkg.Scope().Innermost(declared).LookupParent(ident.Name, declared)

	return found == object
}

// namesResolveAt reports whether every identifier in expr passes resolvesAt
// at declared. A constant whose spec a later one repeats can read a name that
// go/types recorded with the later spec's binding.
func (dc *dupConstChecker) namesResolveAt(expr ast.Expr, declared token.Pos) bool {
	resolves := true

	ast.Inspect(expr, func(node ast.Node) bool {
		if ident, isIdent := node.(*ast.Ident); isIdent {
			resolves = resolves && dc.resolvesAt(ident, declared)
		}

		return resolves
	})

	return resolves
}

// importedComplement reports whether expr is ^x on a type that another
// package defines. ^ sets every bit the type has, so ^dep.Mask(0) is 0xFF for
// a uint8 Mask and 0xFFFF for a uint16.
func (dc *dupConstChecker) importedComplement(expr ast.Expr) bool {
	unary, isUnary := expr.(*ast.UnaryExpr)

	return isUnary && unary.Op == token.XOR && dc.importedDefinition(dc.pass.TypesInfo.TypeOf(unary.X))
}

// importedQuotient reports whether expr is x / y on a type that another
// package defines. Integer division truncates and float division does not,
// so dep.Number(3)/2 is 1 for an int32 Number and 1.5 for a float64 one.
func (dc *dupConstChecker) importedQuotient(expr ast.Expr) bool {
	binary, isBinary := expr.(*ast.BinaryExpr)

	return isBinary && binary.Op == token.QUO && dc.importedDefinition(dc.pass.TypesInfo.TypeOf(binary))
}

// importedSum reports whether expr is x + y on a type that another package
// defines. Another build can make that type a string, where + joins instead
// of adds, so string(dep.Code('0') + dep.Code('1')) is "a" for an int32 Code
// and "01" for a string one.
func (dc *dupConstChecker) importedSum(expr ast.Expr) bool {
	binary, isBinary := expr.(*ast.BinaryExpr)

	return isBinary && binary.Op == token.ADD && dc.importedDefinition(dc.pass.TypesInfo.TypeOf(binary))
}

// importedMinMax reports whether expr is min or max over a type that another
// package defines. Another build can make that type a string, which orders
// byte by byte, so string(min(dep.Code(-1), dep.Code('A'))) is "\uFFFD" for an
// int32 Code and "A" for a string one.
func (dc *dupConstChecker) importedMinMax(expr ast.Expr) bool {
	call, isCall := expr.(*ast.CallExpr)

	return isCall && isBuiltinMinMax(dc.pass.TypesInfo, call) && dc.importedDefinition(dc.pass.TypesInfo.TypeOf(call))
}

// isBuiltinMinMax reports whether call calls the builtin min or max, whose
// operands share one type that also types the result.
func isBuiltinMinMax(info *types.Info, call *ast.CallExpr) bool {
	return info.Types[call.Fun].IsBuiltin() && (isIdentNamed(call.Fun, "min") || isIdentNamed(call.Fun, "max"))
}

// importedRuneConversion reports whether expr converts an integer, such as a
// rune, to a string type that another package defines. Another build can make
// that type an integer, so dep.Letter('Q') is "Q" for a string Letter and 81
// for an int32 one, which []byte cannot convert.
func (dc *dupConstChecker) importedRuneConversion(expr ast.Expr) bool {
	call, isCall := expr.(*ast.CallExpr)
	if !isCall || len(call.Args) != 1 || !dc.pass.TypesInfo.Types[call.Fun].IsType() {
		return false
	}

	target := dc.pass.TypesInfo.TypeOf(call)

	return basicInfo(target)&types.IsString != 0 && basicInfo(dc.pass.TypesInfo.TypeOf(call.Args[0]))&types.IsInteger != 0 &&
		dc.importedDefinition(target)
}

// basicInfo returns the properties of typ's underlying basic type, or none
// when typ is not basic at heart.
func basicInfo(typ types.Type) types.BasicInfo {
	basic, isBasic := underlyingOf(typ).(*types.Basic)
	if !isBasic {
		return 0
	}

	return basic.Info()
}

// importedFloatOrComplex reports whether expr has a floating-point or complex
// type that another package defines. Go rounds a typed float constant to its
// type's precision, and a typed complex constant's parts to float32 for
// complex64 or float64 for complex128. So dep.Real(16777217) is 16777216 for a
// float32 Real and 16777217 for a float64 one.
func (dc *dupConstChecker) importedFloatOrComplex(expr ast.Expr) bool {
	typ := dc.pass.TypesInfo.TypeOf(expr)
	basic, isBasic := underlyingOf(typ).(*types.Basic)

	return isBasic && basic.Info()&(types.IsFloat|types.IsComplex) != 0 && dc.importedDefinition(typ)
}

// importedInexactInteger reports whether expr is an integer constant, of a
// type another package defines, that a float32 cannot hold. Another build may
// make that type a float, which rounds the value, so dep.Count(16777217) is
// 16777216 for a float32 Count. A value a float32 holds is exact at every
// float precision.
func (dc *dupConstChecker) importedInexactInteger(expr ast.Expr) bool {
	typeAndValue := dc.pass.TypesInfo.Types[expr]
	basic, isBasic := underlyingOf(typeAndValue.Type).(*types.Basic)

	if typeAndValue.Value == nil || !isBasic || basic.Info()&types.IsInteger == 0 || !dc.importedDefinition(typeAndValue.Type) {
		return false
	}

	_, exact := constant.Float32Val(typeAndValue.Value)

	return !exact
}

// importedDefinition reports whether typ is a type another package defines,
// directly or through this package's aliases and definitions. The pass sees
// one build of that package, so the underlying type may differ in another.
func (dc *dupConstChecker) importedDefinition(typ types.Type) bool {
	for ; typ != nil; typ = dc.definedFrom(typ) {
		named, hasName := typ.(interface{ Obj() *types.TypeName })
		if !hasName {
			return false
		}

		if pkg := named.Obj().Pkg(); pkg != nil && pkg != dc.pass.Pkg {
			return true
		}
	}

	return false
}

// typeBuildsWith follows aliases and local type definitions. Each local name
// in the chain must build wherever use does.
func (dc *dupConstChecker) typeBuildsWith(typ types.Type, use token.Pos) bool {
	return dc.everyTypeName(typ, func(name *types.TypeName) bool {
		return dc.nameBuildsWith(name, use)
	})
}

// interfaceSlotBuildsWith reports whether an interface slot (a call parameter,
// composite literal element or field, or map index key) comes from files in
// each build of use. The interface takes any typed constant here, so only its
// declaring file shows that another build may declare the slot as a string
// type of its own, as dep.Note is outside linux.
func (dc *dupConstChecker) interfaceSlotBuildsWith(slot types.Type, use token.Pos) bool {
	return slot == nil || !types.IsInterface(slot) || dc.layoutBuildsWith(slot, use)
}

// layoutBuildsWith asks more than typeBuildsWith: an imported defined type
// keeps its identity across builds but not its underlying type, so dep.Names
// can be []string in one and []Word in another. Every name in the chain must
// come from a file in each build of use. A type parameter takes its
// constraint's layout, as T in [T dep.Names] does.
func (dc *dupConstChecker) layoutBuildsWith(typ types.Type, use token.Pos) bool {
	if typeParam, isTypeParam := types.Unalias(typ).(*types.TypeParam); isTypeParam {
		return dc.constraintBuildsWith(typeParam.Constraint(), use, map[types.Type]bool{})
	}

	return dc.everyTypeName(typ, func(name *types.TypeName) bool {
		return dc.nameBuildsWith(name, use) && dc.buildsWith(name.Pos(), use)
	})
}

// constraintBuildsWith reports whether bound, each interface it embeds, and
// each term of its unions have a layout that builds with use. The type set
// alone drops the embedded names, so interface{ platformBatch } would read as
// platformBatch's terms in this build only. The seen map prevents repeated
// visits to the same embedded constraint.
func (dc *dupConstChecker) constraintBuildsWith(bound types.Type, use token.Pos, seen map[types.Type]bool) bool {
	if seen[bound] {
		return true
	}

	seen[bound] = true

	if union, isUnion := bound.(*types.Union); isUnion {
		return !slices.ContainsFunc(termTypes(union), func(term types.Type) bool {
			return !dc.constraintBuildsWith(term, use, seen)
		})
	}

	if !dc.layoutBuildsWith(bound, use) {
		return false
	}

	iface, isInterface := bound.Underlying().(*types.Interface)
	if !isInterface {
		return true
	}

	for embedded := range iface.EmbeddedTypes() {
		if !dc.constraintBuildsWith(embedded, use, seen) {
			return false
		}
	}

	return true
}

// everyTypeName reports whether keep holds for each name in typ's chain of
// aliases and local definitions, stopping at the first type without a name.
func (dc *dupConstChecker) everyTypeName(typ types.Type, keep func(*types.TypeName) bool) bool {
	for typ != nil {
		named, hasName := typ.(interface{ Obj() *types.TypeName })
		if !hasName {
			return true
		}

		if !keep(named.Obj()) {
			return false
		}

		typ = dc.definedFrom(typ)
	}

	return true
}

// nameBuildsWith reports whether name builds wherever use does.
// Imported aliases can resolve to different types across builds.
// Predeclared aliases, such as any, have no package and are stable.
func (dc *dupConstChecker) nameBuildsWith(name *types.TypeName, use token.Pos) bool {
	if name.Pkg() == dc.pass.Pkg {
		return dc.buildsWith(name.Pos(), use)
	}

	return name.Pkg() == nil || !name.IsAlias()
}

// definedFrom returns the type on the right of typ's declaration: an alias's
// target, or the type a defined type is defined from, whose underlying type
// it keeps. It is nil for another package's defined type, whose declaration
// this pass cannot read.
func (dc *dupConstChecker) definedFrom(typ types.Type) types.Type {
	switch typed := typ.(type) {
	case *types.Alias:
		return typed.Rhs()
	case *types.Named:
		definition, declared := dc.typeDefs[typed.Obj()]
		if !declared {
			return nil
		}

		return dc.pass.TypesInfo.TypeOf(definition)
	}

	return nil
}

// wordSized reports whether typ is uint or uintptr at heart. Their size
// follows the target, so ^uint(0) and unsafe.Sizeof, which returns uintptr,
// give a constant a different value on 386 than on amd64.
func wordSized(typ types.Type) bool {
	if typ == nil {
		return false
	}

	basic, isBasic := typ.Underlying().(*types.Basic)

	return isBasic && (basic.Kind() == types.Uint || basic.Kind() == types.Uintptr)
}

// arrayLength reports whether expr calls len or cap on an array or a pointer
// to one. Go folds that to a constant from the array's type, which a file
// another build swaps out can change.
func arrayLength(info *types.Info, expr ast.Expr) bool {
	call, isCall := expr.(*ast.CallExpr)
	if !isCall || len(call.Args) != 1 || !info.Types[call.Fun].IsBuiltin() {
		return false
	}

	if !isIdentNamed(call.Fun, builtinLen) && !isIdentNamed(call.Fun, "cap") {
		return false
	}

	argType := info.TypeOf(call.Args[0])
	if argType == nil {
		return false
	}

	if pointer, isPointer := argType.Underlying().(*types.Pointer); isPointer {
		argType = pointer.Elem()
	}

	_, isArray := argType.Underlying().(*types.Array)

	return isArray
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

// constraintKey prefixes the two kinds of key differently, so a file name
// can never equal a build expression.
func constraintKey(file *ast.File, name string) string {
	if usesCgo(file) || nameNamesPlatform(filepath.Base(name)) {
		return "file:" + name
	}

	expr := buildConstraint(file)
	if expr == "" {
		return ""
	}

	return "build:" + expr
}

// buildConstraint returns the file's build constraint, normalized so spacing
// and redundant parentheses do not split two files that build together. The
// go command reads only the //go:build line when a file has one, and falls
// back to the // +build lines before legacyConstraintEnd otherwise.
func buildConstraint(file *ast.File) string {
	var (
		goBuild   string
		plusBuild []string
	)

	plusBuildStop := legacyConstraintEnd(file)

	for _, comment := range headerComments(file) {
		switch {
		case constraint.IsGoBuild(comment.Text):
			goBuild = normalizedBuildLine(comment.Text)
		case constraint.IsPlusBuild(comment.Text) && comment.Pos() < plusBuildStop:
			plusBuild = append(plusBuild, normalizedBuildLine(comment.Text))
		}
	}

	if goBuild != "" {
		return goBuild
	}

	return strings.Join(plusBuild, "\n")
}

// headerComments returns the comments before the package clause, the only
// place the go command reads a build constraint.
func headerComments(file *ast.File) []*ast.Comment {
	var comments []*ast.Comment

	for _, group := range file.Comments {
		if group.Pos() > file.Package {
			break
		}

		comments = append(comments, group.List...)
	}

	return comments
}

// legacyConstraintEnd returns where go/build stops reading // +build lines:
// the last blank line before the first line that does not open with //. That
// leaves out the package doc comment, which no blank line parts from the
// package clause, and the first group holding a /* */ comment and all after it.
func legacyConstraintEnd(file *ast.File) token.Pos {
	for _, group := range file.Comments {
		if group.Pos() > file.Package {
			break
		}

		blockComment := slices.ContainsFunc(group.List, func(comment *ast.Comment) bool {
			return strings.HasPrefix(comment.Text, "/*")
		})
		if group == file.Doc || blockComment {
			return group.Pos()
		}
	}

	return file.Package
}

// normalizedBuildLine removes differences in spacing and redundant
// parentheses, so constraints that differ only in those compare equal. The
// order of the terms still matters. A line that does not parse is returned as
// written.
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
	const unknownPlatform = "none"

	noPlatform := build.Context{
		GOOS:   unknownPlatform,
		GOARCH: unknownPlatform,
		OpenFile: func(string) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("package p\n")), nil
		},
	}

	match, err := noPlatform.MatchFile("", name)

	return err == nil && !match
}

// valueOperands returns the expressions of node that take a value whole. A
// map-literal key, a + operand, and a switch tag are left out on purpose,
// while the right side of += is a whole value like any assignment's. A
// generic instantiation holds types, never a literal.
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
	case *ast.SwitchStmt:
		return caseValues(typed)
	case *ast.ReturnStmt:
		return typed.Results
	case *ast.ValueSpec:
		return typed.Values
	case *ast.IndexExpr:
		return []ast.Expr{typed.Index}
	}

	return nil
}

// typeSources maps each operand of node to what decides its type: an
// assignment's target, a var spec's declared type, the result a return fills,
// the other side of == or !=, a switch tag, the map an index or delete uses,
// or a non-spread append's slice. Values pair one to one unless a call or
// comma-ok read fills several.
func typeSources(info *types.Info, node ast.Node, stack []ast.Node) map[ast.Expr]ast.Expr {
	switch typed := node.(type) {
	case *ast.CallExpr:
		return collectionSources(info, typed)
	case *ast.ValueSpec:
		return declaredSources(typed)
	case *ast.ReturnStmt:
		funcType, _ := enclosingFunc(stack)

		return resultSources(typed, funcType)
	case *ast.AssignStmt:
		targets := make(map[ast.Expr]ast.Expr, len(typed.Rhs))
		for index, value := range typed.Rhs {
			targets[value] = typed.Lhs[index]
		}

		return targets
	case *ast.BinaryExpr:
		return map[ast.Expr]ast.Expr{typed.X: typed.Y, typed.Y: typed.X}
	case *ast.SwitchStmt:
		tags := make(map[ast.Expr]ast.Expr)
		for _, value := range caseValues(typed) {
			tags[value] = typed.Tag
		}

		return tags
	case *ast.IndexExpr:
		return map[ast.Expr]ast.Expr{typed.Index: typed.X}
	}

	return nil
}

// declaredSources maps each value of a var spec that names a type to that
// type expression. Go gives a literal its default type when the declared type
// is an interface, so the literal's own type can miss a declared name another
// build defines differently.
func declaredSources(spec *ast.ValueSpec) map[ast.Expr]ast.Expr {
	if spec.Type == nil {
		return nil
	}

	sources := make(map[ast.Expr]ast.Expr, len(spec.Values))
	for _, value := range spec.Values {
		sources[value] = spec.Type
	}

	return sources
}

// resultSources maps each result of ret to the result type it fills in
// funcType, for the reason declaredSources maps a var spec's values. A bare
// return or one returning a multi-value call lists fewer results than the
// function declares, so it maps nothing.
func resultSources(ret *ast.ReturnStmt, funcType *ast.FuncType) map[ast.Expr]ast.Expr {
	resultTypes := flattenedResults(funcType)
	if len(resultTypes) != len(ret.Results) {
		return nil
	}

	sources := make(map[ast.Expr]ast.Expr, len(ret.Results))
	for index, value := range ret.Results {
		sources[value] = resultTypes[index]
	}

	return sources
}

// flattenedResults returns one type expression per result funcType declares,
// so a field naming two results gives its type twice.
func flattenedResults(funcType *ast.FuncType) []ast.Expr {
	if funcType == nil || funcType.Results == nil {
		return nil
	}

	var resultTypes []ast.Expr

	for _, field := range funcType.Results.List {
		for range max(len(field.Names), 1) {
			resultTypes = append(resultTypes, field.Type)
		}
	}

	return resultTypes
}

// collectionSources maps the key a builtin delete removes to its map, and
// each element a non-spread append adds to its slice, since the map's key
// type and the slice's element type decide what fits there. A spread append
// is left to conversionTarget.
func collectionSources(info *types.Info, call *ast.CallExpr) map[ast.Expr]ast.Expr {
	elementwise := isIdentNamed(call.Fun, "delete") || (isIdentNamed(call.Fun, builtinAppend) && !call.Ellipsis.IsValid())
	if !elementwise || len(call.Args) < 2 || !info.Types[call.Fun].IsBuiltin() {
		return nil
	}

	sources := make(map[ast.Expr]ast.Expr, len(call.Args)-1)
	for _, arg := range call.Args[1:] {
		sources[arg] = call.Args[0]
	}

	return sources
}

// typeDeciders maps each call argument to the expressions whose types decide
// its own. An argument filling an inferred type parameter takes the callee
// and what inference reads (see inferenceInputs), and min or max operands
// share one type. Any other argument takes its parameter's type, which
// duplicateOf checks through replacementContext.callee. The second map marks
// arguments requiring an untyped constant.
func (dc *dupConstChecker) typeDeciders(node ast.Node) (map[ast.Expr][]ast.Expr, map[ast.Expr]bool) {
	call, isCall := node.(*ast.CallExpr)
	// duplicateOf reads both maps only for a literal a typed constant holds,
	// so a nested call without one starts no inference walk of its own.
	if !isCall || !slices.ContainsFunc(call.Args, dc.typedCandidateLiteral) {
		return nil, nil
	}

	everyOperand := append([]ast.Expr{call.Fun}, call.Args...)
	jointlyTyped := isBuiltinMinMax(dc.pass.TypesInfo, call)
	inferenceArgs, untypedOnly := dc.inferenceInputs(call)
	deciders := make(map[ast.Expr][]ast.Expr, len(call.Args))

	for _, arg := range call.Args {
		inputs, fillsInferred := inferenceArgs[arg]

		switch {
		case jointlyTyped:
			deciders[arg] = everyOperand
		case fillsInferred:
			deciders[arg] = inputs
		}
	}

	return deciders, untypedOnly
}

// typedCandidateLiteral reports whether expr is a string literal whose value
// a typed constant holds, the one case duplicateOf reads the deciders for.
func (dc *dupConstChecker) typedCandidateLiteral(expr ast.Expr) bool {
	lit, isLit := ast.Unparen(expr).(*ast.BasicLit)
	if !isLit || lit.Kind != token.STRING {
		return false
	}

	value := dc.pass.TypesInfo.Types[lit].Value

	return value != nil && value.Kind() == constant.String && slices.ContainsFunc(dc.byValue[constant.StringVal(value)], isTypedConst)
}

// varyingParamGroups returns the inference groups named by the type arguments
// of each parameter type whose definition can change across builds. It skips
// parameters that receive an untyped nil. It also includes groups named by
// interface and constraint methods when an argument's method set can vary
// across builds.
func (dc *dupConstChecker) varyingParamGroups(call genericCall, groups inferenceGroups) map[int]bool {
	var typeArgs []types.Type

	for index, arg := range call.args {
		if ident, ok := ast.Unparen(arg.expr).(*ast.Ident); ok && dc.pass.TypesInfo.Uses[ident] == types.Universe.Lookup(nilIdent) {
			continue
		}

		param := call.param(index)
		typeArgs = append(typeArgs, dc.varyingTypeArgs(param, call.expr.Pos())...)
		typeArgs = append(typeArgs, dc.buildMethodSignatures(param, arg, call.expr.Pos())...)
	}

	typeArgs = append(typeArgs, dc.constraintMethodSignatures(call)...)

	varying := make(map[int]bool)

	for _, arg := range typeArgs {
		for _, group := range groupsNamed(arg, groups) {
			varying[group] = true
		}
	}

	return varying
}

// varyingTypeArgs walks every part of param, since []itemList[T] hides a
// build-specific alias below its top. A defined param adds its underlying
// type, which Go matches against an unnamed argument.
func (dc *dupConstChecker) varyingTypeArgs(param types.Type, use token.Pos) []types.Type {
	typeArgs := dc.buildTypeArgs(param, use, true)
	roots := []types.Type{param}

	if named, isNamed := types.Unalias(param).(*types.Named); isNamed {
		roots = append(roots, named.Underlying())
	}

	for component := range componentsBelow(roots...) {
		typeArgs = append(typeArgs, dc.buildTypeArgs(component, use, false)...)
	}

	return typeArgs
}

// buildMethodSignatures returns the methods of an interface param that arg's
// type declares per build, as declaredMethodSignatures judges them. A type
// parameter's methods come from its constraint, which
// constraintMethodSignatures reads however the parameter names it.
func (dc *dupConstChecker) buildMethodSignatures(param types.Type, arg paramArg, use token.Pos) []types.Type {
	iface, isIface := param.Underlying().(*types.Interface)
	if _, isTypeParam := types.Unalias(param).(*types.TypeParam); isTypeParam || !isIface {
		return nil
	}

	argType := dc.pass.TypesInfo.TypeOf(arg.expr)
	if results, isTuple := argType.(*types.Tuple); isTuple {
		argType = results.At(arg.result).Type()
	}

	return dc.declaredMethodSignatures(iface, argType, use)
}

// constraintMethodSignatures does for each callee type parameter what
// buildMethodSignatures does for an interface param. Go unifies a known type
// argument's methods with its constraint's, so in take[T any, S interface{
// Value() T }] the type S takes fixes T, whether a parameter names S or []S.
func (dc *dupConstChecker) constraintMethodSignatures(call genericCall) []types.Type {
	ident, _ := calleeIdent(call.expr.Fun)

	instance, found := dc.pass.TypesInfo.Instances[ident]
	if !found {
		return nil
	}

	var signatures []types.Type

	for typeParam := range call.signature.TypeParams().TypeParams() {
		if bound, isIface := typeParam.Underlying().(*types.Interface); isIface {
			typeArg := instance.TypeArgs.At(typeParam.Index())
			signatures = append(signatures, dc.declaredMethodSignatures(bound, typeArg, call.expr.Pos())...)
		}
	}

	return signatures
}

// declaredMethodSignatures returns the signature of each method of iface that
// typ declares in a file some build of use leaves out, or reaches through an
// embedded field or interface another build can define differently. Go
// unifies those methods with iface's, so in that build another method can fix
// the type parameters the signature names.
func (dc *dupConstChecker) declaredMethodSignatures(iface *types.Interface, typ types.Type, use token.Pos) []types.Type {
	var signatures []types.Type

	for method := range iface.Methods() {
		found, path, _ := types.LookupFieldOrMethod(typ, false, method.Pkg(), method.Name())
		declared, isFunc := found.(*types.Func)

		if isFunc && (!dc.buildsWith(declared.Pos(), use) || !dc.embeddedFieldsBuildWith(typ, path, use, dc.signatureBuildsWith)) {
			signatures = append(signatures, method.Type())
		}
	}

	return signatures
}

// buildTypeArgs returns the type arguments of typ when its definition can
// change across builds and unification reads that definition. At the top of a
// parameter type Go can match a defined type through its underlying type, but
// below the top only an alias is seen through.
func (dc *dupConstChecker) buildTypeArgs(typ types.Type, use token.Pos, topLevel bool) []types.Type {
	applied, hasArgs := typ.(interface{ TypeArgs() *types.TypeList })
	if !hasArgs || applied.TypeArgs().Len() == 0 {
		return nil
	}

	if _, isAlias := typ.(*types.Alias); !isAlias && !topLevel {
		return nil
	}

	if dc.layoutBuildsWith(typ, use) {
		return nil
	}

	return slices.Collect(applied.TypeArgs().Types())
}

// inferenceInputs maps each argument of call that fills an inferred type
// parameter to the callee and the arguments whose parameter type names a
// member of its group (see typeParamGroups), one slice per group so a long
// call stays linear. Go infers each group from its own arguments, so
// emitPair("dispatch-ready", dispatchWorkers) on emitPair[A, B any] takes A
// from the literal alone.
func (dc *dupConstChecker) inferenceInputs(call *ast.CallExpr) (map[ast.Expr][]ast.Expr, map[ast.Expr]bool) {
	info := dc.pass.TypesInfo
	ident, _ := calleeIdent(call.Fun)
	generic, isFunc := info.Uses[ident].(*types.Func)
	inferred := inferredTypeArgs(info, call)

	if !isFunc || len(inferred) == 0 {
		return nil, nil
	}

	origin := generic.Origin().Signature()
	binding := genericCall{expr: call, signature: origin, args: signatureArgs(info, call)}
	groups, groupArgs, varying := dc.callGroups(binding)

	groupInputs := make(map[int][]ast.Expr, len(groupArgs))
	for group, members := range groupArgs {
		walk := dc.newDeciderWalk()
		walk.add(call.Fun)
		walk.args(members)
		groupInputs[group] = walk.deciders
		varying[group] = varying[group] || walk.varying
	}

	inputs := make(map[ast.Expr][]ast.Expr, len(inferred))
	untypedOnly := make(map[ast.Expr]bool, len(inferred))

	for index, arg := range binding.args {
		typeArg, fillsInferred := inferred[arg.expr]
		if !fillsInferred {
			continue
		}

		typeParam, _ := binding.param(index).(*types.TypeParam)
		group := groups[inferredParam{param: typeParam, owner: calleeOwner}]
		inputs[arg.expr] = groupInputs[group]
		// Go rejects a typed constant when another operand infers an interface
		// (Go issue 60933). A parameter type another build defines differently
		// can also change the inferred type, even when every operand stays the same.
		untypedOnly[arg.expr] = types.IsInterface(typeArg) || varying[group]
	}

	return inputs, untypedOnly
}

// genericCall pairs the uninstantiated signature with the arguments that
// fill its parameters, accounting for method expressions and tuple results.
type genericCall struct {
	expr      *ast.CallExpr
	signature *types.Signature
	args      []paramArg
}

// param returns the type of the parameter that argument index fills, taking
// the variadic form of the call into account.
func (call genericCall) param(index int) types.Type {
	return paramType(call.signature, index, call.expr.Ellipsis.IsValid())
}

// callGroups returns the type parameter groups, their arguments, and the
// groups whose parameter type definitions can vary between builds.
func (dc *dupConstChecker) callGroups(call genericCall) (inferenceGroups, map[int][]paramArg, map[int]bool) {
	groups := call.typeParamGroups(dc.pass.TypesInfo)

	return groups, call.argsByGroup(groups), dc.varyingParamGroups(call, groups)
}

// argsByGroup maps each group of type parameters to the values filling a
// parameter whose type names one of the callee's members, the values go/types
// unifies when it infers that group.
func (call genericCall) argsByGroup(groups inferenceGroups) map[int][]paramArg {
	byGroup := make(map[int][]paramArg)

	for index, arg := range call.args {
		for _, group := range groupsNamed(call.param(index), groups) {
			byGroup[group] = append(byGroup[group], arg)
		}
	}

	return byGroup
}

// deciderWalk collects the expressions whose types decide a value, reading
// each call result and adding each expression once. Every result of a nested
// multi-value call can fill the same group of the call around it, so reading
// them again at each level would multiply the walk by the result count.
type deciderWalk struct {
	checker  *dupConstChecker
	read     map[paramArg]bool
	added    map[ast.Expr]bool
	deciders []ast.Expr
	varying  bool
}

// newDeciderWalk returns a walk with nothing read yet. Each value or
// inference group needs its own walk, because a walk skips whatever it has
// already read.
func (dc *dupConstChecker) newDeciderWalk() *deciderWalk {
	return &deciderWalk{checker: dc, read: make(map[paramArg]bool), added: make(map[ast.Expr]bool)}
}

// add keeps the first occurrence of each expression, so the deciders have no
// repeats and stay in the order the walk reached them.
func (walk *deciderWalk) add(exprs ...ast.Expr) {
	for _, expr := range exprs {
		if !walk.added[expr] {
			walk.added[expr] = true
			walk.deciders = append(walk.deciders, expr)
		}
	}
}

// args adds the expressions whose types decide the values in args. A
// multi-value call adds only what decides the one result that fills the
// parameter, so pick(both(dispatchWorkers, name, identity, identity)) reads
// name for the string both returns second, never dispatchWorkers.
func (walk *deciderWalk) args(args []paramArg) {
	for _, arg := range args {
		if walk.read[arg] {
			continue
		}

		walk.read[arg] = true

		call, isCall := ast.Unparen(arg.expr).(*ast.CallExpr)
		if arg.result == everyResult || !isCall || !walk.result(call, arg.result) {
			walk.add(arg.expr)
		}
	}
}

// groupsNamed returns each group that typ names a member of, once.
// Callers take typ from the callee's signature or its type parameters'
// constraints, so the type parameters it names are the callee's.
func groupsNamed(typ types.Type, groups inferenceGroups) []int {
	var named []int

	for _, typeParam := range typeParamsIn(typ) {
		group, isOwn := groups[inferredParam{param: typeParam, owner: calleeOwner}]
		if isOwn && !slices.Contains(named, group) {
			named = append(named, group)
		}
	}

	return named
}

// inferredParam is a type parameter the call infers, keyed by who declares it
// for this call: the callee, or the generic function argument at index owner.
// Go gives each such argument its own copy of its type parameters, so
// identity passed twice binds two separate Ts.
type inferredParam struct {
	param *types.TypeParam
	owner int
}

type inferenceGroups map[inferredParam]int

// calleeOwner marks an inferredParam the callee itself declares.
const calleeOwner = -1

// ownedBy pairs each type parameter with owner, because two arguments can
// pass the same generic function and still infer separately.
func ownedBy(owner int, typeParams []*types.TypeParam) []inferredParam {
	owned := make([]inferredParam, 0, len(typeParams))
	for _, typeParam := range typeParams {
		owned = append(owned, inferredParam{param: typeParam, owner: owner})
	}

	return owned
}

// typeParamGroups labels each type parameter the call binds with a group:
// signature's own, then those each generic function argument leaves to
// inference, one set per argument. Two join when one's constraint names the
// other, as in [S ~[]E, E any], or when unification matches them. A type
// parameter bound elsewhere, such as a generic method's receiver one, joins
// nothing.
func (call genericCall) typeParamGroups(info *types.Info) inferenceGroups {
	bound := ownedBy(calleeOwner, slices.Collect(call.signature.TypeParams().TypeParams()))

	for index, arg := range call.args {
		_, inferred := genericArgParams(info, arg.expr)
		bound = append(bound, ownedBy(index, inferred)...)
	}

	groups := make(inferenceGroups, len(bound))
	for position, member := range bound {
		groups[member] = position
	}

	for _, member := range bound {
		for _, named := range typeParamsIn(member.param.Constraint()) {
			joinGroup(groups, groups[member], inferredParam{param: named, owner: member.owner})
		}
	}

	for index, arg := range call.args {
		argSignature, inferred := genericArgParams(info, arg.expr)
		if len(inferred) > 0 {
			groups.unifyGroups(paramShape(call.param(index)), argSignature, index)
		}
	}

	return groups
}

// genericArgParams returns the generic signature of the function arg names
// and the type parameters the call leaves to infer for it, or nil when arg
// names no generic function or instantiates it in full. A method expression
// such as Box.Convert takes its receiver as the first parameter, which the
// method's declared signature leaves out.
func genericArgParams(info *types.Info, arg ast.Expr) (*types.Signature, []*types.TypeParam) {
	ident, explicit := calleeIdent(arg)

	generic, isFunc := info.Uses[ident].(*types.Func)
	if !isFunc {
		return nil, nil
	}

	signature := generic.Origin().Signature()
	if selection := methodExpr(info, arg); selection != nil {
		signature, _ = selection.Type().(*types.Signature)
	}

	typeParams := slices.Collect(signature.TypeParams().TypeParams())
	if explicit >= len(typeParams) {
		return nil, nil
	}

	return signature, typeParams[explicit:]
}

// methodExpr returns the selection fun makes when it is a method expression,
// type arguments aside, or nil.
func methodExpr(info *types.Info, fun ast.Expr) *types.Selection {
	stripped, _ := withoutTypeArgs(fun)

	selector, isSelector := stripped.(*ast.SelectorExpr)
	if !isSelector {
		return nil
	}

	selection := info.Selections[selector]
	if selection == nil || selection.Kind() != types.MethodExpr {
		return nil
	}

	return selection
}

// unifyGroups joins the type parameter groups that unifying left, a callee
// parameter type, with right, argument rightOwner's generic signature, would
// match. Matching shapes pair up part by part, so func(A) B against convert's
// func(T) U ties A to T and B to U only. A type parameter or a shape mismatch
// joins every type parameter on both sides.
func (groups inferenceGroups) unifyGroups(left, right types.Type, rightOwner int) {
	left, right = types.Unalias(left), types.Unalias(right)
	leftParts, rightParts := componentTypes(left), componentTypes(right)

	if !sameShape(left, right) || len(leftParts) != len(rightParts) {
		joinAll(groups, append(ownedBy(calleeOwner, typeParamsIn(left)), ownedBy(rightOwner, typeParamsIn(right))...))

		return
	}

	for index := range leftParts {
		groups.unifyGroups(leftParts[index], rightParts[index], rightOwner)
	}
}

// paramShape returns the underlying type of param when param is a defined
// type. Go matches a function argument with its parameter loosely at the top
// level, so Mapper[A, B] unifies with convert's func(T) U through func(A) B,
// and exactly below it, where a defined type never matches a literal.
func paramShape(param types.Type) types.Type {
	if named, isNamed := types.Unalias(param).(*types.Named); isNamed {
		return named.Underlying()
	}

	return param
}

// sameShape reports whether unification can pair the component types.
// A type parameter, interface, or union matches by its type set. Below the
// top level Go unifies exactly, so a defined type matches only another
// instance of its origin.
func sameShape(left, right types.Type) bool {
	if setMatched(left) || setMatched(right) {
		return false
	}

	leftNamed, leftIsNamed := left.(*types.Named)
	rightNamed, rightIsNamed := right.(*types.Named)

	if leftIsNamed && rightIsNamed {
		return leftNamed.Origin() == rightNamed.Origin()
	}

	return reflect.TypeOf(left) == reflect.TypeOf(right)
}

// setMatched reports whether typ is a type parameter, a union, or an interface
// that is not a defined type. Each stands for a set of types, so comparing its
// own shape with another type's proves nothing. A defined interface answers
// false, because sameShape compares two defined types by origin.
func setMatched(typ types.Type) bool {
	switch typ.(type) {
	case *types.TypeParam, *types.Interface, *types.Union:
		return true
	}

	return false
}

// joinAll joins the groups of every member groups holds into one, skipping
// members bound elsewhere, such as explicitly instantiated ones.
func joinAll(groups map[inferredParam]int, members []inferredParam) {
	first := slices.IndexFunc(members, func(member inferredParam) bool {
		_, isBound := groups[member]

		return isBound
	})
	if first < 0 {
		return
	}

	for _, member := range members[first+1:] {
		joinGroup(groups, groups[members[first]], member)
	}
}

// joinGroup relabels every member of member's group to group, leaving groups
// unchanged when member is not one of its keys.
func joinGroup(groups map[inferredParam]int, group int, member inferredParam) {
	previous, isOwn := groups[member]
	if !isOwn {
		return
	}

	for other, label := range groups {
		if label == previous {
			groups[other] = group
		}
	}
}

// typeParamsIn returns every type parameter typ names at any depth. It stops
// at a type parameter rather than reading its constraint, which
// typeParamGroups follows on its own. Each type is expanded once, since
// aliased interfaces that embed a shared one twice per layer would otherwise
// double the walk at every layer.
func typeParamsIn(typ types.Type) []*types.TypeParam {
	var found []*types.TypeParam

	visited := make(map[types.Type]bool)
	pending := []types.Type{typ}

	for len(pending) > 0 {
		next := types.Unalias(pending[len(pending)-1])
		pending = pending[:len(pending)-1]

		if visited[next] {
			continue
		}

		visited[next] = true

		if typeParam, isTypeParam := next.(*types.TypeParam); isTypeParam {
			found = append(found, typeParam)

			continue
		}

		pending = append(pending, componentTypes(next)...)
	}

	return found
}

// componentsBelow yields each type the roots are built from at any depth,
// leaving the roots out. An alias is yielded as written, so a check can read
// its name, and expanded through what it stands for. Each type is expanded
// once, so aliased interfaces that embed a shared one twice per layer do not
// double the walk.
func componentsBelow(roots ...types.Type) iter.Seq[types.Type] {
	return func(yield func(types.Type) bool) {
		visited := make(map[types.Type]bool, len(roots))

		var pending []types.Type

		for _, root := range roots {
			visited[root] = true
			pending = append(pending, componentTypes(types.Unalias(root))...)
		}

		for len(pending) > 0 {
			next := pending[len(pending)-1]
			pending = pending[:len(pending)-1]

			if visited[next] {
				continue
			}

			visited[next] = true

			if !yield(next) {
				return
			}

			pending = append(pending, componentTypes(types.Unalias(next))...)
		}
	}
}

// componentTypes returns the types typ is built from. A named type gives its
// type arguments and never its underlying type, which cannot name a callee's
// type parameters and can refer back to itself.
func componentTypes(typ types.Type) []types.Type {
	switch typed := typ.(type) {
	case *types.Pointer:
		return []types.Type{typed.Elem()}
	case *types.Slice:
		return []types.Type{typed.Elem()}
	case *types.Array:
		return []types.Type{typed.Elem()}
	case *types.Chan:
		return []types.Type{typed.Elem()}
	case *types.Map:
		return []types.Type{typed.Key(), typed.Elem()}
	case *types.Named:
		return slices.Collect(typed.TypeArgs().Types())
	case *types.Signature:
		return append(varTypes(typed.Params().Variables()), varTypes(typed.Results().Variables())...)
	case *types.Struct:
		return varTypes(typed.Fields())
	case *types.Interface:
		return interfaceComponents(typed)
	case *types.Union:
		return termTypes(typed)
	}

	return nil
}

// interfaceComponents returns the types iface embeds and the signatures of
// the methods it declares.
func interfaceComponents(iface *types.Interface) []types.Type {
	components := slices.Collect(iface.EmbeddedTypes())
	for method := range iface.ExplicitMethods() {
		components = append(components, method.Type())
	}

	return components
}

// termTypes drops the tilde from each term, so a caller that needs to tell
// ~T from T has to read the union itself.
func termTypes(union *types.Union) []types.Type {
	terms := make([]types.Type, 0, union.Len())
	for term := range union.Terms() {
		terms = append(terms, term.Type())
	}

	return terms
}

// varTypes accepts a sequence, so it serves struct fields, parameters, and
// results alike.
func varTypes(vars iter.Seq[*types.Var]) []types.Type {
	var typesOf []types.Type
	for variable := range vars {
		typesOf = append(typesOf, variable.Type())
	}

	return typesOf
}

// caseValues returns the expressions of every case in source order. A
// default clause has none and adds nothing.
func caseValues(switchStmt *ast.SwitchStmt) []ast.Expr {
	var values []ast.Expr

	for _, stmt := range switchStmt.Body.List {
		if clause, isClause := stmt.(*ast.CaseClause); isClause {
			values = append(values, clause.List...)
		}
	}

	return values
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

// conversionTarget returns T when node converts to T, a non-interface type or
// a type parameter, []byte when node is a builtin call that takes a string of
// any string type, and nil otherwise. Those builtins are listed at
// takesAnyString, and every string type converts to []byte. Converting a
// typed constant to an interface would change the dynamic type.
func conversionTarget(info *types.Info, node ast.Node) types.Type {
	call, isCall := node.(*ast.CallExpr)
	if !isCall {
		return nil
	}

	fun := info.Types[call.Fun]
	if fun.IsBuiltin() && takesAnyString(call) {
		return types.NewSlice(types.Typ[types.Byte])
	}

	// A type parameter reads as an interface through its constraint, yet
	// converting to it yields the type argument, never an interface value.
	_, toTypeParam := types.Unalias(fun.Type).(*types.TypeParam)
	if len(call.Args) != 1 || !fun.IsType() || (types.IsInterface(fun.Type) && !toTypeParam) {
		return nil
	}

	return fun.Type
}

// takesAnyString reports whether call, a builtin call, is copy, len, print,
// println, or a spread append. print and println write a string type's text
// and ignore its methods. Without the spread, append's element type decides,
// so a []string would turn down a constant of a named string type.
func takesAnyString(call *ast.CallExpr) bool {
	if isIdentNamed(call.Fun, builtinAppend) {
		return call.Ellipsis.IsValid()
	}

	return slices.ContainsFunc([]string{"copy", builtinLen, "print", "println"}, func(name string) bool {
		return isIdentNamed(call.Fun, name)
	})
}

// inferredTypeArgs maps each argument of call that fills a parameter typed by
// a type parameter the call infers to the type argument inferred for it.
func inferredTypeArgs(info *types.Info, call *ast.CallExpr) map[ast.Expr]types.Type {
	ident, explicit := calleeIdent(call.Fun)
	instance, isInstance := info.Instances[ident]
	generic, isFunc := info.Uses[ident].(*types.Func)

	if !isInstance || !isFunc {
		return nil
	}

	signature := generic.Origin().Signature()
	typeArgs := make(map[ast.Expr]types.Type, len(call.Args))

	for index, arg := range signatureArgs(info, call) {
		typeParam, isTypeParam := paramType(signature, index, call.Ellipsis.IsValid()).(*types.TypeParam)
		if isTypeParam && typeParam.Index() >= explicit && ownTypeParam(signature, typeParam) {
			typeArgs[arg.expr] = instance.TypeArgs.At(typeParam.Index())
		}
	}

	return typeArgs
}

// ownTypeParam reports whether typeParam is one of signature's own type
// parameters. A generic method's receiver type parameters number from zero
// too, yet the receiver's type fixes them and the call's type arguments
// leave them out, so p.Put(key, value) on a Pair[A, B] must not read B's
// index there.
func ownTypeParam(signature *types.Signature, typeParam *types.TypeParam) bool {
	own := signature.TypeParams()

	return typeParam.Index() < own.Len() && own.At(typeParam.Index()) == typeParam
}

// narrowerValues maps each element value of composite literal node to whether
// the literal's type, a type it derives from, or the value's field comes from
// a file another build leaves out. That build can retype the value, so only an
// untyped constant fits. An inner literal that omits its type, as an element
// or a map key, shares this answer.
func (dc *dupConstChecker) narrowerValues(node ast.Node) map[ast.Expr]bool {
	lit, isLit := node.(*ast.CompositeLit)
	if !isLit {
		return nil
	}

	litType := compositeType(dc.pass.TypesInfo, lit)

	// One struct declares all its own fields in one place, and a defined type
	// keeps its source struct's fields, so the first field's file stands for
	// every field set by position. A key can select a promoted field through
	// embedded fields another build can lay out differently, so each key is
	// checked for its own value.
	fields, isStruct := commonUnder(litType).(*types.Struct)
	fieldsElsewhere := isStruct && fields.NumFields() > 0 && !dc.buildsWith(fields.Field(0).Pos(), lit.Pos())
	wholeLiteral := dc.elidedNarrower[lit] || fieldsElsewhere || !dc.layoutBuildsWith(litType, lit.Pos())
	narrower := make(map[ast.Expr]bool, len(lit.Elts))

	for _, elt := range lit.Elts {
		keyValue, isKeyed := elt.(*ast.KeyValueExpr)
		if !isKeyed {
			narrower[elt] = wholeLiteral

			continue
		}

		dc.markElided(keyValue.Key, wholeLiteral)
		narrower[keyValue.Value] = wholeLiteral || dc.keyedFieldElsewhere(keyValue, fields, lit.Pos())
	}

	for value, isNarrower := range narrower {
		dc.markElided(value, isNarrower)
	}

	return narrower
}

// markElided records inner in elidedNarrower when it is a composite literal
// that omits its type and the literal holding it is narrower, since it then
// takes its type from that literal.
func (dc *dupConstChecker) markElided(inner ast.Expr, isNarrower bool) {
	lit, isLit := inner.(*ast.CompositeLit)
	if isLit && lit.Type == nil && isNarrower {
		dc.elidedNarrower[lit] = true
	}
}

// keyedFieldElsewhere looks up a literal key on its underlying struct, which
// also covers literals of a type parameter. Another build can change the
// field itself or an embedded type through which the key reaches it.
func (dc *dupConstChecker) keyedFieldElsewhere(keyValue *ast.KeyValueExpr, fields *types.Struct, use token.Pos) bool {
	key, isIdent := keyValue.Key.(*ast.Ident)
	if fields == nil || !isIdent {
		return false
	}

	selection, found := types.LookupSelection(fields, false, dc.pass.Pkg, key.Name)

	return found && (!dc.buildsWith(selection.Obj().Pos(), use) || !dc.embeddedFieldsBuildWith(fields, selection.Index(), use, dc.signatureBuildsWith))
}

// compositeType returns the type lit builds. An elided &T{} records *T, so a
// pointer is read through.
func compositeType(info *types.Info, lit *ast.CompositeLit) types.Type {
	litType := info.TypeOf(lit)
	if pointer, isPointer := litType.(*types.Pointer); isPointer {
		return pointer.Elem()
	}

	return litType
}

// commonUnder returns the underlying type a composite literal of typ fills
// and an index into typ reads. A type parameter has none of its own, so, as
// the Go checker does, it takes the one every type in its type set shares,
// such as []Note for T ~[]Note.
func commonUnder(typ types.Type) types.Type {
	typeParam, isTypeParam := types.Unalias(typ).(*types.TypeParam)
	if !isTypeParam {
		return underlyingOf(typ)
	}

	set := typeSetOf(typeParam.Constraint(), map[types.Type]typeSet{})
	if !set.restricted || len(set.terms) == 0 {
		return nil
	}

	first := set.terms[0].typ.Underlying()
	differs := func(term typeTerm) bool { return !types.Identical(term.typ.Underlying(), first) }

	if slices.ContainsFunc(set.terms, differs) {
		return nil
	}

	return first
}

// typeTerm is one term of a type set: typ alone, or with tilde every type
// whose underlying type is typ.
type typeTerm struct {
	typ   types.Type
	tilde bool
}

// typeSet tracks a bound's terms and strict comparability separately
// because a bound can require comparability without listing any terms.
type typeSet struct {
	terms      []typeTerm
	restricted bool
	comparable bool
}

// typeSetOf caches each set by its unaliased type so a shared constraint
// is expanded only once per walk.
func typeSetOf(bound types.Type, memo map[types.Type]typeSet) typeSet {
	key := types.Unalias(bound)
	if set, seen := memo[key]; seen {
		return set
	}

	set := buildTypeSet(key, memo)
	memo[key] = set

	return set
}

// buildTypeSet intersects the type sets of embedded interface elements.
// A bound without explicit terms can still require comparability through
// another interface.
func buildTypeSet(bound types.Type, memo map[types.Type]typeSet) typeSet {
	if union, isUnion := bound.(*types.Union); isUnion {
		return unionSet(union, memo)
	}

	iface, isInterface := bound.Underlying().(*types.Interface)
	if !isInterface {
		return typeSet{terms: []typeTerm{{typ: bound}}, restricted: true}
	}

	var set typeSet
	for embedded := range iface.EmbeddedTypes() {
		set = set.intersect(typeSetOf(embedded, memo))
	}

	if !set.restricted {
		set.comparable = iface.IsComparable()
	}

	return set
}

// unionSet expands interface terms before merging them because their
// members can overlap other terms in the union.
func unionSet(union *types.Union, memo map[types.Type]typeSet) typeSet {
	var terms []typeTerm

	for term := range union.Terms() {
		if term.Tilde() {
			terms = includeTerm(terms, typeTerm{tilde: true, typ: term.Type()})

			continue
		}

		inner := typeSetOf(term.Type(), memo)
		if !inner.restricted {
			return typeSet{}
		}

		for _, member := range inner.terms {
			terms = includeTerm(terms, member)
		}
	}

	return typeSet{terms: terms, restricted: true}
}

// includeTerm keeps union terms disjoint so repeated embeddings cannot
// duplicate terms.
func includeTerm(terms []typeTerm, member typeTerm) []typeTerm {
	overlaps := func(existing typeTerm) bool { return termsOverlap(existing, member) }
	if member.tilde {
		return append(slices.DeleteFunc(terms, overlaps), member)
	}

	if slices.ContainsFunc(terms, overlaps) {
		return terms
	}

	return append(terms, member)
}

// intersect returns the types both sets admit. It clones the terms before
// filtering because another embedding may reuse the cached slice.
func (set typeSet) intersect(other typeSet) typeSet {
	comparableOnly := set.comparable || other.comparable

	switch {
	case !set.restricted:
		set = other
	case other.restricted:
		set.terms = intersectTerms(set.terms, other.terms)
	}

	set.comparable = comparableOnly && !set.restricted
	if comparableOnly && set.restricted {
		set.terms = slices.DeleteFunc(slices.Clone(set.terms), notStrictlyComparable)
	}

	return set
}

// notStrictlyComparable is a filter for slices.DeleteFunc, so a true answer
// drops the term from the set.
func notStrictlyComparable(term typeTerm) bool {
	// Implements checks strict comparability, including for struct fields
	// with interface types that could panic during comparison.
	comparableType, _ := types.Universe.Lookup("comparable").Type().Underlying().(*types.Interface)

	return !types.Implements(term.typ, comparableType)
}

// intersectTerms returns the terms both left and right admit, as go/types'
// intersectTermLists does.
func intersectTerms(left, right []typeTerm) []typeTerm {
	terms := make([]typeTerm, 0, len(left))

	for _, leftTerm := range left {
		terms = append(terms, overlapsWith(leftTerm, right)...)
	}

	return terms
}

// overlapsWith returns the part of each term in right that term also admits.
func overlapsWith(term typeTerm, right []typeTerm) []typeTerm {
	var overlaps []typeTerm

	for _, rightTerm := range right {
		if termsOverlap(term, rightTerm) {
			overlaps = append(overlaps, termIntersection(term, rightTerm))
		}
	}

	return overlaps
}

// termsOverlap reports whether left and right admit a type in common. A tilde
// term admits every type with its underlying type, so the other side is
// compared by its underlying type.
func termsOverlap(left, right typeTerm) bool {
	leftType, rightType := left.typ, right.typ
	if right.tilde {
		leftType = leftType.Underlying()
	}

	if left.tilde {
		rightType = rightType.Underlying()
	}

	return types.Identical(leftType, rightType)
}

// termIntersection returns what two overlapping terms both admit, the
// narrower of the two, since T within ~U is T.
func termIntersection(left, right typeTerm) typeTerm {
	if left.tilde || !right.tilde {
		return right
	}

	return left
}

// slotTypes maps each operand of node to the declared type of the slot it
// fills inside another type: a call's parameter, a composite literal's element
// or field, or a map index's key. An interface slot records the literal's
// default type, so only the slot shows that another build declares it as a
// type a typed constant does not fit.
func slotTypes(info *types.Info, node ast.Node) map[ast.Expr]types.Type {
	switch typed := node.(type) {
	case *ast.CallExpr:
		return paramSlots(info, typed)
	case *ast.CompositeLit:
		return elementSlots(info, typed)
	case *ast.IndexExpr:
		return mapKeySlot(info, typed)
	}

	return nil
}

// paramSlots maps each argument of call to its parameter's type. go/types
// records the instantiated signature for a generic call and a call-specific
// one for a builtin, so append's elements and delete's key come out typed.
func paramSlots(info *types.Info, call *ast.CallExpr) map[ast.Expr]types.Type {
	fun := info.Types[call.Fun]

	signature, isSignature := underlyingOf(fun.Type).(*types.Signature)
	if fun.IsType() || !isSignature {
		return nil
	}

	slots := make(map[ast.Expr]types.Type, len(call.Args))
	for index, arg := range call.Args {
		slots[arg] = paramType(signature, index, call.Ellipsis.IsValid())
	}

	return slots
}

// elementSlots maps each element value of lit to the element or field type it
// fills.
func elementSlots(info *types.Info, lit *ast.CompositeLit) map[ast.Expr]types.Type {
	container := commonUnder(compositeType(info, lit))
	values := elementValues(lit)
	slots := make(map[ast.Expr]types.Type, len(values))

	for index, value := range values {
		element := literalElement{expr: lit.Elts[index], index: index}
		slots[value] = element.slot(info, container)
	}

	return slots
}

// literalElement keeps the position for a positional struct field and the
// key for a keyed one.
type literalElement struct {
	expr  ast.Expr
	index int
}

// slot returns the type that element fills in container, or nil when
// container is not a type a composite literal can build.
func (element literalElement) slot(info *types.Info, container types.Type) types.Type {
	switch typed := container.(type) {
	case *types.Slice:
		return typed.Elem()
	case *types.Array:
		return typed.Elem()
	case *types.Map:
		return typed.Elem()
	case *types.Struct:
		return element.fieldSlot(info, typed)
	}

	return nil
}

// fieldSlot returns the type of the struct field the element sets, by its key when
// keyed and by its position otherwise.
func (element literalElement) fieldSlot(info *types.Info, fields *types.Struct) types.Type {
	if keyValue, isKeyed := element.expr.(*ast.KeyValueExpr); isKeyed {
		key, _ := keyValue.Key.(*ast.Ident)
		field, isField := info.ObjectOf(key).(*types.Var)

		if !isField {
			return nil
		}

		return field.Type()
	}

	if element.index >= fields.NumFields() {
		return nil
	}

	return fields.Field(element.index).Type()
}

// mapKeySlot maps the key of a map index to the map's key type.
func mapKeySlot(info *types.Info, index *ast.IndexExpr) map[ast.Expr]types.Type {
	mapType, isMap := commonUnder(info.TypeOf(index.X)).(*types.Map)
	if !isMap {
		return nil
	}

	return map[ast.Expr]types.Type{index.Index: mapType.Key()}
}

// underlyingOf returns typ's underlying type, or nil when go/types recorded no
// type.
func underlyingOf(typ types.Type) types.Type {
	if typ == nil {
		return nil
	}

	return typ.Underlying()
}

// calleeIdent returns the identifier naming call's function, the package
// qualifier and any type arguments stripped, and how many type arguments the
// call gives explicitly. Those the call leaves out are the ones it infers.
func calleeIdent(fun ast.Expr) (*ast.Ident, int) {
	fun, explicit := withoutTypeArgs(fun)

	switch callee := fun.(type) {
	case *ast.Ident:
		return callee, explicit
	case *ast.SelectorExpr:
		return callee.Sel, explicit
	}

	return nil, 0
}

// withoutTypeArgs returns fun with any type arguments stripped, and how many
// it gives.
func withoutTypeArgs(fun ast.Expr) (ast.Expr, int) {
	switch indexed := ast.Unparen(fun).(type) {
	case *ast.IndexExpr:
		return ast.Unparen(indexed.X), 1
	case *ast.IndexListExpr:
		return ast.Unparen(indexed.X), len(indexed.Indices)
	}

	return ast.Unparen(fun), 0
}

// paramArg is what fills one parameter of a call: expr itself, or one
// result of expr when expr is a multi-value call, as g() is in f(g()).
type paramArg struct {
	expr   ast.Expr
	result int // everyResult for a single value
}

// signatureArgs returns what fills each of call's callee parameters, in
// order. A method expression such as Box.Pair(b, x) passes the receiver
// first, which the method's signature leaves out. The receiver is only the
// first value, so in Box.Pair(g()) the parameters take g's later results.
func signatureArgs(info *types.Info, call *ast.CallExpr) []paramArg {
	filled := make([]paramArg, 0, len(call.Args))

	for _, arg := range call.Args {
		results, isTuple := info.TypeOf(arg).(*types.Tuple)
		if !isTuple {
			filled = append(filled, paramArg{expr: arg, result: everyResult})

			continue
		}

		for result := range results.Len() {
			filled = append(filled, paramArg{expr: arg, result: result})
		}
	}

	if methodExpr(info, call.Fun) != nil {
		return filled[1:]
	}

	return filled
}

// paramType returns the declared type of the parameter that argument index
// fills, or nil past the last one. The trailing arguments of a variadic call
// each fill the final parameter's element type, unless the call spreads a
// slice into it.
func paramType(signature *types.Signature, index int, spread bool) types.Type {
	params := signature.Params()
	last := params.Len() - 1

	if signature.Variadic() && index >= last && !spread {
		if variadic, isSlice := params.At(last).Type().(*types.Slice); isSlice {
			return variadic.Elem()
		}
	}

	if index > last {
		return nil
	}

	return params.At(index).Type()
}

// isIdentNamed compares the spelling only, so a caller that needs the
// builtin has to rule out shadowing itself.
func isIdentNamed(expr ast.Expr, name string) bool {
	ident, isIdent := ast.Unparen(expr).(*ast.Ident)

	return isIdent && ident.Name == name
}

// replacementContext holds what a literal is matched against: source is
// what typeSources found to decide its type, if any, conversion the expected
// conversion type, deciders a callee or fellow operands that can refuse a
// typed constant in another build, callee the function a call argument is
// passed to (nil outside a call), and untypedOnly limits the match to untyped
// constants.
type replacementContext struct {
	source      ast.Expr
	conversion  types.Type
	callee      ast.Expr
	deciders    []ast.Expr
	untypedOnly bool
}

// report flags expr when it is a string literal a constant already holds.
func (dc *dupConstChecker) report(expr ast.Expr, context *replacementContext) {
	lit, isLit := ast.Unparen(expr).(*ast.BasicLit)
	if !isLit || lit.Kind != token.STRING {
		return
	}

	match := dc.duplicateOf(lit, context)
	if match == nil {
		return
	}

	dc.pass.Reportf(lit.Pos(), "string literal %s duplicates constant %s", lit.Value, match.Name())
}

// duplicateOf returns a constant that holds lit's value and can replace it.
// A constant assignable to the literal's own type comes first, or any string
// constant when the literal is compared with an untyped one. Otherwise, a
// conversion or copy takes one it converts from, which compiles to the same
// value, so Label(Ready) replaces Label("ready") and []byte(Ready) replaces
// []byte("ready").
func (dc *dupConstChecker) duplicateOf(lit *ast.BasicLit, context *replacementContext) *types.Const {
	typeAndValue := dc.pass.TypesInfo.Types[lit]
	if typeAndValue.Value == nil || typeAndValue.Value.Kind() != constant.String {
		return nil
	}

	sameValue := dc.byValue[constant.StringVal(typeAndValue.Value)]

	// Only a typed candidate can be dropped, and sharedWith can walk a long
	// initializer, such as an inferred map's, so the checks wait for one.
	if slices.ContainsFunc(sameValue, isTypedConst) {
		// A literal whose type another build declares differently, or takes
		// from a target, declared type, comparison, callee, or fellow operand
		// that reads a name another build declares, accepts a typed constant in
		// one build and refuses it in another, while an untyped one fits both.
		notShared := func(expr ast.Expr) bool {
			return expr != nil && !dc.sharedWith(expr, lit.Pos())
		}

		untypedOnly := context.untypedOnly || !dc.typeBuildsWith(typeAndValue.Type, lit.Pos()) ||
			notShared(context.source) || slices.ContainsFunc(context.deciders, notShared) ||
			context.callee != nil && !dc.paramCalleeSharedWith(context.callee, lit.Pos())
		if untypedOnly {
			sameValue = slices.DeleteFunc(slices.Clone(sameValue), isTypedConst)
		}
	}

	// Innermost scans the package's file scopes from the start, so a literal no
	// constant holds stops before that walk.
	if len(sameValue) == 0 {
		return nil
	}

	// Only == and != leave a source untyped. Compared with an untyped constant,
	// the literal stays untyped too, and that constant takes whatever string
	// type the replacement has, so mode == Debug compiles when Debug is a Mode.
	comparedUntyped := context.source != nil && isUntyped(dc.pass.TypesInfo.TypeOf(context.source))

	match := dc.innermostFit(lit, sameValue, func(candidate types.Type) bool {
		return comparedUntyped || types.AssignableTo(candidate, typeAndValue.Type)
	})
	if match != nil || context.conversion == nil {
		return match
	}

	return dc.innermostFit(lit, sameValue, func(candidate types.Type) bool {
		return types.ConvertibleTo(candidate, context.conversion)
	})
}

// isUntyped reports whether typ is one of the kinds an untyped constant has.
// The untyped nil counts too.
func isUntyped(typ types.Type) bool {
	basic, isBasic := typ.(*types.Basic)

	return isBasic && basic.Info()&types.IsUntyped != 0
}

// isTypedConst reports whether the constant has a type of its own, which
// stops it from converting implicitly where a literal would.
func isTypedConst(named *types.Const) bool {
	return !isUntyped(named.Type())
}

// sharedWith reports whether expr's type layout, and every name expr reads, come
// from files in each build that compiles use's file, another package's judged
// by file name, the one build constraint export data keeps. A name declared in
// a swapped-out file can differ elsewhere. A value index picks an element
// without deciding its type, so its names are skipped.
func (dc *dupConstChecker) sharedWith(expr ast.Expr, use token.Pos) bool {
	return dc.layoutBuildsWith(dc.pass.TypesInfo.TypeOf(expr), use) && dc.namesSharedWith(expr, use, make(map[types.Object]bool))
}

// namesSharedWith walks expr for sharedWith, and a selector there also needs
// its receiver, and each embedded field it passes through, to have a layout
// that builds with use.
func (dc *dupConstChecker) namesSharedWith(expr ast.Expr, use token.Pos, traced map[types.Object]bool) bool {
	shared := true

	ast.Inspect(expr, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.Ident:
			shared = shared && dc.nameSharedWith(typed, use, traced)
		case *ast.FuncLit:
			// A function literal's type is its signature, so a name its body
			// reads cannot change it.
			shared = shared && dc.namesSharedWith(typed.Type, use, traced)

			return false
		case *ast.CompositeLit, *ast.TypeAssertExpr:
			// A literal or assertion that writes its type out has that type,
			// so map[string]int{"seen": workers} stays keyed by string and
			// platformValue.(string) is a string whatever workers and
			// platformValue are. Elements can set a [...]T's length, but no
			// slot's type depends on it. A type switch guard writes no type
			// and holds no value to compare.
			written := writtenType(typed)
			if written == nil {
				return shared
			}

			shared = shared && dc.namesSharedWith(written, use, traced)

			return false
		case *ast.SelectorExpr:
			shared = shared && dc.embeddedPathSharedWith(typed, use, dc.signatureBuildsWith)
		case *ast.CallExpr:
			// make and new take their result type from the type their first
			// argument names, so a size such as dispatchWorkers in
			// make(map[string]int, dispatchWorkers) cannot change it.
			if allocated := allocatedType(dc.pass.TypesInfo, typed); allocated != nil {
				shared = shared && dc.namesSharedWith(allocated, use, traced)

				return false
			}

			// A call the walk reaches here has no single result to follow,
			// since deciderWalk.args follows each result of f(g()) on its own, so
			// every result counts.
			callShared, decided := dc.callSharedWith(inferredSource{value: typed, result: everyResult}, use, traced)
			if !decided {
				return shared
			}

			shared = shared && callShared

			return false
		case *ast.IndexExpr, *ast.SliceExpr, *ast.StarExpr, *ast.UnaryExpr:
			operand := decidingOperand(dc.pass.TypesInfo, typed)
			if operand == nil {
				return shared
			}

			shared = shared && dc.operandSharedWith(operand, use, traced)

			return false
		}

		return shared
	})

	return shared
}

// callSharedWith reports whether call's result layout, and the names that
// decide the chosen result's type, build with use. The callee alone decides
// most calls, so string(label) is a string whatever label is, and a generic
// result adds only the arguments it infers from. The second result is false
// when a builtin like min takes the type from every argument.
func (dc *dupConstChecker) callSharedWith(source inferredSource, use token.Pos, traced map[types.Object]bool) (bool, bool) {
	call, isCall := ast.Unparen(source.value).(*ast.CallExpr)
	if !isCall {
		return false, false
	}

	walk := dc.newDeciderWalk()
	if !walk.result(call, source.result) {
		return false, false
	}

	shared := !walk.varying && dc.layoutBuildsWith(dc.pass.TypesInfo.TypeOf(call), use) &&
		!slices.ContainsFunc(walk.deciders, func(decider ast.Expr) bool {
			return !dc.namesSharedWith(decider, use, traced)
		})

	return shared, true
}

// decidingOperand returns the operand whose type alone decides an index,
// slice, dereference, or receive expression's, or nil for a type index, which
// instantiates a generic and does decide it. A value index, slice bound,
// dereference, or receive cannot change the type, so only the operand's
// layout matters. Any other unary operator is nil, since its walk reads its
// operand.
func decidingOperand(info *types.Info, node ast.Node) ast.Expr {
	switch typed := node.(type) {
	case *ast.IndexExpr:
		if info.Types[typed.Index].IsType() {
			return nil
		}

		return typed.X
	case *ast.SliceExpr:
		return typed.X
	case *ast.StarExpr:
		return typed.X
	case *ast.UnaryExpr:
		if typed.Op == token.ARROW {
			return typed.X
		}
	}

	return nil
}

// operandSharedWith reports whether operand, which decidingOperand found or a
// range clause ranges over, has a layout and names that build with use. An
// index, slice, or range reads through a pointer to an array, so with row
// *labelRow, row[0] and range row take their type from labelRow, and what
// operand points to must build with use as well.
func (dc *dupConstChecker) operandSharedWith(operand ast.Expr, use token.Pos, traced map[types.Object]bool) bool {
	operandType := dc.pass.TypesInfo.TypeOf(operand)

	return dc.layoutBuildsWith(operandType, use) && dc.layoutBuildsWith(pointee(operandType), use) &&
		dc.namesSharedWith(operand, use, traced)
}

// writtenType returns the type a composite literal or type assertion writes
// out, or nil when the literal leaves it implied or the assertion is a type
// switch guard.
func writtenType(node ast.Node) ast.Expr {
	switch typed := node.(type) {
	case *ast.CompositeLit:
		return typed.Type
	case *ast.TypeAssertExpr:
		return typed.Type
	}

	return nil
}

// everyResult asks deciderWalk for the parts that decide any of a call's
// results, for a call with no single result to follow. It also marks a
// paramArg that fills its parameter with its whole value.
const everyResult = -1

// result adds the parts of call whose types decide its result type: the
// callee when calleeDecidesType holds. A generic result adds what infers each
// group it names, so first(name, dispatchWorkers) on first[A, B any](A, B) A
// reads name alone, and a multi-value call's result adds what decides that
// result. It adds nothing before returning false for a builtin.
func (walk *deciderWalk) result(call *ast.CallExpr, result int) bool {
	info := walk.checker.pass.TypesInfo
	if calleeDecidesType(info, call) {
		walk.add(call.Fun)

		return true
	}

	ident, _ := calleeIdent(call.Fun)

	generic, isFunc := info.Uses[ident].(*types.Func)
	if !isFunc {
		return false
	}

	origin := generic.Origin().Signature()
	binding := genericCall{expr: call, signature: origin, args: signatureArgs(info, call)}
	groups, groupArgs, varying := walk.checker.callGroups(binding)

	resultTypes := varTypes(origin.Results().Variables())
	if result != everyResult {
		resultTypes = resultTypes[result : result+1]
	}

	walk.add(call.Fun)

	for _, resultType := range resultTypes {
		for _, group := range groupsNamed(resultType, groups) {
			walk.varying = walk.varying || varying[group]
			walk.args(groupArgs[group])
		}
	}

	return true
}

// calleeDecidesType reports whether the callee alone determines the result
// type. A generic function can return a fixed type such as string even when
// the call infers a type parameter from its arguments. Builtins such as min
// require a separate check because their arguments can determine the type.
func calleeDecidesType(info *types.Info, call *ast.CallExpr) bool {
	fun := info.Types[call.Fun]
	if fun.IsType() {
		return true
	}

	return !fun.IsBuiltin() && !genericResult(info, call)
}

// genericResult reports whether call instantiates a generic function whose
// declared results name a type parameter the call infers, as slices.Max's E
// is. A type argument the call writes out is fixed in the callee, so
// zero[string](v) is a string whatever v is. A generic method's receiver
// type parameters are fixed by the receiver, so only the callee's own count.
func genericResult(info *types.Info, call *ast.CallExpr) bool {
	ident, explicit := calleeIdent(call.Fun)
	if _, generic := info.Instances[ident]; !generic {
		return false
	}

	declared, isFunc := info.Uses[ident].(*types.Func)
	if !isFunc {
		return true
	}

	signature := declared.Origin().Signature()
	inferred := func(typeParam *types.TypeParam) bool {
		return typeParam.Index() >= explicit && ownTypeParam(signature, typeParam)
	}

	return slices.ContainsFunc(varTypes(signature.Results().Variables()), func(result types.Type) bool {
		return slices.ContainsFunc(typeParamsIn(result), inferred)
	})
}

// allocatedType returns the type argument of a builtin make or new call, the
// only builtins whose first argument is a type, and nil for any other call.
func allocatedType(info *types.Info, call *ast.CallExpr) ast.Expr {
	if len(call.Args) == 0 || !info.Types[call.Fun].IsBuiltin() || !info.Types[call.Args[0]].IsType() {
		return nil
	}

	return call.Args[0]
}

// embeddedPathSharedWith reports whether sel's receiver, and each embedded
// field sel passes through, has a layout that builds with use, since another
// build can alias payload in row.Value to a struct whose Value differs. The
// receiver is checked at what it points to, because layoutBuildsWith stops at
// a pointer, and signatureBuilds judges the method declaration reached.
func (dc *dupConstChecker) embeddedPathSharedWith(sel *ast.SelectorExpr, use token.Pos, signatureBuilds func(types.Type, token.Pos) bool) bool {
	selection := dc.pass.TypesInfo.Selections[sel]
	if selection == nil {
		return true
	}

	holder := selection.Recv()
	path := selection.Index()

	if !dc.layoutBuildsWith(pointee(holder), use) {
		return false
	}

	return dc.embeddedFieldsBuildWith(holder, path, use, signatureBuilds)
}

// paramCalleeSharedWith is sharedWith for the callee a literal is passed to.
// Go assigns each argument to its own parameter, and runDupConstLiteral checks
// that parameter's type as the literal's slot, an interface one by its
// declaring file, so the method a selector reaches needs its receiver, names,
// and embeddings to build with use, but not the rest of its signature.
func (dc *dupConstChecker) paramCalleeSharedWith(fun ast.Expr, use token.Pos) bool {
	sel, isSelector := ast.Unparen(fun).(*ast.SelectorExpr)
	if !isSelector || dc.pass.TypesInfo.Selections[sel] == nil {
		return dc.sharedWith(fun, use)
	}

	traced := make(map[types.Object]bool)

	return dc.layoutBuildsWith(dc.pass.TypesInfo.TypeOf(fun), use) &&
		dc.embeddedPathSharedWith(sel, use, anySignature) &&
		dc.namesSharedWith(sel.X, use, traced) && dc.nameSharedWith(sel.Sel, use, traced)
}

// anySignature accepts every declared signature, for a call argument whose
// parameter slot runDupConstLiteral checks on its own, interface parameters
// included.
func anySignature(types.Type, token.Pos) bool {
	return true
}

// embeddedFieldsBuildWith reports whether each embedded field that index path
// passes through from holder has a layout that builds with use. The last index
// names the field or method reached, which the caller judges. An interface
// indexes its whole method set there, so methodSourcesBuildWith follows the
// interfaces it embeds, and signatureBuilds judges the declaration it ends on.
func (dc *dupConstChecker) embeddedFieldsBuildWith(holder types.Type, path []int, use token.Pos, signatureBuilds func(types.Type, token.Pos) bool) bool {
	for _, index := range path[:len(path)-1] {
		fields, isStruct := underlyingOf(pointee(holder)).(*types.Struct)
		if !isStruct {
			return true
		}

		holder = pointee(fields.Field(index).Type())
		if !dc.layoutBuildsWith(holder, use) {
			return false
		}
	}

	iface, isInterface := underlyingOf(holder).(*types.Interface)
	if !isInterface {
		return true
	}

	return dc.methodSourcesBuildWith(iface, iface.Method(path[len(path)-1]), use, signatureBuilds)
}

// methodSourcesBuildWith reports whether each interface iface embeds that
// supplies method, and each one those embed, has a layout that builds with
// use, since each build can alias an embedding differently. An interface
// declaring method itself ends the walk, since Go requires a repeat to be
// identical, once the caller's signatureBuilds accepts that declaration. A
// repeated interface is walked once.
func (dc *dupConstChecker) methodSourcesBuildWith(iface *types.Interface, method *types.Func, use token.Pos, signatureBuilds func(types.Type, token.Pos) bool) bool {
	visited := make(map[*types.Interface]bool)

	var walk func(current *types.Interface) bool

	walk = func(current *types.Interface) bool {
		if declared := declaredMethod(current, method); declared != nil {
			return signatureBuilds(declared.Type(), use)
		}

		for embedded := range current.EmbeddedTypes() {
			inner, isInterface := underlyingOf(embedded).(*types.Interface)
			supplied, _, _ := types.LookupFieldOrMethod(embedded, false, method.Pkg(), method.Name())

			if !isInterface || supplied == nil {
				continue
			}

			if !dc.layoutBuildsWith(embedded, use) {
				return false
			}

			if visited[inner] {
				continue
			}

			visited[inner] = true

			if !walk(inner) {
				return false
			}
		}

		return true
	}

	return walk(iface)
}

// signatureBuildsWith reports whether every type signature is built from, at
// any depth, has a layout that builds with use. Go unifies interface methods
// exactly, seeing through an alias anywhere, so Value() []itemList[string]
// returns [][]Mode in linux builds and [][]string elsewhere.
func (dc *dupConstChecker) signatureBuildsWith(signature types.Type, use token.Pos) bool {
	for component := range componentsBelow(signature) {
		if !dc.layoutBuildsWith(component, use) {
			return false
		}
	}

	return true
}

// declaredMethod returns the method iface lists among its own with method's
// name, or nil when iface has it only through an embedding.
func declaredMethod(iface *types.Interface, method *types.Func) *types.Func {
	for explicit := range iface.ExplicitMethods() {
		if explicit.Id() == method.Id() {
			return explicit
		}
	}

	return nil
}

// pointee returns what typ points to when it is a pointer, which a selector
// reads through, and typ itself otherwise.
func pointee(typ types.Type) types.Type {
	if pointer, isPointer := underlyingOf(typ).(*types.Pointer); isPointer {
		return pointer.Elem()
	}

	return typ
}

// nameSharedWith reports whether ident's declaration, and its type's layout,
// build with use's file. Another package's declaration is judged by its file
// name, the one build constraint export data keeps. An index, append, or range
// takes its element type from that layout. A variable or constant declared
// without a type is checked through its initializer, whose type it takes.
func (dc *dupConstChecker) nameSharedWith(ident *ast.Ident, use token.Pos, traced map[types.Object]bool) bool {
	object := dc.pass.TypesInfo.ObjectOf(ident)
	if object == nil || object.Pkg() == nil {
		return true
	}

	if !dc.buildsWith(object.Pos(), use) || !dc.layoutBuildsWith(object.Type(), use) {
		return false
	}

	source, inferred := dc.inferred[object]
	if !inferred || traced[object] {
		return true
	}

	if _, isConst := object.(*types.Const); isConst && !dc.namesResolveAt(source.value, object.Pos()) {
		return false
	}

	traced[object] = true

	return dc.initializerSharedWith(source, use, traced)
}

// initializerSharedWith reports whether the source a variable takes its type
// from builds with use. A range variable takes its element type from what the
// ranged value reads through, and a variable a multi-value call fills takes
// only its own result, so _, picked := both(name, label, identity, identity)
// reads label alone.
func (dc *dupConstChecker) initializerSharedWith(source inferredSource, use token.Pos, traced map[types.Object]bool) bool {
	if source.ranged {
		return dc.operandSharedWith(source.value, use, traced)
	}

	if shared, decided := dc.callSharedWith(source, use, traced); decided {
		return shared
	}

	return dc.layoutBuildsWith(dc.pass.TypesInfo.TypeOf(source.value), use) && dc.namesSharedWith(source.value, use, traced)
}

// innermostFit returns the candidate whose type fits, whose file builds with
// lit's, and whose name reaches it at lit, preferring the innermost scope,
// then the earliest declaration. Requiring the name to resolve skips a
// shadowed constant and a local one declared after lit or in a block that
// does not enclose it.
func (dc *dupConstChecker) innermostFit(lit *ast.BasicLit, candidates []*types.Const, fits func(types.Type) bool) *types.Const {
	innermost := dc.pass.Pkg.Scope().Innermost(lit.Pos())

	visible := slices.DeleteFunc(slices.Clone(candidates), func(candidate *types.Const) bool {
		_, found := innermost.LookupParent(candidate.Name(), lit.Pos())

		return found != candidate || !fits(candidate.Type()) || !dc.buildsWith(candidate.Pos(), lit.Pos())
	})

	for scope := innermost; scope != nil; scope = scope.Parent() {
		if match := resolvedIn(scope, visible); match != nil {
			return match
		}
	}

	return nil
}

// buildsWith conservatively accepts a local declaration only if its file
// is unconstrained or shares the use's constraint key. It rejects other
// pairs because it does not check whether one build constraint implies
// another. For other packages it checks only the file name's platform suffix.
func (dc *dupConstChecker) buildsWith(decl, use token.Pos) bool {
	declFile := dc.pass.Fset.File(decl)

	declKey, local := dc.constraints[declFile]
	if !local {
		return declFile == nil || !nameNamesPlatform(filepath.Base(declFile.Name()))
	}

	return declKey == "" || declKey == dc.constraints[dc.pass.Fset.File(use)]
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
