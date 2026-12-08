package main_test

import (
	"strings"
	"testing"
)

const (
	fixtureFile     = "fixture.go"
	fixtureTestFile = "fixture_test.go"
)

// TestUnreadNameWithoutTestPackages covers a build that only loads the plain
// package, even though a sibling test file reads one of its constants.
func TestUnreadNameWithoutTestPackages(t *testing.T) {
	t.Parallel()

	root := writeModule(t, map[string]string{
		fixtureFile: `package fixture

const (
	Limit = 1
	unread = 2
	usedByTest = 3
)
`,
		fixtureTestFile: `package fixture

var _ = usedByTest
`,
		"_scratch_test.go": "package fixture\n\nfunc incomplete(\n",
	})

	run := runTool(t, root, nil, "-unreadname", "-test=false", ".")
	if run.code != exitFindings {
		t.Fatalf("exit code %d, want %d with the unread constant finding; stderr:\n%s", run.code, exitFindings, run.stderr)
	}

	lines := fileLines(run.stderr)
	if len(lines) != 1 || !strings.Contains(lines[0], "fixture.go:5:2: constant unread is never read") {
		t.Errorf("want only the unread constant finding, got:\n%s", run.stderr)
	}
}

// TestUnreadNameSkipsSiblingTestsWithNothingToReport covers a plain package
// with no candidate names, whose sibling test file does not parse. Only a
// candidate needs the sibling tests' reads.
func TestUnreadNameSkipsSiblingTestsWithNothingToReport(t *testing.T) {
	t.Parallel()

	root := writeModule(t, map[string]string{
		fixtureFile:     "package fixture\n\nfunc Run() {}\n",
		fixtureTestFile: "package fixture\n\nfunc TestRun( {\n",
	})

	run := runTool(t, root, nil, "-unreadname", "-test=false", ".")
	if run.code != exitClean || run.stderr != "" {
		t.Errorf("exit code %d, want %d with no output; stderr:\n%s", run.code, exitClean, run.stderr)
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
	if run.code != exitFindings {
		t.Fatalf("exit code %d, want %d with the unread helper finding; stderr:\n%s", run.code, exitFindings, run.stderr)
	}

	lines := fileLines(run.stderr)
	if len(lines) != 1 || !strings.Contains(lines[0], "original.go:22:6: func unusedHelper in a _test.go file is never read") {
		t.Errorf("want only the unread helper finding at its adjusted position, got:\n%s", run.stderr)
	}
}
