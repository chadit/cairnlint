package analyzers

import (
	"go/ast"

	"golang.org/x/tools/go/analysis"
)

// consistentReceiverNameAnalyzer returns an analyzer that flags a type whose
// methods use different receiver variable names. Go convention uses the same
// short name on every method of a type so the code reads uniformly.
func consistentReceiverNameAnalyzer() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "consistentreceivername",
		Doc:  "flags inconsistent receiver names across a type's methods; pick one short name and reuse it",
		Run:  runConsistentReceiverName,
	}
}

// runConsistentReceiverName compares each named receiver with the first name
// seen for its type. An unnamed or blank receiver is skipped, because it picks
// no name.
func runConsistentReceiverName(pass *analysis.Pass) (any, error) {
	// firstName records the receiver name first seen for each type so later
	// methods can be compared against it in source order.
	firstName := make(map[string]string)

	for _, file := range pass.Files {
		visitReceivers(file, func(field *ast.Field) {
			typeName, recvName, _, ok := receiverInfo(field)
			if !ok || recvName == "" || recvName == "_" {
				return
			}

			existing, found := firstName[typeName]
			if !found {
				firstName[typeName] = recvName

				return
			}

			if existing != recvName {
				pass.Reportf(field.Names[0].Pos(), "receiver name %q is inconsistent with %q used on other methods of %s", recvName, existing, typeName)
			}
		})
	}

	return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
}
