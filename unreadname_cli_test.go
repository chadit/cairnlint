package main_test

import (
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	fixtureFile     = "fixture.go"
	fixtureTestFile = "fixture_test.go"
	hookFile        = "hook.go"
	hookExportFile  = "export_test.go"
)

// TestUnreadNameWithoutTestPackages covers a build that only loads the plain
// package, even though a sibling test file reads one of its constants. The
// constant max shares a built-in's name, so checking the test file alone
// resolves its read to the built-in. The constant v2 shares the name the
// checker guesses for math/rand/v2 when it has no importer.
func TestUnreadNameWithoutTestPackages(t *testing.T) {
	t.Parallel()

	root := writeModule(t, map[string]string{
		fixtureFile: `package fixture

const (
	Limit = 1
	unread = 2
	usedByTest = 3
	max = 4
	v2 = 5
)
`,
		fixtureTestFile: `package fixture

import "math/rand/v2"

var _ = usedByTest

var _ [max + 1]byte

var _ = rand.Int() + v2
`,
		"_scratch_test.go": "package fixture\n\nfunc incomplete(\n",
	})

	run := runTool(t, root, nil, "-unreadname", "-test=false", ".")
	wantOnlyFinding(t, run, "fixture.go:5:2: constant unread is never read")
}

// TestUnreadNameSkipsSiblingTestsWithNothingToReport covers a plain package
// with no candidate names, whose sibling test file does not parse. Only a
// candidate needs the sibling tests' reads, and a lone constant is not one,
// because a run of one can never be reported.
func TestUnreadNameSkipsSiblingTestsWithNothingToReport(t *testing.T) {
	t.Parallel()

	root := writeModule(t, map[string]string{
		fixtureFile:     "package fixture\n\nconst limit = 1\n\nfunc Run() {}\n",
		fixtureTestFile: "package fixture\n\nfunc TestRun( {\n",
	})

	run := runTool(t, root, nil, "-unreadname", "-test=false", ".")
	if run.code != exitClean || run.stderr != "" {
		t.Errorf("exit code %d, want %d with no output; stderr:\n%s", run.code, exitClean, run.stderr)
	}
}

// TestUnreadNameSkipsNamedFileRun covers a run on named files, which loads
// only those files. A name they declare can be read in a sibling file the run
// never loads, so reporting it would be a false positive, and a sibling test
// that does not parse must not fail the run.
func TestUnreadNameSkipsNamedFileRun(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		sources map[string]string
		files   []string
	}{
		{
			name: "constant read by an unloaded sibling",
			sources: map[string]string{
				fixtureFile: "package fixture\n\nconst (\n\tLimit     = 1\n\tbatchSize = 2\n)\n",
				"reader.go": "package fixture\n\nfunc Batch() int { return batchSize }\n",
			},
			files: []string{fixtureFile},
		},
		{
			name: "external test helper beside a broken sibling test",
			sources: map[string]string{
				fixtureFile:         "package fixture\n",
				"fixture_x_test.go": "package fixture_test\n\nfunc helper() {}\n",
				"broken_test.go":    "package fixture_test\n\nfunc TestBroken( {\n",
			},
			files: []string{fixtureFile, "fixture_x_test.go"},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			root := writeModule(t, testCase.sources)

			run := runTool(t, root, nil, append([]string{"-unreadname"}, testCase.files...)...)
			if run.code != exitClean || run.stderr != "" {
				t.Errorf("exit code %d, want %d with no output; stderr:\n%s", run.code, exitClean, run.stderr)
			}
		})
	}
}

// TestUnreadNameInRedirectedTestFile covers a //line directive before the
// package clause that makes a test helper's reported position look like it
// came from a non-test file.
func TestUnreadNameInRedirectedTestFile(t *testing.T) {
	t.Parallel()

	root := writeModule(t, map[string]string{
		fixtureFile: "package fixture\n",
		fixtureTestFile: `//line original.go:20:1
package fixture

func unusedHelper() {}
`,
	})

	run := runTool(t, root, nil, "-unreadname", ".")
	wantOnlyFinding(t, run, "original.go:22:6: func unusedHelper in a _test.go file is never read")
}

// TestUnreadNameNolintInBinary covers the binary's nolint wiring: a
// directive above a spec table silences that group, and an unread constant
// in the next group is still reported.
func TestUnreadNameNolintInBinary(t *testing.T) {
	t.Parallel()

	root := writeModule(t, map[string]string{
		fixtureFile: `package fixture

//nolint:unreadname // RFC 1035 record types.
const (
	typeA    = 1
	typeAAAA = 28
)

func Lookup() int { return typeA }

const (
	Limit  = 1
	unread = 2
)
`,
	})

	run := runTool(t, root, nil, "-unreadname", ".")
	wantOnlyFinding(t, run, "fixture.go:13:2: constant unread is never read")
}

// TestUnreadNameLocalImportInExternalTest covers GOPATH mode outside GOPATH,
// where an external test can import the package under test as ".". The go
// command resolves that to the package's directory, so the hook it calls is
// read even though "." is not the package's import path.
func TestUnreadNameLocalImportInExternalTest(t *testing.T) {
	t.Parallel()

	root := writeModule(t, map[string]string{
		hookFile:       "package hook\n\nconst (\n\tLimit  = 1\n\tunread = 2\n)\n",
		hookExportFile: "package hook\n\nfunc SetHook() {}\n",
		"hook_x_test.go": `package hook_test

import (
	"testing"

	p "."
)

func TestHook(t *testing.T) { p.SetHook() }
`,
	})

	env := []string{"GOPATH=" + t.TempDir(), "GO111MODULE=off", emptyGoFlags}
	run := runTool(t, root, env, "-unreadname", ".")
	wantOnlyFinding(t, run, "hook.go:5:2: constant unread is never read")
}

// TestUnreadNameVetOverlayExternalTest covers go vet -overlay replacing a
// file of the package. The go command hands vet the replacement's own path,
// so the external test that calls SetHook sits in another directory.
func TestUnreadNameVetOverlayExternalTest(t *testing.T) {
	t.Parallel()

	sources := map[string]string{
		hookFile:       "package hook\n\nconst (\n\tLimit  = 1\n\tunread = 2\n)\n",
		hookExportFile: "package hook\n\nfunc SetHook() {}\n",
		"hook_x_test.go": `package hook_test

import (
	"testing"

	"example.com/fixture"
)

func TestHook(t *testing.T) { hook.SetHook() }
`,
	}

	// A replacement named hook_test.go keeps the production file it replaces
	// out of the test-only check, since the vet config has no logical name.
	// One beside the package named _buffer_test.go does too, since Go never
	// loads a file whose name starts with _ as part of the package.
	cases := []struct {
		replaced, replacementName string
		besidePackage             bool
	}{
		{replaced: hookFile, replacementName: hookFile},
		{replaced: hookExportFile, replacementName: hookExportFile},
		{replaced: hookFile, replacementName: "hook_test.go"},
		{replaced: hookFile, replacementName: "_buffer_test.go", besidePackage: true},
	}

	// Each case uses its own module. go vet caches a package's diagnostics by
	// its directory and file bytes, which these cases otherwise share. A second
	// vet can read that entry before stdout is stored and exit 0 with no report.
	for _, testCase := range cases {
		t.Run(testCase.replaced+" as "+testCase.replacementName, func(t *testing.T) {
			t.Parallel()

			root := writeOverlayModule(t, sources)

			replacementDir := t.TempDir()
			if testCase.besidePackage {
				replacementDir = root
			}

			replacement := filepath.Join(replacementDir, testCase.replacementName)
			if err := os.WriteFile(replacement, []byte(sources[testCase.replaced]), 0o600); err != nil {
				t.Fatal(err)
			}

			run := vetWithOverlay(t, root, testCase.replaced, replacement)
			if !strings.Contains(run.stderr, "constant unread is never read") || strings.Contains(run.stderr, "SetHook") ||
				strings.Contains(run.stderr, "in a _test.go file") {
				t.Errorf("want the unread constant reported as production code and SetHook kept, exit code %d; stderr:\n%s", run.code, run.stderr)
			}
		})
	}
}

// TestUnreadNameVetOverlayRenamedAsm covers go vet -overlay backing a .s file
// with a replacement that has no extension or a .h one. The vet config lists
// it under that name and go build assembles it, so nothing shows it is
// assembly that reads const_stride. The float ratio has no assembly symbol,
// so its report proves the pass ran.
func TestUnreadNameVetOverlayRenamedAsm(t *testing.T) {
	t.Parallel()

	const asmFile = "stride.s"

	sources := map[string]string{
		fixtureFile: "package fixture\n\nconst (\n\tLimit  = 1\n\tstride = 2\n\tratio  = 0.5\n)\n",
		asmFile:     "#include \"textflag.h\"\n",
	}

	for _, replacementName := range []string{"stride", "stride.h"} {
		t.Run(replacementName, func(t *testing.T) {
			t.Parallel()

			root := writeOverlayModule(t, sources)

			replacement := filepath.Join(t.TempDir(), replacementName)
			if err := os.WriteFile(replacement, []byte("#define STRIDE const_stride\n"), 0o600); err != nil {
				t.Fatal(err)
			}

			run := vetWithOverlay(t, root, asmFile, replacement)
			if strings.Contains(run.stderr, "constant stride") || !strings.Contains(run.stderr, "constant ratio is never read") {
				t.Errorf("want ratio reported and stride kept, exit code %d; stderr:\n%s", run.code, run.stderr)
			}
		})
	}
}

// writeOverlayModule copies files into a fresh module.
// go vet caches a package by its directory and its file contents.
// TestUnreadNameVetOverlayExternalTest's overlays copy each replaced file,
// and TestUnreadNameVetOverlayRenamedAsm's subtests all write one stride.s
// replacement, so parallel vet runs in one directory share a cache entry,
// and one can read it before the other's stdout is stored.
func writeOverlayModule(t *testing.T, files map[string]string) string {
	t.Helper()

	return writeModule(t, maps.Clone(files))
}

// vetWithOverlay runs the binary under go vet in root, with an overlay that
// backs root's replaced file with the replacement path.
func vetWithOverlay(t *testing.T, root, replaced, replacement string) toolRun {
	t.Helper()

	// go vet keys the overlay by the package's path with symlinks resolved,
	// so a key under macOS's /var temp link, not /private/var, never matches.
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}

	overlay, err := json.Marshal(map[string]map[string]string{
		"Replace": {filepath.Join(resolvedRoot, replaced): replacement},
	})
	if err != nil {
		t.Fatal(err)
	}

	overlayPath := filepath.Join(t.TempDir(), "overlay.json")
	if err := os.WriteFile(overlayPath, overlay, 0o600); err != nil {
		t.Fatal(err)
	}

	cmd := exec.CommandContext(t.Context(), "go", "vet", "-vettool="+binaryPath, "-unreadname", "-overlay="+overlayPath, "./...")
	cmd.Dir = root

	return runCommand(t, cmd, []string{emptyGoFlags})
}

// wantOnlyFinding fails t unless run exited with findings and finding is its
// only output line.
func wantOnlyFinding(t *testing.T, run toolRun, finding string) {
	t.Helper()

	if run.code != exitFindings {
		t.Fatalf("exit code %d, want %d; stderr:\n%s", run.code, exitFindings, run.stderr)
	}

	lines := fileLines(run.stderr)
	if len(lines) != 1 || !strings.Contains(lines[0], finding) {
		t.Errorf("want only %q, got:\n%s", finding, run.stderr)
	}
}
