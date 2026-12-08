package analyzers_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/analysistest"

	"github.com/chadit/cairnlint/analyzers"
)

// TestUnreadName runs unreadname over fixtures whose Quiet and want comments
// mark each case: an unread constant in a group unused keeps, unread _test.go
// names, and the reads that keep a name quiet, from external tests, assembly,
// a header assembly includes that the analyzer cannot find, other build
// variants, alias receivers, and //go:linkname directives, dotted import
// paths included.
func TestUnreadName(t *testing.T) {
	t.Parallel()

	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, findAnalyzer("unreadname"),
		"unreadname/constgroup", "unreadname/testread", "unreadname/dotimport",
		"unreadname/linkdot.v2", "unreadname/vendorhost/vendor/vendored", "unreadname/asmhidden")
}

// TestUnreadNameNolint verifies that a //nolint:unreadname comment above a
// const group or a function silences a spec table or the source of a
// generated copy, and nothing outside that declaration, under the nolint
// wrapper. TestUnreadNameNolintInBinary covers the binary's wiring.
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

// TestUnreadNameWithoutReadFile verifies that a driver that leaves
// pass.ReadFile nil still gets the assembly and other-variant reads, which
// the analysis API lets a driver do.
func TestUnreadNameWithoutReadFile(t *testing.T) {
	t.Parallel()

	analyzer := *findAnalyzer("unreadname")
	run := analyzer.Run
	analyzer.Run = func(pass *analysis.Pass) (any, error) {
		pass.ReadFile = nil

		return run(pass)
	}

	analysistest.Run(t, analysistest.TestData(), &analyzer, "unreadname/constgroup", "unreadname/testread")
}

// TestUnreadNameAbsoluteInclude verifies that an assembly include given as an
// absolute path is read where it points, as the assembler opens it, instead
// of under the package directory.
func TestUnreadNameAbsoluteInclude(t *testing.T) {
	t.Parallel()

	gopath := t.TempDir()
	pkgDir := filepath.Join(gopath, "src", "absinclude")
	header := filepath.Join(gopath, "include", "depth.h")

	for _, dir := range []string{pkgDir, filepath.Dir(header)} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	files := map[string]string{
		filepath.Join(pkgDir, "absinclude.go"): "package absinclude\n\nconst (\n\tLimit = 1\n" +
			"\tdepth = 2\n\tunread = 3 // want `^constant unread is never read; `\n)\n",
		filepath.Join(pkgDir, "depth.s"): "#include " + strconv.Quote(header) + "\n",
		header:                           "#define DEPTH const_depth\n",
	}

	for path, content := range files {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	analysistest.Run(t, gopath, findAnalyzer("unreadname"), "absinclude")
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

// TestUnreadNameSymlinkedSiblingTests verifies that the sibling test scan
// follows a _test.go symlink to a file, as go build does, and skips one to a
// directory instead of failing the pass on it.
func TestUnreadNameSymlinkedSiblingTests(t *testing.T) {
	t.Parallel()

	gopath := t.TempDir()
	pkgDir := filepath.Join(gopath, "src", "linked")
	outside := filepath.Join(gopath, "outside")

	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(outside, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}

	files := map[string]string{
		filepath.Join(pkgDir, "linked.go"): "package linked\n\nconst (\n\tLimit = 1\n" +
			"\tunread = 2 // want `^constant unread is never read; `\n\tusedByTest = 3\n)\n",
		filepath.Join(outside, "shared.go"): "package linked\n\nvar _ = usedByTest\n",
	}

	for path, content := range files {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	links := map[string]string{
		"dir_test.go":    filepath.Join(outside, "dir"),
		"shared_test.go": filepath.Join(outside, "shared.go"),
	}

	for name, target := range links {
		if err := os.Symlink(target, filepath.Join(pkgDir, name)); err != nil {
			t.Fatal(err)
		}
	}

	analysistest.Run(t, gopath, findAnalyzer("unreadname"), "linked")
}

// errorLog records what analysistest.Run reports, so a test can assert on an
// analyzer error instead of failing on it.
type errorLog []string

func (log *errorLog) Errorf(format string, args ...any) {
	*log = append(*log, fmt.Sprintf(format, args...))
}
