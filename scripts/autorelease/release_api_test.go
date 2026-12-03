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
	"strings"
	"sync"
	"testing"
)

const (
	// releaseAPIScript is the script under test, relative to this package.
	releaseAPIScript = "../release-api.sh"
	fakeToken        = "test-token-not-real"
	fakeRepository   = "chadit/cairnlint"
	fakeBranch       = "main"
	dispatchPath     = "/repos/" + fakeRepository + "/actions/workflows/release.yml/dispatches"
)

type seenRequest struct {
	method        string
	path          string
	authorization string
	body          string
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

func newFakeAPI(t *testing.T, responses map[string]fakeResponse) *fakeAPI {
	t.Helper()

	api := &fakeAPI{responses: responses}
	api.server = httptest.NewServer(http.HandlerFunc(api.serve))
	t.Cleanup(api.server.Close)

	return api
}

func (api *fakeAPI) serve(writer http.ResponseWriter, request *http.Request) {
	body, _ := io.ReadAll(request.Body)

	api.mu.Lock()
	api.seen = append(api.seen, seenRequest{
		method:        request.Method,
		path:          request.URL.RequestURI(),
		authorization: request.Header.Get("Authorization"),
		body:          string(body),
	})
	api.mu.Unlock()

	response, ok := api.responses[request.URL.RequestURI()]
	if !ok {
		http.NotFound(writer, request)

		return
	}

	if response.status == http.StatusFound {
		writer.Header().Set("Location", "/elsewhere")
	}

	writer.WriteHeader(response.status)
	_, _ = io.WriteString(writer, response.body)
}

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

func commitPath(sha string) string { return "/repos/" + fakeRepository + "/commits/" + sha }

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

func TestDispatchStartsTheReleaseWorkflow(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		status   int
		wantCode int
	}{
		{name: "204 no content starts the release", status: http.StatusNoContent, wantCode: 0},
		{name: "200 with run details starts the release", status: http.StatusOK, wantCode: 0},
		{name: "422 rejected fails", status: http.StatusUnprocessableEntity, wantCode: 1},
		{name: "302 redirect fails", status: http.StatusFound, wantCode: 1},
		{name: "503 unavailable fails without a retry", status: http.StatusServiceUnavailable, wantCode: 1},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			api := newFakeAPI(t, map[string]fakeResponse{dispatchPath: {status: testCase.status}})

			code, stderr := runReleaseAPI(t, api, "dispatch", fakeBranch, ownerSHA)
			if code != testCase.wantCode {
				t.Errorf("dispatch exit code %d on HTTP %d, want %d; stderr:\n%s", code, testCase.status, testCase.wantCode, stderr)
			}

			requests := api.requests()
			if len(requests) != 1 {
				t.Fatalf("fake API got %d requests, want exactly 1 dispatch with no retry", len(requests))
			}

			assertDispatchRequest(t, requests[0])
		})
	}
}

func assertDispatchRequest(t *testing.T, seen seenRequest) {
	t.Helper()

	if seen.method != http.MethodPost || seen.path != dispatchPath {
		t.Errorf("request = %s %s, want POST %s", seen.method, seen.path, dispatchPath)
	}

	if seen.authorization != "Bearer "+fakeToken {
		t.Errorf("Authorization = %q, want the token as a bearer", seen.authorization)
	}

	var body struct {
		Inputs map[string]string `json:"inputs"`
		Ref    string            `json:"ref"`
	}

	if err := json.Unmarshal([]byte(seen.body), &body); err != nil {
		t.Fatalf("dispatch body %q is not JSON: %v", seen.body, err)
	}

	want := map[string]string{"bump": "minor", "ref": ownerSHA}
	if body.Ref != fakeBranch || len(body.Inputs) != len(want) || body.Inputs["bump"] != want["bump"] ||
		body.Inputs["ref"] != want["ref"] {
		t.Errorf("dispatch body = %s, want ref %q and inputs %v", seen.body, fakeBranch, want)
	}
}

func TestDispatchRejectsAnInvalidSHAWithoutCalling(t *testing.T) {
	t.Parallel()

	api := newFakeAPI(t, map[string]fakeResponse{dispatchPath: {status: http.StatusNoContent}})

	if code, _ := runReleaseAPI(t, api, "dispatch", fakeBranch, `abc","inputs":{}`); code == 0 {
		t.Errorf("dispatch accepted a SHA that would break out of the JSON body")
	}

	if requests := api.requests(); len(requests) != 0 {
		t.Errorf("fake API got %d requests for an invalid SHA, want none", len(requests))
	}
}

// fakeCurl stands in for curl. It logs its arguments one per line, copies any
// header file it was handed by descriptor, and answers 204 to a dispatch.
const fakeCurl = `#!/usr/bin/env bash
set -euo pipefail
log_dir="$(dirname "$0")"
printf '%s\n' "$@" >>"${log_dir}/argv.log"
for arg in "$@"; do
	if [[ "$arg" == @/dev/fd/* ]]; then
		cat "${arg#@}" >>"${log_dir}/headers.log"
	fi
done
if [[ " $* " == *" --write-out "* ]]; then
	printf '204'
	exit 0
fi
printf '[]'
`

func TestTokenNeverInCurlArguments(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(binDir, "curl"), []byte(fakeCurl), 0o700); err != nil {
		t.Fatalf("write fake curl: %v", err)
	}

	path := binDir + string(os.PathListSeparator) + os.Getenv("PATH")
	workDir := t.TempDir()
	commits := writeCommits(t, workDir, ownerSHA)

	for _, args := range [][]string{
		{"records", commits, filepath.Join(workDir, "records.json")},
		{"dispatch", fakeBranch, ownerSHA},
	} {
		if code, stderr := runReleaseAPIWithPath(t, "http://127.0.0.1:9", path, args...); code != 0 {
			t.Fatalf("%s exit code %d with the fake curl, want 0; stderr:\n%s", args[0], code, stderr)
		}
	}

	argv, err := os.ReadFile(filepath.Join(binDir, "argv.log"))
	if err != nil {
		t.Fatalf("read fake curl argument log: %v", err)
	}

	if bytes.Contains(argv, []byte(fakeToken)) {
		t.Errorf("curl arguments contain the token:\n%s", argv)
	}

	headers, err := os.ReadFile(filepath.Join(binDir, "headers.log"))
	if err != nil {
		t.Fatalf("read fake curl header log: %v", err)
	}

	wantCalls := 3 // the commit and pull request calls, then the dispatch
	if got := bytes.Count(headers, []byte("Authorization: Bearer "+fakeToken)); got != wantCalls {
		t.Errorf("token reached curl through a descriptor %d time(s), want %d:\n%s", got, wantCalls, headers)
	}
}
