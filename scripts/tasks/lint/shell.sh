#!/usr/bin/env bash
#
# task lint:shell: ShellCheck over every shell script git tracks - the files
# action-shellcheck chose, from what git tracks rather than whatever is on
# the disk: every script named for a shell, and every extensionless
# executable whose shebang names one. All in one run, as the action's
# check_together did. The sole owner of ShellCheck (#365).
set -euo pipefail
files=()
while IFS= read -r -d '' f; do
	files+=("$f")
done < <(git ls-files -z -- '*.sh' '*.bash' '*.ksh' '*.zsh')
while IFS= read -r -d '' f; do
	case "${f##*/}" in *.*) continue ;; esac
	[ -x "$f" ] || continue
	if grep -Eqs '^#! */[^ ]*/(env *)?[abk]*sh' < <(head -n1 "$f"); then
		files+=("$f")
	fi
done < <(git ls-files -z)
# Nothing found is a refusal, not a pass: it means the selection has
# stopped matching this repository, and a clean run would say so
# about files it never read.
if [ "${#files[@]}" -eq 0 ]; then
	echo "::error::no shell scripts were found, so nothing was checked"
	exit 1
fi
echo "checking ${#files[@]} scripts"
shellcheck "${files[@]}"
