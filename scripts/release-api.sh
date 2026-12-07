#!/usr/bin/env bash
set -eEuo pipefail
trap 'echo "E: release-api.sh failed on line ${LINENO}" >&2' ERR

# release-api.sh - the GitHub API calls CI's release check makes.
#
# CI runs it inside the CI container, kept from the self-hosted setup, where
# the runner had no gh or jq.
# The token reaches curl through a file descriptor, so it never appears in a
# process argument.
#
# Usage:
#   scripts/release-api.sh records COMMITS_FILE OUTPUT_FILE
#       For each commit SHA in COMMITS_FILE, one per line, write one JSON
#       object to OUTPUT_FILE holding the commit response and the pull
#       requests that brought the commit onto the default branch. This is the
#       input scripts/autorelease reads. On any failure OUTPUT_FILE is not
#       written at all.
#   scripts/release-api.sh dispatch BRANCH SHA
#       Start the Release workflow from BRANCH with bump=minor and ref=SHA.
#       Any answer outside 2xx fails.
#
# Environment:
#   GH_TOKEN            token; records needs contents and pull-requests read,
#                       dispatch needs actions write
#   GITHUB_API_URL      REST API root, such as https://api.github.com
#   GITHUB_REPOSITORY   owner/name of the repository

RELEASE_WORKFLOW="release.yml"
TMPFILE=""

die() {
	echo "E: $*" >&2
	exit 1
}

cleanup() {
	[[ -n "$TMPFILE" ]] || return 0
	rm -f "$TMPFILE"
}
trap cleanup EXIT

require_env() {
	command -v curl >/dev/null 2>&1 || die "curl is required but not installed" # suppress 'not found' noise
	local name
	for name in GH_TOKEN GITHUB_API_URL GITHUB_REPOSITORY; do
		[[ -n "${!name:-}" ]] || die "${name} is required"
	done
}

# request runs curl against one repository path with the API headers. printf
# is a builtin, so the Authorization header reaches curl through a process
# substitution without ever being an argument of any process.
request() {
	local path="$1"
	shift
	curl --silent --show-error --connect-timeout 10 --max-time 60 \
		--header "Accept: application/vnd.github+json" \
		--header "X-GitHub-Api-Version: 2022-11-28" \
		--header @<(printf 'Authorization: Bearer %s\n' "$GH_TOKEN") \
		"$@" "${GITHUB_API_URL}/repos/${GITHUB_REPOSITORY}/${path}"
}

# fetch prints one GET response. --fail turns an HTTP error into a failure, so
# a missing response can never read as an empty pull request list.
fetch() {
	request "$1" --fail --retry 3
}

write_records() {
	local commits_file="$1"
	local sha
	while IFS= read -r sha; do
		printf '{"commit":'
		fetch "commits/${sha}"
		printf ',"pulls":'
		fetch "commits/${sha}/pulls?per_page=100"
		printf '}\n'
	done <"$commits_file"
}

# records writes to a temporary file beside the output and moves it into place
# only when every call succeeded, so a failure leaves no partial record behind.
records() {
	[[ $# -eq 2 ]] || die "usage: release-api.sh records COMMITS_FILE OUTPUT_FILE"
	local commits_file="$1" output_file="$2"
	TMPFILE=$(mktemp "${output_file}.XXXXXX")
	write_records "$commits_file" >"$TMPFILE"
	mv "$TMPFILE" "$output_file"
	TMPFILE=""
}

# dispatch is never retried: a retry after GitHub accepted the first request
# would start a second release.
dispatch() {
	[[ $# -eq 2 ]] || die "usage: release-api.sh dispatch BRANCH SHA"
	local branch="$1" sha="$2"
	# Both values go into JSON unescaped, so only plain names and SHAs pass.
	[[ "$branch" =~ ^[A-Za-z0-9._/-]+$ ]] || die "branch '${branch}' has characters a branch name here never has"
	[[ "$sha" =~ ^[0-9a-f]{40}$ ]] || die "'${sha}' is not a full commit SHA"

	TMPFILE=$(mktemp)
	local status
	status=$(printf '{"ref":"%s","inputs":{"bump":"minor","ref":"%s"}}' "$branch" "$sha" |
		request "actions/workflows/${RELEASE_WORKFLOW}/dispatches" \
			--request POST --data @- --output "$TMPFILE" --write-out '%{http_code}')
	[[ "$status" == 2?? ]] || die "dispatching ${RELEASE_WORKFLOW} returned HTTP ${status}: $(<"$TMPFILE")"
	echo "I: started ${RELEASE_WORKFLOW} on ${branch} for ${sha}" >&2
}

main() {
	local action="${1:-}"
	shift || true
	require_env
	case "$action" in
	records) records "$@" ;;
	dispatch) dispatch "$@" ;;
	*) die "unknown action '${action}'; use records or dispatch" ;;
	esac
}

main "$@"
