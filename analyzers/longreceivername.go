package analyzers

import (
	"go/ast"
	"unicode/utf8"

	"golang.org/x/tools/go/analysis"
)

// maxReceiverNameLen counts characters, not bytes, so a two-letter name
// outside ASCII is within the limit.
const maxReceiverNameLen = 2

// longReceiverNameAnalyzer returns an analyzer that flags a receiver name
// longer than two characters. Every method repeats the receiver, and its type
// is on the same line, so a longer name tells the reader nothing new.
func longReceiverNameAnalyzer() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "longreceivername",
		Doc:  "flags a receiver name longer than two characters; use one or two initials of the type",
		Run:  runLongReceiverName,
	}
}

// runLongReceiverName leaves this and self to selfreceiver, so one name gets
// one report. Test files are not exempt, and neither are common abbreviations
// such as ctx and err.
func runLongReceiverName(pass *analysis.Pass) (any, error) {
	for _, file := range pass.Files {
		visitReceivers(file, func(field *ast.Field) {
			typeName, recvName, _, ok := receiverInfo(field)
			if !ok || disallowedReceiverNames[recvName] || utf8.RuneCountInString(recvName) <= maxReceiverNameLen {
				return
			}

			pass.Reportf(field.Names[0].Pos(), "receiver name %q is longer than two characters; use one or two initials of %s", recvName, typeName)
		})
	}

	return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
}
