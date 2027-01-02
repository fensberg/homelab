# A site takes no version that nothing has run (#1409, decided 2026-12-28).
#
# WHY. A new version of what a site runs was green once it rendered and its
# settings fitted. Nothing had started it, or seen it take over from the
# version the site runs, so the live site was the first place either
# happened. Green has to say the update can be delivered, so an update is
# refused until something runs its kind.
#
# WHAT A SITE RUNS. The versions in scripts/versions.env that reach a machine
# or the cluster, and every chart and image in what Flux or a converge
# applies. The other versions there are tools, and the checks of the change
# run on those: they are named here too, so that one named in neither list is
# refused and not passed as a tool nobody thought about.
#
# WHAT NOTHING HERE USES. Some versions are no part of a site and are used by
# no check of a pull request either: a provider meets the real estate in a
# converge, and main alone runs the fabricator (#1449, #1466, 2026-12-29).
# main or a live site would be the first to use a new one, so they are refused
# the same way. An action is told from its name alone, so one that nobody
# listed is refused too.
#
# WHAT IS A MOVE. The same thing at another version, by what it is and not by
# the file it is in. Something new is no update, and nothing that goes is.
# Moving a site to a release of the platform is not one either: what the
# release holds was judged by the change that put it there.
#
# TURNING ONE GREEN. A chart passes when a mock-up of a site tries it: put on
# as the site runs it, moved, and asked whether it works (to_try). This only
# says that it is tried. That it works is the mock-up's own answer, which the
# merge gate waits for (task gate:all-passed), so both are needed and neither
# is enough. The cluster's network passes the same way, though Flux does not
# move it: what the mock-up moves is its file. So does Talos, which Tuppr
# moves: beside the disk images of the new version. And so does a version that
# reaches a site by its pin and nothing beside it (by_pin). For anything else, run_by
# names the check that runs its kind. A kind it does not name is refused. A
# change is judged by main's copy, so the check lands before the updates it
# lets through, and an update cannot name its own.
#
# WHAT IS DONE WITH A REFUSED ONE. The shared pull request of Renovate's holds
# many updates, and one refused holds up the rest. So its run asks which are
# (refused) and gives each a pull request of its own (#1446). Every refusal
# below is of something named there, but a file nobody could read.
#
# WHAT IT READS. What the weakening gate reads, from the same script: each
# file the change touches, before and after (lib.weakening). A revert is read
# from before what it reverts, so going back to what the site ran is no
# update. Handed the repository's files instead, it says nothing.
package rules.site_updates_are_run

import data.lib
import rego.v1

# Each kind of thing a site runs, and the check that runs an update of it.
run_by := {}

versions_file := "scripts/versions.env"

# The versions a site runs, by the kind each is.
on_a_site := {
	"CILIUM_VERSION": "the cluster's network",
	"CLOUDFLARED_VERSION": "an image",
	"FLUX_VERSION": "Flux",
	"GATEWAY_API_VERSION": "the Gateway API",
	"KUBERNETES_VERSION": "Kubernetes",
	"PROXMOX_CLOUD_CONTROLLER_CHART_VERSION": "the cloud controllers",
	"RUNNER_VERSION": "the runners",
	"TAILSCALE_VERSION": "the hypervisor's overlay",
	"TALOS_CLOUD_CONTROLLER_CHART_VERSION": "the cloud controllers",
	"TALOS_VERSION": "Talos",
}

# The versions of what checks, builds and applies, which a change's own
# checks run on.
tools := {
	"ACTIONLINT_VERSION",
	"ANSIBLE_CORE_VERSION",
	"ANSIBLE_VERSION",
	"CODESPELL_VERSION",
	"CONFTEST_VERSION",
	"COSIGN_VERSION",
	"ETCD_VERSION",
	"GITLEAKS_VERSION",
	"GO_VERSION",
	"HADOLINT_VERSION",
	"HELM_VERSION",
	"KUBECONFORM_VERSION",
	"KUBECTL_VERSION",
	"KUSTOMIZE_VERSION",
	"KWOK_VERSION",
	"NODE_VERSION",
	"OPA_VERSION",
	"ORAS_VERSION",
	"PNPM_VERSION",
	"PRE_COMMIT_HOOKS_VERSION",
	"PRE_COMMIT_VERSION",
	"PYTHON_KUBERNETES_VERSION",
	"REGAL_VERSION",
	"SEMGREP_VERSION",
	"SHELLCHECK_VERSION",
	"SHFMT_VERSION",
	"SIGSTORE_ROOT_VERSION",
	"TASK_VERSION",
	"TOFU_VERSION",
	"TRIVY_VERSION",
	"TRUFFLEHOG_VERSION",
	"ZIZMOR_VERSION",
}

# The tools no check of a pull request uses, and what would be the first to use
# a new one. One a check comes to use moves to tools, above.
used_first_by := {
	"AGE_VERSION": "The next backup of a site's state",
	"CILIUM_CLI_VERSION": "The next trial of an update of Cilium",
	"RCLONE_DEB_VERSION": "The next backup of a site's state",
	"TALOSCTL_VERSION": "The next converge of a site",
	"UV_VERSION": "The next run of Renovate",
}

# The actions of others that a check of a pull request uses, by repository: one
# commit of it holds all its parts. A test holds these to the workflows.
actions_checks_use := {
	"actions/cache",
	"actions/checkout",
	"actions/dependency-review-action",
	"actions/github-script",
	"actions/setup-go",
	"actions/upload-artifact",
	"github/codeql-action",
}

# --- What each side of the change holds ----------------------------------

# Where what Flux or a converge applies is. task gate:updates-to-try asks this
# rule only of a change that touches one of them, and a test holds it to these.
trees := {"clusters/", "infrastructure/", "modules/applications/", "modules/infrastructure/"}

# A manifest Flux or a converge applies, or the values one is made with.
applied(path) if {
	regex.match(`\.ya?ml$`, path)
	some tree in trees
	startswith(path, tree)
}

# The fields that say which version of an image or an artifact runs.
version_fields := {"digest", "image", "imageName", "newTag", "semver", "sha", "sha256", "tag"}

says_a_version(_, path) if path[count(path) - 1] in version_fields

says_a_version("HelmRelease", ["spec", "chart", "spec", "version"])

# Every version in what is applied, by the side of the change, the thing it is
# of and the field it is in. Values are no object and have no name: they are
# known by their file.
held[side][thing][field] contains value if {
	some side in {"before", "after"}
	some f in lib.weakening.files
	applied(f.path)
	some manifest in f[side]
	kind := object.get(manifest, "kind", "values")
	thing := called(manifest, f.path)
	walk(manifest, [path, value])
	is_string(value)
	says_a_version(kind, path)
	field := concat(".", [$"{part}" | some part in path])
}

# What a manifest is, by its kind and name.
called(manifest, path) := $"{object.get(manifest, "kind", "values")} {object.get(manifest, ["metadata", "name"], path)}"

# The files each thing is in once the change is made.
files_of[called(manifest, f.path)] contains f.path if {
	some f in lib.weakening.files
	applied(f.path)
	some manifest in f.after
}

# scripts/versions.env, as each side has it.
versions[side][name] := value if {
	some side in {"before", "after"}
	some f in lib.weakening.files
	f.path == versions_file
	some name, value in f[side]
}

# A provider's version, as OpenTofu locks it.
providers[side][f.path][name] := locked.version if {
	some side in {"before", "after"}
	some f in lib.weakening.files
	locks_providers(f.path)
	some address, blocks in f[side].provider
	some locked in blocks
	name := trim_prefix(address, "registry.opentofu.org/")
}

locks_providers(path) if endswith(path, ".terraform.lock.hcl")

# The commits an action of others is used at, by the file that uses it.
actions[side][f.path][name] contains commit if {
	some side in {"before", "after"}
	some f in lib.weakening.files
	uses_actions(f.path)
	walk(f[side], [path, uses])
	path[count(path) - 1] == "uses"
	is_string(uses)
	[[_, name, commit]] := regex.find_all_string_submatch_n(`^([\w.-]+/[\w.-]+)(?:/[^@]+)?@(.+)$`, uses, 1)
}

uses_actions(path) if regex.match(`^\.github/.+\.ya?ml$`, path)

kind_of(thing) := "a chart" if {
	regex.match(`^(HelmRelease|OCIRepository) `, thing)
} else := "an image"

# --- The moves ------------------------------------------------------------
#
# "by" is what Renovate moves it as: a pin by its name, a provider by its own,
# and anything else by the file it is in.

moved contains {"what": thing, "kind": kind_of(thing), "how": concat(", ", fields), "by": files_of[thing]} if {
	some thing, now in held.after
	fields := sort([field |
		some field, values in now
		held.before[thing][field] != values
	])
	count(fields) > 0
}

moved contains {"what": name, "kind": kind, "how": $"{before} to {after}", "by": {name}} if {
	some name, after in versions.after
	kind := on_a_site[name]
	before := versions.before[name]
	before != after
}

# What moves that no check of a pull request uses, and what would be the first
# to use it.
unused contains {"what": name, "how": $"{before} to {after}", "first": first, "by": {name}} if {
	some name, after in versions.after
	first := used_first_by[name]
	before := versions.before[name]
	before != after
	not tried_with_talos(name)
}

unused contains {"what": $"The provider {name}", "how": $"{before} to {after}", "first": "The next converge", "by": {name}} if {
	some path, name
	after := providers.after[path][name]
	before := providers.before[path][name]
	before != after
}

unused contains {"what": $"The action {name}", "how": how, "first": "main", "by": {path}} if {
	some path, name
	arrived := actions.after[path][name] - actions.before[path][name]
	count(arrived) > 0
	not name in actions_checks_use
	how := $"{concat(", ", sort(actions.before[path][name]))} to {concat(", ", sort(arrived))}"
}

# The cluster's network. A converge applies it from a file of its own, and the
# mock-up takes both sides of that file, so it tries whatever moves there.
network_file := "modules/infrastructure/cluster/cni/cilium.yaml"

# The disk images of the Talos a site's machines run, which are written again
# with every version of it. Moved without this file, a site would be sent to
# images nobody has recorded, so that is no whole update, and is not tried.
images_file := "modules/infrastructure/machine-image/disk-images.json"

# What reaches a site by its pin in scripts/versions.env and nothing beside it,
# and the name a mock-up tries it under. One more of these is a line here and a
# file in scripts/tasks/mock-up/works.
by_pin := {"KUBERNETES_VERSION": "kubernetes"}

# What the change moves that a mock-up of a site can try: a chart, the network,
# or Talos. Something says how to tell that each works
# (scripts/tasks/mock-up/works), as main has it. task gate:updates-to-try hands
# them on.
to_try contains release if {
	some move in moved
	startswith(move.what, "HelmRelease ")
	release := trim_prefix(move.what, "HelmRelease ")
	release in lib.weakening.tried
}

to_try contains "cilium" if {
	"cilium" in lib.weakening.tried
	some move in moved
	network_file in move.by
}

to_try contains "talos" if {
	"talos" in lib.weakening.tried
	some move in moved
	move.what == "TALOS_VERSION"
	some f in lib.weakening.files
	f.path == images_file
}

to_try contains name if {
	some move in moved
	name := by_pin[move.what]
	name in lib.weakening.tried
}

is_tried(move) if by_pin[move.what] in to_try

is_tried(move) if {
	some release in to_try
	move.what == $"HelmRelease {release}"
}

is_tried(move) if {
	"cilium" in to_try
	move.by == {network_file}
}

# The pin the network's file is made from. Moved without the file, nothing
# tried it.
is_tried(move) if {
	"cilium" in to_try
	move.what == "CILIUM_VERSION"
}

is_tried(move) if {
	"talos" in to_try
	move.what == "TALOS_VERSION"
}

# The mock-up moves Talos, and asks whether it works, with the talosctl the
# change has. Moved without Talos, nothing tried it.
tried_with_talos("TALOSCTL_VERSION") if "talos" in to_try

# What a mock-up is made by. It runs as the change has it, so an update that
# changes any of these as well could say of itself that it works.
trial := {".github/", "scripts/take-delivery.sh", "scripts/tasks/mock-up", "taskfile.yml"}

trial_changed contains f.path if {
	some f in lib.weakening.files
	some part in trial
	startswith(f.path, part)
}

# --- The refusals ---------------------------------------------------------

# What a live site would be the first to run.
waiting contains move if {
	some move in moved
	not is_tried(move)
	object.get(run_by, move.kind, "") == ""
}

# What is tried by something the change alters as well.
self_tried contains move if {
	count(trial_changed) > 0
	some move in moved
	is_tried(move)
}

# A version in neither list.
unlisted contains name if {
	some name, after in versions.after
	object.get(versions, ["before", name], "") != after
	not on_a_site[name]
	not used_first_by[name]
	not name in tools
}

# Every update refused, by what Renovate moves it as.
refused contains by if {
	some move in ((waiting | self_tried) | unused)
	some by in move.by
}

refused contains name if some name in unlisted

deny contains msg if {
	some move in self_tried
	msg := $"{move.what} moves to another version ({move.how}), and the change also changes what tries it: {concat(", ", sort(trial_changed))}. An update could then say of itself that it works, so that comes in a change of its own first (#1409)"
}

deny contains msg if {
	some move in waiting
	msg := $"{move.what} moves to another version ({move.how}), and no check has run {move.kind} at a new version over the one the site runs. The live site would be the first to run it, so it waits until a check does and run_by in policy/conftest/rules/site_updates_are_run names that check (#1409)"
}

deny contains msg if {
	some move in unused
	msg := $"{move.what} moves to another version ({move.how}), and no check of a pull request uses it. {move.first} would be the first to use the new one, so it waits until a check does and policy/conftest/rules/site_updates_are_run says so (#1449, #1466)"
}

deny contains msg if {
	some name in unlisted
	msg := $"{versions_file} moves {name}, and nothing says whether a site runs it. Name it in policy/conftest/rules/site_updates_are_run, in a change of its own first: this one is judged by main's copy"
}

# A file that could not be read has not been found to move nothing.
deny contains msg if {
	count(unread) > 0
	msg := $"{concat(", ", sort(unread))} could not be read, so it is not known whether a version a site runs moves"
}

unread contains $"{f.path} {side} this change" if {
	some f in lib.weakening.files
	holds_versions(f.path)
	some side in sides_there(f.status)
	not was_read(f, side)
}

# The reader hands over null for a file it could not read.
was_read(f, side) if f[side] != null

holds_versions(path) if path == versions_file

holds_versions(path) if applied(path)

holds_versions(path) if locks_providers(path)

holds_versions(path) if uses_actions(path)

sides_there("A") := {"after"}

sides_there("M") := {"before", "after"}

sides_there("D") := {"before"}
