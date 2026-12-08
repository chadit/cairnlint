package analyzers_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/analysistest"

	"github.com/chadit/cairnlint/analyzers"
)

// TestUnreadName verifies the analyzer flags an unread unexported constant
// whose group unused keeps alive, and an unread name in a _test.go file.
// Reads from the external test package, a dot import, a .s file, another
// build's file, or a sibling's initializer keep names quiet, as do iota
// groups, go test entry points, and in the plain variant the package's tests.
func TestUnreadName(t *testing.T) {
	t.Parallel()

	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, findAnalyzer("unreadname"),
		"unreadname/constgroup", "unreadname/testread", "unreadname/dotimport")
}

// TestUnreadNameNolint verifies that a //nolint:unreadname comment above a
// const group or a function silences a spec table or a generated copy kept on
// purpose, and nothing outside that declaration. The binary applies the same
// wrapper.
func TestUnreadNameNolint(t *testing.T) {
	t.Parallel()

	wrapped := analyzers.WrapWithNolint([]*analysis.Analyzer{findAnalyzer("unreadname")})

	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, wrapped[0], "unreadname/spectable")
}

// TestUnreadNameUnreadableAssembly checks that an unavailable reader stops
// the analyzer before it can report the assembly constant as dead.
func TestUnreadNameUnreadableAssembly(t *testing.T) {
	t.Parallel()

	analyzer := *findAnalyzer("unreadname")
	run := analyzer.Run
	analyzer.Run = func(pass *analysis.Pass) (any, error) {
		readFile := pass.ReadFile
		pass.ReadFile = func(path string) ([]byte, error) {
			if strings.HasSuffix(path, ".s") {
				return nil, os.ErrPermission
			}

			return readFile(path)
		}
		pass.Report = func(d analysis.Diagnostic) {
			t.Errorf("reported with unreadable assembly: %s", d.Message)
		}

		return run(pass)
	}

	var errs errorLog
	analysistest.Run(&errs, analysistest.TestData(), &analyzer, "unreadname/constgroup")

	if !slices.ContainsFunc(errs, func(msg string) bool { return strings.Contains(msg, os.ErrPermission.Error()) }) {
		t.Errorf("expected the assembly read error, got %q", errs)
	}
}

// TestUnreadNameUnparsableExternalTest verifies that an external test
// file the analyzer cannot parse fails the pass, instead of reporting an
// exported test-file name that file may call.
func TestUnreadNameUnparsableExternalTest(t *testing.T) {
	t.Parallel()

	gopath := t.TempDir()
	pkgDir := filepath.Join(gopath, "src", "broken")

	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}

	files := map[string]string{
		"broken.go":        "package broken\n",
		"hooks_test.go":    "package broken\n\nfunc SetHook() {}\n",
		"broken_x_test.go": "package broken_test\n\nfunc TestHook( {\n",
	}

	for name, content := range files {
		if err := os.WriteFile(filepath.Join(pkgDir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var errs errorLog
	analysistest.Run(&errs, gopath, findAnalyzer("unreadname"), "broken")

	if !slices.ContainsFunc(errs, func(msg string) bool {
		return strings.Contains(msg, "parsing ") && strings.Contains(msg, "broken_x_test.go")
	}) {
		t.Fatalf("no parse error reported for broken_x_test.go, got %q", errs)
	}
}

// errorLog records what analysistest.Run reports, so a test can assert on an
// analyzer error instead of failing on it.
type errorLog []string

func (log *errorLog) Errorf(format string, args ...any) {
	*log = append(*log, fmt.Sprintf(format, args...))
}
