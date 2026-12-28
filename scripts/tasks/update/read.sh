# shellcheck shell=bash
#
# Renovate reading the checkout and saying what it found, sourced by each task
# that asks it to. It has no network, no way to write to the checkout and
# nothing of this environment. Reads $image, whose digest names the one
# version of Renovate there is, and $work, a directory of the caller's.

# reads INTO [DOCKER ARGS...]: leaves $work/INTO/report.json.
reads() {
	local into="$1"
	shift
	mkdir "${work:?}/${into}"
	# The image has a user of its own, which is not the one running this.
	chmod 0777 "${work}/${into}"
	docker run --rm --network none \
		--env RENOVATE_REPORT_TYPE=file \
		--env RENOVATE_REPORT_PATH=/out/report.json \
		--env LOG_LEVEL=error \
		"$@" \
		--volume "$PWD:/repository:ro" \
		--volume "${work}/${into}:/out" \
		--workdir /repository \
		"${image:?}" renovate --platform=local --dry-run=extract
}

# reads_a_need: the kinds of thing whose needs Renovate reads, which is in
# its own code and in no list of ours.
reads_a_need() {
	docker run --rm --network none --entrypoint grep "${image:?}" \
		-rl --include=*.js constraints /usr/local/renovate/dist/modules/datasource |
		sed -n 's#.*/modules/datasource/\([^/]*\)/.*#\1#p' | sort -u | paste -sd ' ' -
}

# reads_everything INTO: with nothing held back, which finds every version
# there is: every kind of file, every path, and no rule. pre-commit's is the
# one kind that is off unless it is asked for.
reads_everything() {
	reads "$1" --env RENOVATE_FORCE='{"enabledManagers":[],"includePaths":[],"ignorePaths":[],"packageRules":[],"pre-commit":{"enabled":true,"managerFilePatterns":["**/.pre-commit-config.yaml"]}}'
}
