package analyzers

import (
	"go/ast"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

// configTypeName matches a Config type from any package. tlsConfigType in
// tlsconfigrand.go has the same spelling but stands only for the crypto/tls type.
const configTypeName = "Config"

// cfgFieldNameAnalyzer returns an analyzer that flags a struct field named cfg
// whose type is a pointer to a Config. The name repeats the type in fewer
// letters, so a reader still has to look up which configuration it holds.
func cfgFieldNameAnalyzer() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name:     "cfgfieldname",
		Doc:      "flags a struct field named cfg of type *Config or *pkg.Config; name what the configuration is for",
		Run:      runCfgFieldName,
		Requires: []*analysis.Analyzer{inspect.Analyzer},
	}
}

// runCfgFieldName visits struct types because a member of a var group and a
// parameter on its own line are written the same way as a field, and the rule
// covers only fields. Anonymous structs and test files are not exempt, since
// the name says as little there.
func runCfgFieldName(pass *analysis.Pass) (any, error) {
	insp, castOK := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	if !castOK {
		return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
	}

	nodeFilter := []ast.Node{
		(*ast.StructType)(nil),
	}

	insp.Preorder(nodeFilter, func(node ast.Node) {
		structType, isStruct := node.(*ast.StructType)
		if !isStruct || structType.Fields == nil {
			return
		}

		for _, field := range structType.Fields.List {
			if isConfigPointer(field.Type) {
				reportCfgNames(pass, field.Names)
			}
		}
	})

	return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
}

// reportCfgNames checks each name on its own because one field can declare
// several, and only the one spelled cfg is at fault.
func reportCfgNames(pass *analysis.Pass, names []*ast.Ident) {
	for _, name := range names {
		if name.Name == "cfg" {
			pass.Reportf(name.Pos(), "struct field cfg only shortens its type; name what the configuration is for, such as imageConfig")
		}
	}
}

// isConfigPointer reports whether expr is written *Config or *pkg.Config. It
// reads the type as written, so an alias of Config under another name does not
// match.
func isConfigPointer(expr ast.Expr) bool {
	star, isStar := expr.(*ast.StarExpr)
	if !isStar {
		return false
	}

	switch pointee := star.X.(type) {
	case *ast.Ident:
		return pointee.Name == configTypeName
	case *ast.SelectorExpr:
		return pointee.Sel.Name == configTypeName
	default:
		return false
	}
}
