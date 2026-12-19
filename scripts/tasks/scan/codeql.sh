#!/usr/bin/env bash
#
# task scan:codeql: what CodeQL found, read from the SARIF its analysis wrote
# (SARIF names the directory), failing on any finding.
#
# A pull request's CodeQL run uploads nothing. An upload needs a token that
# writes security events, and a job a pull request runs holds read access
# and nothing else (policy/conftest/rules/pull_request_keys, #1104). So the
# run says what it found itself, each finding an error where it is and the
# list on the run's summary, and fails. Run from main and on the schedule,
# CodeQL uploads as GitHub ships it, and this does not run.
#
# Every finding counts, whatever its severity. None was open or dismissed
# when this began (2026-12-19), and one that is wrong is the operator's to
# answer, not this script's to let through.
#
# No SARIF at all fails: an analysis that wrote nothing has not said that it
# found nothing.
set -euo pipefail
: "${SARIF:?SARIF names the directory CodeQL wrote its results to}"
shopt -s nullglob
files=("${SARIF}"/*.sarif)
if [ "${#files[@]}" -eq 0 ]; then
	echo "::error::CodeQL wrote no results to ${SARIF}, so nothing says what it found"
	exit 1
fi

# One line per finding: the rule, where, and what it says, each escaped as
# a workflow command needs.
found="$(jq -r '
	def data: gsub("%"; "%25") | gsub("\r"; "%0D") | gsub("\n"; "%0A");
	def property: data | gsub(":"; "%3A") | gsub(","; "%2C");
	.runs[].results[]?
	| (.locations[0].physicalLocation // {}) as $at
	| "::error file=\(($at.artifactLocation.uri // "") | property),line=\($at.region.startLine // 1),title=CodeQL \((.ruleId // "a rule") | property)::\((.message.text // "") | data)"
' "${files[@]}")"

if [ -z "${found}" ]; then
	echo "CodeQL found nothing." | tee -a "${GITHUB_STEP_SUMMARY:-/dev/null}"
	exit 0
fi

printf '%s\n' "${found}"
{
	echo "## CodeQL found $(printf '%s\n' "${found}" | wc -l) finding(s)"
	echo
	jq -r '.runs[].results[]? | "- `\(.ruleId // "a rule")` at `\(.locations[0].physicalLocation.artifactLocation.uri // "?"):\(.locations[0].physicalLocation.region.startLine // 1)`: \(.message.text // "" | gsub("\n"; " "))"' "${files[@]}"
} >>"${GITHUB_STEP_SUMMARY:-/dev/null}"
exit 1
