#!/usr/bin/env bash
#
# A step of task build; reads READS, writes dir=.
#
# A build sees its own directory. What else of the repository it reads
# is what its order names (scripts/work-orders.json) - files, or
# directories of tracked files - and those are laid out here by their
# paths, alone, as a second context the
# Dockerfile knows as `reads`. Tracked files only, as they are at this
# commit: the fingerprint above is taken from the same names, so what
# is handed to the build and what the image is said to be made from are
# one list. An order that reads nothing is handed an empty directory.
set -eo pipefail
# Outside a workflow, its outputs go to stdout and its summary to stderr.
: "${GITHUB_OUTPUT:=/dev/stdout}" "${GITHUB_STEP_SUMMARY:=/dev/stderr}"
dir="${RUNNER_TEMP}/reads"
rm -rf "$dir"
mkdir -p "$dir"
# A read is a file or a directory, and a directory is every file
# tracked in it: what git holds, not what is on the runner's disk.
while IFS= read -r read; do
	mapfile -t files < <(git ls-files -- "$read")
	if [ "${#files[@]}" -eq 0 ]; then
		echo "::error::the order reads ${read}, which is not a file this repository tracks"
		exit 1
	fi
	for file in "${files[@]}"; do
		if [ -L "$file" ] || [ ! -f "$file" ]; then
			echo "::error::the order reads ${file}, which is not a file this repository tracks"
			exit 1
		fi
		mkdir -p "${dir}/$(dirname "$file")"
		cp "$file" "${dir}/${file}"
	done
done < <(jq -r '.[]?' <<<"${READS:-null}")
echo "dir=${dir}" >>"$GITHUB_OUTPUT"
