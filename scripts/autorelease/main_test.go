package main_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	owner    = "chadit"
	stranger = "stranger"
	lastTag  = "v0.25.0"
)

// The decision file contents a release and a skip write.
const (
	wantRelease = "decision=release\n"
	wantSkip    = "decision=skip\n"
)

const (
	ownerSHA       = "1111111aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	strangerSHA    = "2222222bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	mergeSHA       = "3333333ccccccccccccccccccccccccccccccccc"
	secondOwnerSHA = "4444444ddddddddddddddddddddddddddddddddd"
)

// webFlowLogin is the account GitHub commits as when it merges a pull request.
const webFlowLogin = "web-flow"

// noAccount and emptyAccount stand for the null and the empty object the API
// sends when no GitHub account matches a commit identity.
const (
	noAccount    = ""
	emptyAccount = "{}"
)

type fixturePull struct {
	opener string
	number int
}

type fixtureCommit struct {
	sha       string
	author    string
	committer string
	pulls     []fixturePull
}

// apiAccount renders a user object the way the REST API does, or null.
func apiAccount(login string) string {
	if login == noAccount {
		return "null"
	}

	if login == emptyAccount {
		return emptyAccount
	}

	accountType := "User"
	if strings.HasSuffix(login, "[bot]") {
		accountType = "Bot"
	}

	return fmt.Sprintf(`{"login": %q, "type": %q}`, login, accountType)
}

// apiRecord renders one commit the way the CI fetch step writes it: the
// commit response, which the API pretty-prints over many lines, then the pull
// requests. The git author email is always the owner's, because GitHub shows
// the owner's account for any commit that claims that email.
func apiRecord(commit fixtureCommit) string {
	pulls := make([]string, 0, len(commit.pulls))
	for _, pull := range commit.pulls {
		pulls = append(pulls, fmt.Sprintf(`{"number": %d, "user": %s}`, pull.number, apiAccount(pull.opener)))
	}

	return fmt.Sprintf(`{"commit":{
  "sha": %q,
  "commit": {"author": {"name": "Chad", "email": "187918+chadit@users.noreply.github.com"}},
  "author": %s,
  "committer": %s
},"pulls":[%s]}
`, commit.sha, apiAccount(commit.author), apiAccount(commit.committer), strings.Join(pulls, ","))
}

// ownerPulls returns count pull requests the owner opened.
func ownerPulls(count int) []fixturePull {
	pulls := make([]fixturePull, 0, count)
	for number := 1; number <= count; number++ {
		pulls = append(pulls, fixturePull{opener: owner, number: number})
	}

	return pulls
}

type runResult struct {
	stdout   string
	stderr   string
	decision string
	exitCode int
	wrote    bool
}

// buildProgram compiles the program once for a test and its subtests, so each
// case runs it the way CI does instead of calling into package main.
func buildProgram(t *testing.T) string {
	t.Helper()

	binary := filepath.Join(t.TempDir(), "autorelease")

	build := exec.CommandContext(t.Context(), "go", "build", "-o", binary, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build autorelease: %v\n%s", err, out)
	}

	return binary
}

// exitCodeOf returns the program's exit status, and fails the test when the
// program could not be started at all.
func exitCodeOf(t *testing.T, runErr error) int {
	t.Helper()

	if runErr == nil {
		return 0
	}

	exitErr, ok := errors.AsType[*exec.ExitError](runErr)
	if !ok {
		t.Fatalf("run autorelease: %v", runErr)
	}

	return exitErr.ExitCode()
}

// runDecision runs the program on input and returns its exit code, what it
// printed, whether it wrote a decision file, and that file's contents.
func runDecision(t *testing.T, binary, releasedIn, input string) runResult {
	t.Helper()

	dir := t.TempDir()
	inputPath := filepath.Join(dir, "records.json")
	outputPath := filepath.Join(dir, "decision")

	if err := os.WriteFile(inputPath, []byte(input), 0o600); err != nil {
		t.Fatalf("write input: %v", err)
	}

	var stdout, stderr bytes.Buffer

	cmd := exec.CommandContext(t.Context(), binary,
		"-owner", owner, "-since", lastTag, "-released-in", releasedIn,
		"-input", inputPath, "-output", outputPath)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	result := runResult{exitCode: exitCodeOf(t, cmd.Run())}

	content, readErr := os.ReadFile(outputPath)
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		t.Fatalf("read decision file: %v", readErr)
	}

	result.stdout = stdout.String()
	result.stderr = stderr.String()
	result.decision = string(content)
	result.wrote = readErr == nil

	return result
}

func TestReleaseDecision(t *testing.T) {
	t.Parallel()

	binary := buildProgram(t)
	ownerPull := []fixturePull{{opener: owner, number: 5}}

	cases := []struct {
		name       string
		releasedIn string
		input      string
		want       string
	}{
		{
			name: "every commit is the owner's direct push",
			input: apiRecord(fixtureCommit{sha: ownerSHA, author: owner, committer: owner}) +
				apiRecord(fixtureCommit{sha: secondOwnerSHA, author: owner, committer: owner}),
			want: wantRelease,
		},
		{
			name: "web-flow merge commit of the owner's pull request and the commit it merged",
			input: apiRecord(fixtureCommit{sha: mergeSHA, author: owner, committer: webFlowLogin, pulls: ownerPull}) +
				apiRecord(fixtureCommit{sha: ownerSHA, author: owner, committer: owner, pulls: ownerPull}),
			want: wantRelease,
		},
		{
			name:  "no commits since the last release tag",
			input: "",
			want:  wantSkip,
		},
		{
			name:       "commit already contained in a release tag",
			releasedIn: "v0.26.0",
			input:      apiRecord(fixtureCommit{sha: ownerSHA, author: owner, committer: owner}),
			want:       wantSkip,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got := runDecision(t, binary, testCase.releasedIn, testCase.input)
			if got.exitCode != 0 {
				t.Fatalf("exit code %d, want 0; stdout:\n%s\nstderr:\n%s", got.exitCode, got.stdout, got.stderr)
			}

			if got.decision != testCase.want {
				t.Errorf("decision file = %q, want %q", got.decision, testCase.want)
			}

			if got.stdout != "" {
				t.Errorf("stdout = %q, want no annotations", got.stdout)
			}
		})
	}
}

func TestReleaseHold(t *testing.T) {
	t.Parallel()

	const heldPrefix = "::error title=Release held::commit 2222222: "

	binary := buildProgram(t)

	cases := []struct {
		name  string
		input string
		// wantReasons follow heldPrefix in the annotation for each problem.
		wantReasons []string
	}{
		{
			name: "one commit squash-merged from another account's pull request",
			input: apiRecord(fixtureCommit{sha: ownerSHA, author: owner, committer: owner}) +
				apiRecord(fixtureCommit{
					sha: strangerSHA, author: stranger, committer: webFlowLogin,
					pulls: []fixturePull{{opener: stranger, number: 9}},
				}),
			wantReasons: []string{"author is stranger", "pull request #9 author is stranger"},
		},
		{
			name: "bot commit",
			input: apiRecord(fixtureCommit{
				sha: strangerSHA, author: "dependabot[bot]", committer: webFlowLogin,
				pulls: []fixturePull{{opener: "dependabot[bot]", number: 3}},
			}),
			wantReasons: []string{"author is dependabot[bot]", "pull request #3 author is dependabot[bot]"},
		},
		{
			name:        "commit with no GitHub account",
			input:       apiRecord(fixtureCommit{sha: strangerSHA, author: noAccount, committer: noAccount}),
			wantReasons: []string{"author has no GitHub account", "committer has no GitHub account"},
		},
		{
			name: "owner email on a commit whose pull request another account opened",
			input: apiRecord(fixtureCommit{
				sha: strangerSHA, author: owner, committer: owner,
				pulls: []fixturePull{{opener: stranger, number: 7}},
			}),
			wantReasons: []string{"pull request #7 author is stranger"},
		},
		{
			name:        "commit committed by another account",
			input:       apiRecord(fixtureCommit{sha: strangerSHA, author: owner, committer: stranger}),
			wantReasons: []string{"committer is stranger"},
		},
		{
			name:  "web-flow commit with no pull request",
			input: apiRecord(fixtureCommit{sha: strangerSHA, author: owner, committer: webFlowLogin}),
			wantReasons: []string{
				"committer is web-flow but no pull request was found. If the merge just happened, " +
					"re-run the check once GitHub links it; a web edit on the default branch needs a release cut by hand",
			},
		},
		{
			name: "a full page of 100 pull requests",
			input: apiRecord(fixtureCommit{
				sha: strangerSHA, author: owner, committer: owner, pulls: ownerPulls(100),
			}),
			wantReasons: []string{"has 100 or more pull requests, more than the one page the check reads"},
		},
		{
			name:        "author sent as an empty account object",
			input:       apiRecord(fixtureCommit{sha: strangerSHA, author: emptyAccount, committer: owner}),
			wantReasons: []string{"author has no GitHub account"},
		},
		{
			name:        "login that only starts with the owner's login",
			input:       apiRecord(fixtureCommit{sha: strangerSHA, author: owner + "x", committer: owner}),
			wantReasons: []string{"author is chaditx"},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got := runDecision(t, binary, "", testCase.input)
			if got.exitCode != 1 {
				t.Fatalf("exit code %d, want 1 so the run fails; stderr:\n%s", got.exitCode, got.stderr)
			}

			if got.wrote {
				t.Errorf("hold wrote decision file %q, want none so the release job cannot run", got.decision)
			}

			lines := strings.Split(strings.TrimSuffix(got.stdout, "\n"), "\n")
			wantSummary := fmt.Sprintf("::error title=Release held::%d problem(s) in the commits since %s.",
				len(testCase.wantReasons), lastTag)

			if len(lines) != len(testCase.wantReasons)+1 || !strings.HasPrefix(lines[len(lines)-1], wantSummary) {
				t.Fatalf("stdout:\n%s\nwant %d commit annotations then a summary starting %q",
					got.stdout, len(testCase.wantReasons), wantSummary)
			}

			for i, reason := range testCase.wantReasons {
				if lines[i] != heldPrefix+reason {
					t.Errorf("annotation %d = %q, want %q", i, lines[i], heldPrefix+reason)
				}
			}
		})
	}
}

func TestMalformedInputReleasesNothing(t *testing.T) {
	t.Parallel()

	binary := buildProgram(t)

	cases := []struct {
		name  string
		input string
	}{
		{
			name:  "record without a pull request list",
			input: `{"commit": {"sha": "` + ownerSHA + `", "author": {"login": "chadit"}, "committer": {"login": "chadit"}}}`,
		},
		{
			name:  "record without a commit sha",
			input: `{"commit": {"author": {"login": "chadit"}, "committer": {"login": "chadit"}}, "pulls": []}`,
		},
		{
			name:  "truncated record",
			input: apiRecord(fixtureCommit{sha: ownerSHA, author: owner, committer: owner})[:40],
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got := runDecision(t, binary, "", testCase.input)
			if got.exitCode == 0 {
				t.Fatalf("exit code 0 on malformed input, want a failure; decision %q", got.decision)
			}

			if got.wrote {
				t.Errorf("malformed input wrote decision file %q, want none", got.decision)
			}
		})
	}
}
