package main_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

const (
	// releaseAPIScript is the script under test, relative to this package.
	releaseAPIScript = "../release-api.sh"
	fakeToken        = "test-token-not-real"
	fakeRepository   = "chadit/cairnlint"
)

type seenRequest struct {
	path          string
	authorization string
}

type fakeResponse struct {
	body   string
	status int
}

// fakeAPI answers on 127.0.0.1 from a fixed table of paths and records every
// request it gets. A path missing from the table answers 404.
type fakeAPI struct {
	server    *httptest.Server
	responses map[string]fakeResponse
	seen      []seenRequest
	mu        sync.Mutex
}

// newFakeAPI starts a server that answers 404 for a path missing from
// responses, and closes it when the test ends.
func newFakeAPI(t *testing.T, responses map[string]fakeResponse) *fakeAPI {
	t.Helper()

	api := &fakeAPI{responses: responses}
	api.server = httptest.NewServer(http.HandlerFunc(api.serve))
	t.Cleanup(api.server.Close)

	return api
}

// serve records the request before it looks up a response, so a test also
// sees requests for unknown paths.
func (api *fakeAPI) serve(writer http.ResponseWriter, request *http.Request) {
	api.mu.Lock()
	api.seen = append(api.seen, seenRequest{
		path:          request.URL.RequestURI(),
		authorization: request.Header.Get("Authorization"),
	})
	api.mu.Unlock()

	response, ok := api.responses[request.URL.RequestURI()]
	if !ok {
		http.NotFound(writer, request)

		return
	}

	writer.WriteHeader(response.status)
	_, _ = io.WriteString(writer, response.body)
}

// requests returns a copy, because the server's goroutines can still add to
// the original.
func (api *fakeAPI) requests() []seenRequest {
	api.mu.Lock()
	defer api.mu.Unlock()

	return append([]seenRequest(nil), api.seen...)
}

// runReleaseAPI runs the script against the fake API with a fake token and
// returns its exit code and stderr.
func runReleaseAPI(t *testing.T, api *fakeAPI, args ...string) (int, string) {
	t.Helper()

	return runReleaseAPIWithPath(t, api.server.URL, os.Getenv("PATH"), args...)
}

// runReleaseAPIWithPath runs the script with the given API root and PATH. The
// proxy variables are dropped and loopback is excluded from any proxy, so the
// fake token never leaves this machine.
func runReleaseAPIWithPath(t *testing.T, apiURL, path string, args ...string) (int, string) {
	t.Helper()

	var stderr bytes.Buffer

	cmd := exec.CommandContext(t.Context(), releaseAPIScript, args...)

	cmd.Env = append(environWithoutProxy(),
		"PATH="+path, "NO_PROXY=127.0.0.1,localhost", "no_proxy=127.0.0.1,localhost",
		"GH_TOKEN="+fakeToken, "GITHUB_API_URL="+apiURL, "GITHUB_REPOSITORY="+fakeRepository)
	cmd.Stderr = &stderr

	return exitCodeOf(t, cmd.Run()), stderr.String()
}

// environWithoutProxy returns this process's environment minus every variable
// curl reads a proxy from.
func environWithoutProxy() []string {
	proxyNames := []string{"http_proxy", "https_proxy", "all_proxy", "no_proxy"}

	var environ []string

	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if !slices.Contains(proxyNames, strings.ToLower(name)) {
			environ = append(environ, entry)
		}
	}

	return environ
}

// commitPath returns the path the script requests for one commit, which is
// also the key of its canned response.
func commitPath(sha string) string { return "/repos/" + fakeRepository + "/commits/" + sha }

// pullsPath includes the query string, because the fake matches on the whole
// request URI.
func pullsPath(sha string) string { return commitPath(sha) + "/pulls?per_page=100" }

// ownerResponses answers both calls for each SHA the way the API does for a
// commit the owner pushed through their own pull request.
func ownerResponses(shas ...string) map[string]fakeResponse {
	responses := make(map[string]fakeResponse, 2*len(shas))
	for _, sha := range shas {
		responses[commitPath(sha)] = fakeResponse{
			status: http.StatusOK,
			body:   `{"sha": "` + sha + `",` + "\n" + `"author": {"login": "chadit"}, "committer": {"login": "web-flow"}}`,
		}
		responses[pullsPath(sha)] = fakeResponse{
			status: http.StatusOK,
			body:   `[{"number": 5, "user": {"login": "chadit"}}]`,
		}
	}

	return responses
}

// writeCommits writes the commit list the CI range step hands the script.
func writeCommits(t *testing.T, dir string, shas ...string) string {
	t.Helper()

	path := filepath.Join(dir, "commits")

	content := strings.Join(shas, "\n") + "\n"

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write commits file: %v", err)
	}

	return path
}

func TestRecordsWritesOneRecordPerCommit(t *testing.T) {
	t.Parallel()

	api := newFakeAPI(t, ownerResponses(ownerSHA, mergeSHA))
	dir := t.TempDir()
	output := filepath.Join(dir, "records.json")

	code, stderr := runReleaseAPI(t, api, "records", writeCommits(t, dir, ownerSHA, mergeSHA), output)
	if code != 0 {
		t.Fatalf("records exit code %d, want 0; stderr:\n%s", code, stderr)
	}

	content, err := os.ReadFile(output)
	if err != nil {
		t.Fatalf("read records: %v", err)
	}

	decoder := json.NewDecoder(bytes.NewReader(content))

	for _, wantSHA := range []string{ownerSHA, mergeSHA} {
		var record struct {
			Commit struct {
				SHA string `json:"sha"`
			} `json:"commit"`
			Pulls []json.RawMessage `json:"pulls"`
		}

		if err := decoder.Decode(&record); err != nil {
			t.Fatalf("decode record for %s: %v\nrecords:\n%s", wantSHA, err, content)
		}

		if record.Commit.SHA != wantSHA || len(record.Pulls) != 1 {
			t.Errorf("record = sha %q with %d pull(s), want sha %q with its 1 pull", record.Commit.SHA, len(record.Pulls), wantSHA)
		}
	}

	if decoder.More() {
		t.Errorf("records hold more than the 2 commits listed:\n%s", content)
	}

	for _, seen := range api.requests() {
		if seen.authorization != "Bearer "+fakeToken {
			t.Errorf("request %s sent Authorization %q, want the token as a bearer", seen.path, seen.authorization)
		}
	}
}

func TestRecordsFeedTheDecision(t *testing.T) {
	t.Parallel()

	api := newFakeAPI(t, ownerResponses(ownerSHA))
	dir := t.TempDir()
	output := filepath.Join(dir, "records.json")

	if code, stderr := runReleaseAPI(t, api, "records", writeCommits(t, dir, ownerSHA), output); code != 0 {
		t.Fatalf("records exit code %d, want 0; stderr:\n%s", code, stderr)
	}

	content, err := os.ReadFile(output)
	if err != nil {
		t.Fatalf("read records: %v", err)
	}

	got := runDecision(t, buildProgram(t), "", string(content))
	if got.exitCode != 0 || got.decision != wantRelease {
		t.Errorf("decision on the script's records = exit %d, %q, want exit 0, release; stdout:\n%s\nstderr:\n%s",
			got.exitCode, got.decision, got.stdout, got.stderr)
	}
}

func TestRecordsHTTPErrorLeavesNoRecords(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		broken string
	}{
		{name: "commit call fails", broken: commitPath(mergeSHA)},
		{name: "pull request call fails", broken: pullsPath(mergeSHA)},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			responses := ownerResponses(ownerSHA, mergeSHA)
			responses[testCase.broken] = fakeResponse{status: http.StatusForbidden, body: `{"message": "denied"}`}
			api := newFakeAPI(t, responses)

			dir := t.TempDir()
			commits := writeCommits(t, dir, ownerSHA, mergeSHA)
			output := filepath.Join(dir, "records.json")

			code, _ := runReleaseAPI(t, api, "records", commits, output)
			if code == 0 {
				t.Fatalf("records exit code 0 after HTTP 403 on %s, want a failure", testCase.broken)
			}

			if _, err := os.Stat(output); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("records file exists after a failed call (stat error %v), want none", err)
			}

			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatalf("list output directory: %v", err)
			}

			if len(entries) != 1 {
				t.Errorf("output directory holds %d entries, want only the commits file", len(entries))
			}
		})
	}
}

// fakeCurl stands in for curl. It logs its arguments, copies any header file
// handed to it by descriptor, and answers each call from the next
// "EXIT_CODE HTTP_STATUS" line of the plan file beside it, or 0 and 200 once
// the plan runs out. A timeout prints part of a body, as real curl does when a
// transfer breaks off.
const fakeCurl = `#!/usr/bin/env bash
set -euo pipefail
log_dir="$(dirname "$0")"
printf '%s\n' "$@" >>"${log_dir}/argv.log"
write_out=""
previous=""
for arg in "$@"; do
	if [[ "$arg" == @/dev/fd/* ]]; then
		cat "${arg#@}" >>"${log_dir}/headers.log"
	fi
	if [[ "$previous" == --write-out ]]; then
		write_out="$arg"
	fi
	previous="$arg"
done
exit_code=0
status=200
plan="${log_dir}/plan"
if [[ -s "$plan" ]]; then
	read -r exit_code status <"$plan"
	tail -n +2 "$plan" >"${plan}.next"
	mv "${plan}.next" "$plan"
fi
case "$exit_code" in
0) printf '[]' ;;
28) printf '{"partial' ;;
esac
printf '%s' "${write_out//'%{http_code}'/$status}"
if [[ "$exit_code" != 0 ]]; then
	echo "curl: (${exit_code}) fake failure" >&2
fi
exit "$exit_code"
`

// fakeSleep stands in for sleep, so a retry costs no time, and logs each wait.
const fakeSleep = `#!/usr/bin/env bash
printf '%s\n' "$1" >>"$(dirname "$0")/sleep.log"
`

// installFakeTools writes the fake curl, the fake sleep, and the curl plan into
// a fresh directory and returns it with a PATH that finds the fakes first.
func installFakeTools(t *testing.T, plan []string) (string, string) {
	t.Helper()

	binDir := t.TempDir()

	files := map[string]string{"curl": fakeCurl, "sleep": fakeSleep}
	if len(plan) > 0 {
		files["plan"] = strings.Join(plan, "\n") + "\n"
	}

	for name, content := range files {
		if err := os.WriteFile(filepath.Join(binDir, name), []byte(content), 0o700); err != nil {
			t.Fatalf("write fake %s: %v", name, err)
		}
	}

	return binDir, binDir + string(os.PathListSeparator) + os.Getenv("PATH")
}

// curlCalls counts the calls the fake curl got, one Authorization header each.
func curlCalls(t *testing.T, binDir string) int {
	t.Helper()

	headers, err := os.ReadFile(filepath.Join(binDir, "headers.log"))
	if err != nil {
		t.Fatalf("read fake curl header log: %v", err)
	}

	return bytes.Count(headers, []byte("Authorization: Bearer "+fakeToken))
}

func TestTokenNeverInCurlArguments(t *testing.T) {
	t.Parallel()

	binDir, path := installFakeTools(t, nil)
	workDir := t.TempDir()
	commits := writeCommits(t, workDir, ownerSHA)

	code, stderr := runReleaseAPIWithPath(t, "http://127.0.0.1:9", path, "records", commits, filepath.Join(workDir, "records.json"))
	if code != 0 {
		t.Fatalf("records exit code %d with the fake curl, want 0; stderr:\n%s", code, stderr)
	}

	argv, err := os.ReadFile(filepath.Join(binDir, "argv.log"))
	if err != nil {
		t.Fatalf("read fake curl argument log: %v", err)
	}

	if bytes.Contains(argv, []byte(fakeToken)) {
		t.Errorf("curl arguments contain the token:\n%s", argv)
	}

	wantCalls := 2 // the commit and pull request calls
	if got := curlCalls(t, binDir); got != wantCalls {
		t.Errorf("token reached curl through a descriptor %d time(s), want %d", got, wantCalls)
	}
}

// TestRecordsRetriesOnlyWhatARetryCanChange drives the commit call through the
// plan; the pull request call that follows always succeeds.
func TestRecordsRetriesOnlyWhatARetryCanChange(t *testing.T) {
	t.Parallel()

	// refused is the plan line for curl's exit 7, which a refused connection
	// gives before any HTTP status exists.
	const refused = "7 000"

	cases := []struct {
		name       string
		plan       []string
		wantCalls  int
		wantSleeps int
		wantOK     bool
	}{
		{name: "refused connection is retried", plan: []string{refused}, wantCalls: 3, wantSleeps: 1, wantOK: true},
		{name: "timeout is retried and its partial body dropped", plan: []string{"28 000"}, wantCalls: 3, wantSleeps: 1, wantOK: true},
		{name: "HTTP 503 is retried", plan: []string{"22 503"}, wantCalls: 3, wantSleeps: 1, wantOK: true},
		{name: "HTTP 429 is retried", plan: []string{"22 429"}, wantCalls: 3, wantSleeps: 1, wantOK: true},
		{name: "two refusals then an answer", plan: []string{refused, refused}, wantCalls: 4, wantSleeps: 2, wantOK: true},
		{name: "three refusals fail", plan: []string{refused, refused, refused}, wantCalls: 3, wantSleeps: 2},
		{name: "HTTP 404 fails at once", plan: []string{"22 404"}, wantCalls: 1},
		{name: "HTTP 401 fails at once", plan: []string{"22 401"}, wantCalls: 1},
		{name: "unresolved host fails at once", plan: []string{"6 000"}, wantCalls: 1},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			binDir, path := installFakeTools(t, testCase.plan)
			workDir := t.TempDir()
			output := filepath.Join(workDir, "records.json")

			code, stderr := runReleaseAPIWithPath(t, "http://127.0.0.1:9", path,
				"records", writeCommits(t, workDir, ownerSHA), output)
			if (code == 0) != testCase.wantOK {
				t.Fatalf("records exit code %d, want success %v; stderr:\n%s", code, testCase.wantOK, stderr)
			}

			if got := curlCalls(t, binDir); got != testCase.wantCalls {
				t.Errorf("curl ran %d time(s), want %d; stderr:\n%s", got, testCase.wantCalls, stderr)
			}

			assertJitteredWaits(t, binDir, testCase.wantSleeps)

			if testCase.wantSleeps > 0 && !strings.Contains(stderr, "W: GET commits/"+ownerSHA+" attempt 1 of 3 failed") {
				t.Errorf("stderr does not warn about the retried attempt:\n%s", stderr)
			}

			assertRecordsOutput(t, output, testCase.wantOK)
		})
	}
}

// assertJitteredWaits checks that the script slept want times and that the
// wait after attempt N lies between 5N and 5N+5 seconds.
func assertJitteredWaits(t *testing.T, binDir string, want int) {
	t.Helper()

	content, err := os.ReadFile(filepath.Join(binDir, "sleep.log"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read fake sleep log: %v", err)
	}

	waits := strings.Fields(string(content))
	if len(waits) != want {
		t.Fatalf("slept %d time(s) %v, want %d", len(waits), waits, want)
	}

	for index, wait := range waits {
		seconds, err := strconv.Atoi(wait)
		attempt := index + 1

		if err != nil || seconds < 5*attempt || seconds > 5*attempt+5 {
			t.Errorf("wait after attempt %d = %q, want whole seconds from %d to %d", attempt, wait, 5*attempt, 5*attempt+5)
		}
	}
}

// assertRecordsOutput checks that a run that succeeded wrote exactly the
// answered bodies, and that a failed run wrote no records file.
func assertRecordsOutput(t *testing.T, output string, wantOK bool) {
	t.Helper()

	content, err := os.ReadFile(output)
	if !wantOK {
		if !errors.Is(err, os.ErrNotExist) {
			t.Errorf("records file exists after a failed run (read error %v), want none", err)
		}

		return
	}

	if err != nil {
		t.Fatalf("read records: %v", err)
	}

	if want := `{"commit":[],"pulls":[]}` + "\n"; string(content) != want {
		t.Errorf("records = %q, want %q", content, want)
	}
}
