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
#
# Environment:
#   GH_TOKEN            token with contents and pull-requests read
#   GITHUB_API_URL      REST API root, such as https://api.github.com
#   GITHUB_REPOSITORY   owner/name of the repository

FETCH_ATTEMPTS=3
TMPFILE=""

warn() { echo "W: $*" >&2; }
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

# retryable succeeds when a failed GET may pass on another try: curl could not
# connect (exit 7) or timed out (exit 28), or the server sent an HTTP status
# that curl's own --retry treats as transient. It fails for anything else.
retryable() {
	local curl_exit="$1" status="$2"
	case "$curl_exit" in
	7 | 28) return 0 ;;
	22) [[ " 408 429 500 502 503 504 " == *" ${status} "* ]] ;;
	*) return 1 ;;
	esac
}

# fetch prints one GET response, trying at most FETCH_ATTEMPTS times with a
# jittered wait between tries. --fail turns an HTTP error into a failure, so a
# missing response can never read as an empty pull request list. The body is
# printed only once a try succeeds, so a try that broke off partway leaves
# nothing in the records.
fetch() {
	local path="$1"
	local attempt curl_exit response status wait_seconds
	for ((attempt = 1; ; attempt++)); do
		curl_exit=0
		response=$(request "$path" --fail --write-out $'\n%{http_code}') || curl_exit=$?
		if ((curl_exit == 0)); then
			printf '%s' "${response%$'\n'*}"
			return 0
		fi
		status="${response##*$'\n'}"
		retryable "$curl_exit" "$status" ||
			die "GET ${path} failed on attempt ${attempt} of ${FETCH_ATTEMPTS} with curl exit ${curl_exit}, HTTP ${status}, which a retry cannot change"
		((attempt < FETCH_ATTEMPTS)) ||
			die "GET ${path} failed on all ${FETCH_ATTEMPTS} attempts, the last with curl exit ${curl_exit}, HTTP ${status}"
		wait_seconds=$((attempt * 5 + RANDOM % 6))
		warn "GET ${path} attempt ${attempt} of ${FETCH_ATTEMPTS} failed with curl exit ${curl_exit}, HTTP ${status}; retrying in ${wait_seconds}s"
		sleep "$wait_seconds"
	done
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

main() {
	local action="${1:-}"
	shift || true
	require_env
	case "$action" in
	records) records "$@" ;;
	*) die "unknown action '${action}'; use records" ;;
	esac
}

main "$@"
