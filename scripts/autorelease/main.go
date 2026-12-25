// Command autorelease decides whether CI may cut a minor release of the commit
// it just passed on, or must hold the release for the repository owner.
//
// It reads one JSON object per commit since the last release tag from the
// -input file. The object holds two GitHub REST responses: "commit" from
// GET /repos/{owner}/{repo}/commits/{sha}, and "pulls" from
// GET /repos/{owner}/{repo}/commits/{sha}/pulls, which lists the merged pull
// request that brought the commit onto the default branch.
// `scripts/release-api.sh records` gathers them in CI, so this program needs no
// token and makes no request.
//
// Every commit must pass three checks, or nothing is released:
//
//   - its author is the owner's GitHub account
//   - its committer is the owner's account or web-flow
//   - every pull request that brought it in was opened by the owner
//
// An author email proves nothing, because anyone can write any email into a
// commit and GitHub then shows the matching account. The pull request check
// covers the only way an account without write access gets a commit onto the
// default branch. A commit the owner committed with no pull request was pushed
// directly, which takes write access, so it passes.
//
// web-flow is the account GitHub commits as when it makes a commit for a user:
// a merge, squash, or rebase from the web page or `gh pr merge`, and an edit in
// the web editor. The author of such a commit is still the user who asked for
// it, so a web-flow committer is not treated as another account, and the
// author and pull request checks decide. Any other committer holds. A web-flow
// commit with no pull request holds too: either GitHub has not linked the
// merge to its pull request yet, or it is a web edit, and the lookup cannot
// tell those apart from a stranger's merge it missed.
//
// The fetch reads one page of up to pullsPageSize pull requests per commit, so
// a full page holds, because a pull request past it would go unchecked.
//
// The decision goes to the -output file as decision=release or decision=skip,
// the line format $GITHUB_OUTPUT reads. A hold writes one ::error:: annotation
// per problem to stdout, naming the commit and the account, and exits 1, so
// the run fails and GitHub notifies the owner.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// webFlowLogin is the account GitHub records as committer of the commits it
// makes on a user's behalf.
const webFlowLogin = "web-flow"

// shortSHALength matches the abbreviation GitHub shows in its commit lists.
const shortSHALength = 7

// pullsPageSize is the per_page value scripts/release-api.sh asks for.
const pullsPageSize = 100

// noPullRequestReason tells the owner the two ways a web-flow commit ends up
// with no pull request, and what to do about each.
const noPullRequestReason = "committer is " + webFlowLogin + " but no pull request was found. " +
	"If the merge just happened, re-run the check once GitHub links it; " +
	"a web edit on the default branch needs a release cut by hand"

const outputFileMode os.FileMode = 0o600

const (
	actionRelease = "release"
	actionSkip    = "skip"
	actionHold    = "hold"
)

// account is the GitHub user the API matched to a commit identity. The API
// sends null when no account matches, which the nil pointer keeps.
type account struct {
	Login string `json:"login"`
}

type commitResponse struct {
	Author    *account `json:"author"`
	Committer *account `json:"committer"`
	SHA       string   `json:"sha"`
}

type pullResponse struct {
	User   *account `json:"user"`
	Number int      `json:"number"`
}

type commitRecord struct {
	Commit commitResponse `json:"commit"`
	Pulls  []pullResponse `json:"pulls"`
}

type hold struct {
	sha    string
	reason string
}

type verdict struct {
	action string
	reason string
	holds  []hold
}

type options struct {
	input      string
	owner      string
	since      string
	releasedIn string
	output     string
}

// main exits with status 1 when execute returns an error, which a held release
// does as well as a failure, so the workflow step stops in both cases.
func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	var opts options

	flag.StringVar(&opts.owner, "owner", "", "GitHub login of the repository owner")
	flag.StringVar(&opts.input, "input", "", "file of commit records from scripts/release-api.sh records")
	flag.StringVar(&opts.since, "since", "", "release tag the input commits follow")
	flag.StringVar(&opts.releasedIn, "released-in", "", "a release tag that already contains the commit, if any")
	flag.StringVar(&opts.output, "output", "", "file to write the decision line to")
	flag.Parse()

	if err := execute(&opts, logger); err != nil {
		logger.Error("no release", "error", err)
		os.Exit(1)
	}
}

// execute reads the commit records from the input file, writes the decision,
// and returns errHeld after reporting a hold, so a hold never leaves a
// decision file behind. The CI container gets no stdin, so the records arrive
// as a file in the bind-mounted checkout.
func execute(opts *options, logger *slog.Logger) error {
	if opts.input == "" || opts.owner == "" || opts.since == "" || opts.output == "" {
		return fmt.Errorf("%w: -input, -owner, -since, and -output are required", errMissingFlag)
	}

	file, err := os.Open(filepath.Clean(opts.input))
	if err != nil {
		return fmt.Errorf("open input: %w", err)
	}

	defer func() { _ = file.Close() }()

	records, err := readRecords(file)
	if err != nil {
		return err
	}

	result := decide(opts.owner, opts.releasedIn, records)
	if result.action == actionHold {
		if err := reportHold(os.Stdout, opts.since, result.holds); err != nil {
			return err
		}

		return fmt.Errorf("%w: %d problem(s) since %s", errHeld, len(result.holds), opts.since)
	}

	logger.Info("decided", "decision", result.action, "reason", result.reason, "since", opts.since)

	line := "decision=" + result.action + "\n"
	if err := os.WriteFile(opts.output, []byte(line), outputFileMode); err != nil {
		return fmt.Errorf("write decision: %w", err)
	}

	return nil
}

// readRecords decodes the stream the workflow writes: one JSON object per
// commit, concatenated, each spanning as many lines as the API used.
func readRecords(in io.Reader) ([]commitRecord, error) {
	decoder := json.NewDecoder(in)

	var records []commitRecord

	for {
		var record commitRecord

		err := decoder.Decode(&record)
		if errors.Is(err, io.EOF) {
			return records, nil
		}

		if err != nil {
			return nil, fmt.Errorf("decode commit record %d: %w", len(records)+1, err)
		}

		if err := validateRecord(record); err != nil {
			return nil, fmt.Errorf("commit record %d: %w", len(records)+1, err)
		}

		records = append(records, record)
	}
}

// validateRecord rejects a record a failed fetch could have produced. A nil
// pull request list would otherwise read as a direct push and skip that check.
func validateRecord(record commitRecord) error {
	if record.Commit.SHA == "" {
		return errMissingSHA
	}

	if record.Pulls == nil {
		return fmt.Errorf("%w: %s", errMissingPulls, record.Commit.SHA)
	}

	return nil
}

// decide releases only when the commit is in no release yet, at least one
// commit follows the last tag, and every one of them passes checkCommit.
func decide(owner, releasedIn string, records []commitRecord) verdict {
	if releasedIn != "" {
		return verdict{action: actionSkip, reason: "commit is already in release " + releasedIn}
	}

	if len(records) == 0 {
		return verdict{action: actionSkip, reason: "no commits since the last release"}
	}

	var holds []hold
	for _, record := range records {
		holds = append(holds, checkCommit(owner, record)...)
	}

	if len(holds) > 0 {
		return verdict{action: actionHold, holds: holds}
	}

	return verdict{action: actionRelease, reason: fmt.Sprintf("all %d commit(s) are from %s", len(records), owner)}
}

// checkCommit collects every reason to hold the commit instead of stopping
// at the first, so one report lists all of them.
func checkCommit(owner string, record commitRecord) []hold {
	reasons := make([]string, 0, len(record.Pulls)+3)
	reasons = append(reasons,
		accountProblem("author", record.Commit.Author, owner),
		accountProblem("committer", record.Commit.Committer, owner, webFlowLogin),
		pullListProblem(record))

	for _, pull := range record.Pulls {
		reasons = append(reasons, accountProblem(fmt.Sprintf("pull request #%d author", pull.Number), pull.User, owner))
	}

	var holds []hold

	for _, reason := range reasons {
		if reason != "" {
			holds = append(holds, hold{sha: record.Commit.SHA, reason: reason})
		}
	}

	return holds
}

// pullListProblem says why the pull request list itself holds the release, or
// returns "" when the list can be trusted as complete.
func pullListProblem(record commitRecord) string {
	if len(record.Pulls) >= pullsPageSize {
		return fmt.Sprintf("has %d or more pull requests, more than the one page the check reads", pullsPageSize)
	}

	committer := record.Commit.Committer
	if len(record.Pulls) == 0 && committer != nil && strings.EqualFold(committer.Login, webFlowLogin) {
		return noPullRequestReason
	}

	return ""
}

// accountProblem says why acct holds the release, or returns "" when it is one
// of the allowed logins. GitHub logins are case-insensitive. The API sends an
// empty object as well as null when no account matches.
func accountProblem(role string, acct *account, allowed ...string) string {
	if acct == nil || acct.Login == "" {
		return role + " has no GitHub account"
	}

	for _, login := range allowed {
		if strings.EqualFold(acct.Login, login) {
			return ""
		}
	}

	return role + " is " + acct.Login
}

// reportHold writes the annotations GitHub shows on the failed run. Logins and
// hex SHAs cannot hold the characters workflow commands need escaped.
func reportHold(out io.Writer, since string, holds []hold) error {
	var report []byte

	for _, problem := range holds {
		report = fmt.Appendf(report, "::error title=Release held::commit %s: %s\n", shortSHA(problem.sha), problem.reason)
	}

	report = fmt.Appendf(report,
		"::error title=Release held::%d problem(s) in the commits since %s. "+
			"Review them, then cut the release by hand with the Release workflow.\n",
		len(holds), since)

	if _, err := out.Write(report); err != nil {
		return fmt.Errorf("write hold report: %w", err)
	}

	return nil
}

// shortSHA returns a shorter input unchanged, because a malformed record can
// hold less than a full hash.
func shortSHA(sha string) string {
	if len(sha) <= shortSHALength {
		return sha
	}

	return sha[:shortSHALength]
}
