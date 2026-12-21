package rules.format_lane_go_test

import data.rules.format_lane_go
import rego.v1

setup_go := {"path": ".github/workflows/setup-go/action.yml", "contents": {"runs": {"using": "composite", "steps": [{"uses": "actions/setup-go@0123", "with": {"go-version": "${{ env.GO_VERSION }}"}}]}}}

taskfile := {"path": "taskfile.yml", "contents": {"tasks": {"lint:format": {"cmds": ["pre-commit run --all-files"]}}}}

lane(steps) := {"path": ".github/workflows/pr-validation.yml", "contents": {"jobs": {"format": {"steps": steps}}}}

go := {"uses": "$/.github/workflows/setup-go"}

run := {"run": "task lint:format"}

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_the_pinned_go_passes if {
	count(format_lane_go.deny) == 0 with input as [setup_go, taskfile, lane([go, run])]
}

test_no_go_is_refused if {
	denies(format_lane_go.deny, "sets up Go without reading GO_VERSION") with input as [setup_go, taskfile, lane([run])]
}

test_go_on_a_version_of_its_own_is_refused if {
	own := {"path": ".github/workflows/setup-go/action.yml", "contents": {"runs": {"steps": [{"with": {"go-version": "1.26.7"}}]}}}
	denies(format_lane_go.deny, "sets up Go without reading GO_VERSION") with input as [own, taskfile, lane([go, run])]
}

test_a_shared_action_that_takes_a_version_is_refused if {
	restatable := {"path": ".github/workflows/setup-go/action.yml", "contents": {"inputs": {"go-version": {}}, "runs": {"steps": [{"with": {"go-version": "${{ env.GO_VERSION }}"}}]}}}
	denies(format_lane_go.deny, "sets up Go without reading GO_VERSION") with input as [restatable, taskfile, lane([go, run])]
}

test_a_lane_that_reads_go_version_itself_passes if {
	count(format_lane_go.deny) == 0 with input as [setup_go, taskfile, lane([{"uses": "actions/setup-go@0123", "with": {"go-version": "${{ env.GO_VERSION }}"}}, run])]
}

test_no_job_running_the_lane_is_refused if {
	denies(format_lane_go.deny, "no job runs the Format lane's task") with input as [setup_go, taskfile]
}

test_reading_nothing_through_actions_is_refused if {
	some msg in format_lane_go.deny with input as [taskfile, lane([go, run])]
	msg == "none of this repository's own actions was read, so the Go the Format lane sets up was not checked"
}

offline(toolchain) := {"path": ".github/workflows/offline/action.yml", "contents": {"runs": {"using": "composite", "steps": [{"id": "check", "run": $"docker run --rm --network none -e GOTOOLCHAIN={toolchain} -e GOPROXY=off \"$IMAGE\""}]}}}

in_the_image := {"uses": "$/.github/workflows/offline", "with": {"run": "task lint:format"}}

test_a_lane_in_the_checks_image_on_its_go_passes if {
	count(format_lane_go.deny) == 0 with input as [setup_go, offline("local"), taskfile, lane([in_the_image])]
}

test_a_lane_in_the_checks_image_on_a_toolchain_of_its_own_is_refused if {
	denies(format_lane_go.deny, "sets up Go without reading GO_VERSION") with input as [setup_go, offline("go1.26.7"), taskfile, lane([in_the_image])]
}

test_a_lane_handed_to_another_wrapper_is_refused if {
	masked := {"uses": "$/.github/workflows/masked", "with": {"run": "task lint:format"}}
	denies(format_lane_go.deny, "sets up Go without reading GO_VERSION") with input as [setup_go, offline("local"), taskfile, lane([masked])]
}

test_the_fetch_on_the_images_go_does_not_stand_for_the_check if {
	both := {"path": ".github/workflows/offline/action.yml", "contents": {"runs": {"using": "composite", "steps": [
		{"id": "fetch", "run": "docker run --rm -e GOTOOLCHAIN=local -e GOFLAGS=-mod=readonly \"$IMAGE\""},
		{"id": "check", "run": "docker run --rm --network none -e GOTOOLCHAIN=go1.26.7 -e GOPROXY=off \"$IMAGE\""},
	]}}}
	denies(format_lane_go.deny, "sets up Go without reading GO_VERSION") with input as [setup_go, both, taskfile, lane([in_the_image])]
}
