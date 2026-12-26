# Shared readings of the configuration, for the rules beside this file.
#
# Conftest hands every rule one input: every file it parsed, as
# {path, contents}, with each document of a multi-document YAML file an entry
# of its own under the same path. What a rule needs is found here by what a
# file is, not by a list of paths.
#
# THE ONLY READER OF THE INPUT. A rule reads its files through the selectors
# here and touches the input nowhere else, so every place a rule reads is a
# selector a guard can name and prove (TestOnlyTheSelectorsReadTheInput,
# agreed 2026-10-18).
package lib

import rego.v1

# objects is every Kubernetes object: each document that is a mapping with a
# kind, wherever it was read from.
objects contains f if {
	some f in input
	is_object(f.contents)
	is_string(f.contents.kind)
}

# opentofu is every OpenTofu file.
opentofu contains f if {
	some f in input
	endswith(f.path, ".tf")
}

# plan is every resource a plan of the estate's or a site's roots would
# make, as [path, resource] - plan_scope says which: the plans the rule
# harness makes from nothing, with a stand-in for every value the vault
# supplies, each resource with its address, its type and the values it would
# be made with, wherever in the plan's modules it is declared. A plan is found by what it is - what
# `tofu show -json` writes of a saved plan - and not by where it was written.
plan contains [f.path, r] if {
	some f in input
	is_object(f.contents)
	is_object(f.contents.planned_values)
	some r in resources_of(f.contents.planned_values)
}

# pinned_plan is every resource a plan of a site's roots would make with the
# modules of the release the site's line names, as [path, resource]: what a
# converge of that site applies once a change merges and before its line
# moves. Flux applies what merges at once, so what it needs of the platform
# is held to these too. The harness hands each over under pinned_plan, so
# plan and its siblings, which are what the change makes, never read one.
pinned_plan contains [f.path, r] if {
	some f in input
	is_object(f.contents)
	is_object(f.contents.pinned_plan.planned_values)
	some r in resources_of(f.contents.pinned_plan.planned_values)
}

# change_plans is the path of every plan that says what it would change: what
# `tofu show -json` writes of a saved plan made against a state. One made
# against nothing says so too, every change in it a create.
change_plans contains f.path if {
	some f in input
	is_object(f.contents)
	is_array(f.contents.resource_changes)
}

# plan_changes is every change such a plan would make to a resource, as
# [path, change]: its address, type and mode, and under change the actions
# and the values before and after.
plan_changes contains [f.path, c] if {
	some f in input
	is_object(f.contents)
	is_array(f.contents.resource_changes)
	some c in f.contents.resource_changes
}

# running_machine is whether a change is to a machine that runs, as the
# hypervisor holds one. A template is never running.
running_machine(c) if {
	c.type == "proxmox_virtual_environment_vm"
	not object.get(c.change, ["before", "template"], false)
	not object.get(c.change, ["after", "template"], false)
}

# site_kubernetes is which Kubernetes a site's machines are to run, as
# [before, after] each plan has it: null on the side where it says none, as
# before a site is built. The configurations that hold it are secret, and this
# is where the site is told it in the open
# (modules/infrastructure/platform/machine-image.tf).
site_kubernetes contains [before, after] if {
	some [_, c] in plan_changes
	c.type == "kubernetes_config_map"
	c.name == "machine_image"
	before := object.get(c.change, ["before", "data", "kubernetes_version"], null)
	after := object.get(c.change, ["after", "data", "kubernetes_version"], null)
	[before, after] != [null, null]
}

# site_line_moves is whether the change a plan is of moves the line that says
# which release the site runs, as the contractor hands it in beside the plan.
# Empty when nobody said.
site_line_moves contains f.contents.site_line.moves if {
	some f in input
	is_object(f.contents)
	is_object(f.contents.site_line)
	is_boolean(f.contents.site_line.moves)
}

resources_of(planned) := {r |
	walk(planned, [_, r])
	is_object(r)
	is_string(r.address)
	is_string(r.type)
	is_object(r.values)
}

# plan_configuration is every resource as a plan's configuration declares
# it, as [path, address, resource]: its address with the modules it is
# declared in, and each of its arguments as the plan gives an expression
# (expressions, which a resource written with no arguments has none of) -
# a constant_value when it is written as one, and the references it is
# worked out from when it is not. What a value is made from, where the
# values alone cannot say: a value worked out from a stand-in for the vault
# reads as the stand-in.
plan_configuration contains [f.path, address, r] if {
	some f in input
	is_object(f.contents)
	is_object(f.contents.configuration)
	walk(f.contents.configuration, [p, r])
	is_object(r)
	is_string(r.address)
	is_string(r.mode)
	is_string(r.type)
	calls := [$"module.{p[i + 1]}" | some i, k in p; k == "module_calls"]
	address := concat(".", array.concat(calls, [r.address]))
}

# plan_module_calls is every module a plan's root calls, as [path, name,
# call]: the call as the plan's configuration gives it, its source as it was
# resolved for that plan.
plan_module_calls contains [f.path, name, call] if {
	some f in input
	is_object(f.contents)
	is_object(f.contents.configuration)
	some name, call in object.get(f.contents.configuration.root_module, "module_calls", {})
}

# plan_outputs is every output a plan's root declares, as [path, name,
# output]: the output as the plan's configuration gives it, its expression's
# references among it.
plan_outputs contains [f.path, name, output] if {
	some f in input
	is_object(f.contents)
	is_object(f.contents.configuration)
	some name, output in object.get(f.contents.configuration.root_module, "outputs", {})
}

# plan_variables is every variable a plan's root declares, as [path, name,
# declared, given]: the declaration as the configuration has it, and the
# value the plan was made with, or null when it was given none.
plan_variables contains [f.path, name, declared, given] if {
	some f in input
	is_object(f.contents)
	is_object(f.contents.configuration)
	some name, declared in object.get(f.contents.configuration.root_module, "variables", {})
	given := object.get(object.get(object.get(f.contents, "variables", {}), name, {}), "value", null)
}

# plan_scope is the scope of the root a plan is of: "site" for a site's
# roots, "estate" for every other, as the rule harness writes each plan under
# the directory of its scope. A node has no root of its own, so those are the
# two. A plan written anywhere else has no scope, and a rule asking for one
# is told nothing.
plan_scope(path) := scope if {
	parts := split(path, "/")
	count(parts) >= 2
	scope := parts[count(parts) - 2]
	scope in {"site", "estate"}
}

# hosted_runner is whether a label is a runner GitHub provides.
hosted_runner(label) if regex.match(`^(ubuntu|windows|macos)-[a-z0-9.-]+$`, label)

# runner_labels is the runners a job's runs-on asks for, read as written: one
# name, or each name of a list. Anything else - a group, an expression -
# names no runner, and is read as none; a name in a list that is not text
# reads as empty.
runner_labels(runs_on) := [runs_on] if is_string(runs_on)

runner_labels(runs_on) := [label_of(l) | some l in runs_on] if is_array(runs_on)

runner_labels(runs_on) := [] if {
	not is_string(runs_on)
	not is_array(runs_on)
}

label_of(l) := l if is_string(l)

label_of(l) := "" if not is_string(l)

# provider_locks is every provider a lock file locks, as [path, source]:
# what `tofu init` writes beside a root or a module to say which providers
# it was initialised with and the hashes they must match. A lock file is
# found by what it is - providers, each with its hashes - and not by its
# name.
provider_locks contains [f.path, source] if {
	some f in input
	is_object(f.contents)
	is_object(f.contents.provider)
	some source, locked in f.contents.provider
	some each in locked
	is_array(each.hashes)
}

# dockerfiles is every Dockerfile, as Conftest reads one: its instructions in
# order, each with the stage it is in.
dockerfiles contains f if {
	some f in input
	is_array(f.contents)
	count(f.contents) > 0
	every i in f.contents {
		is_object(i)
		i.Cmd
	}
}

# at is every document of the file at a path, from the repository's top.
at(path) := [f | some f in input; f.path == path]

# named is every document of every file of one name, in whatever directory.
named(name) := [f | some f in input; endswith(f.path, $"/{name}")]

# facts is every fact, by its name: a JSON file directly under config/facts,
# each a value more than one language here needs and written there once.
facts[name] := f.contents if {
	some f in input
	parts := split(f.path, "/")
	count(parts) == 3
	parts[0] == "config"
	parts[1] == "facts"
	endswith(parts[2], ".json")
	name := trim_suffix(parts[2], ".json")
}

# signed_image is the one image that runs by a tag: the newest main signed.
# Every machine refuses one it did not sign, which is what stands in for the
# digest every other image has (plan_runner_image_signed). Joined and not
# written as a template, which makes a name of a fact that was not read.
signed_image := concat(":", [facts["runner-image"].image, "latest"])

# flux is every document of every file Flux applies to a site: what each
# site's entry reaches, as the rule harness follows it the way Flux does and
# hands in as flux_applied. Where in the tree a file is kept says nothing.
flux contains f if {
	some f in input
	f.path in flux_applied
}

# flux_applied is the path of every file Flux applies, from the rule
# harness. Empty when nothing was handed in, and a rule over lib.flux then
# finds nothing and says so.
flux_applied contains p if {
	some f in input
	is_object(f.contents)
	is_array(f.contents.flux_applied)
	some p in f.contents.flux_applied
}

# rendered_layers is what Flux applies, as the rule harness renders it, as
# [path, layer, documents]: each layer's header - its name, namespace, the
# directory it applies, what it substitutes from, and the stand-ins
# validation derives for applications - and the documents
# kustomize builds from that directory, before anything is substituted. An
# application's directory no layer applies has a layer with no name.
rendered_layers contains [f.path, f.contents.layer, f.contents.documents] if {
	some f in input
	is_object(f.contents)
	is_object(f.contents.layer)
	is_array(f.contents.documents)
}

# what_pinned_actions_run is what each action this repository pins runs in turn, at
# the commit it is pinned to, as .github/workflows/offline/pinnedactions
# fetched it before the check: {"owner/repo[/path]@sha": [what it runs]}.
# The rule harness hands it in from PINNED_ACTIONS. Empty when nothing was.
default what_pinned_actions_run := {}

what_pinned_actions_run := f.contents.pinned_actions if {
	some f in input
	is_object(f.contents)
	is_object(f.contents.pinned_actions)
}

# weakening is a change as task gate:weakening hands it in: every file it
# touches, each parsed as it was before and as it is after, and the reasons
# its commits give for the proofs it removes. Empty when nothing was, which
# is every run but the gate's.
default weakening := {"files": [], "proof_reasons": {}}

weakening := f.contents.weakening if {
	some f in input
	is_object(f.contents)
	is_object(f.contents.weakening)
}

# workflows is every workflow, by its path: a YAML file directly under
# .github/workflows.
workflows[f.path] := f.contents if {
	some f in input
	startswith(f.path, ".github/workflows/")
	count(split(f.path, "/")) == 3
	is_yml(f.path)
}

# actions is every composite action this repository defines, by the
# directory a step names it with.
actions[dir] := f.contents if {
	some f in input
	parts := split(f.path, "/")
	parts[count(parts) - 1] in {"action.yml", "action.yaml"}
	dir := concat("/", array.slice(parts, 0, count(parts) - 1))
}

is_yml(path) if endswith(path, ".yml")

is_yml(path) if endswith(path, ".yaml")

# command is what a step runs: its own run, or the run it hands one of this
# repository's actions to run for it - masked, offline - so a rule that reads
# a step's command reads it wherever the step says it.
command(step) := step.run if {
	is_string(step.run)
} else := step.with.run if {
	same_repo_action(step.uses)
	is_string(step.with.run)
} else := ""

# same_repo_action is the directory a step's uses names, when it names one of
# this repository's own actions: `$/` is GitHub's reference to the repository
# itself, and `./` a path in the checkout.
same_repo_action(uses) := dir if {
	some prefix in ["$/", "./"]
	startswith(uses, prefix)
	dir := trim_suffix(trim_prefix(uses, prefix), "/")
}

# jobs is every job of every workflow: [file, name, job].
jobs contains [file, name, job] if {
	some file, doc in workflows
	some name, job in doc.jobs
}

# event_pin is where a job's condition names the event it is run by.
event_pin := `github\.event_name\s*(==|!=)\s*'([a-z_]+)'`

# kept_from is whether a job's condition keeps it from an event, by naming
# another event it runs on, or this one as the event it does not. A condition
# with an alternative in it, or one that names no event, keeps it from none:
# what cannot be read here is taken to run. Two rules ask this, and while
# each read it for itself one took "not a push" to mean "not a pull request",
# and looked at almost none of the lanes a pull request runs.
kept_from(cond, e) if {
	not contains(cond, "||")
	some m in regex.find_all_string_submatch_n(event_pin, cond, -1)
	m[1] == "=="
	m[2] != e
}

kept_from(cond, e) if {
	not contains(cond, "||")
	some m in regex.find_all_string_submatch_n(event_pin, cond, -1)
	m[1] == "!="
	m[2] == e
}

# steps_of is a composite action's steps, or nothing when it is not one.
steps_of(dir) := steps if {
	actions[dir].runs.using == "composite"
	steps := actions[dir].runs.steps
}

# runnable is every file whose uses GitHub executes, by its path: a workflow,
# or the metadata of a composite action anywhere.
runnable[path] := doc if {
	some path, doc in workflows
}

runnable[f.path] := f.contents if {
	some f in input
	parts := split(f.path, "/")
	parts[count(parts) - 1] in {"action.yml", "action.yaml"}
}

# uses is every action a runnable file names, wherever in it: [file, where, ref].
# The allowed-actions probe's steps are not among them: what the probe names
# is a witness that the setting lets an action through, not a use of it, so a
# rule asking what the workflows run is not answered by the probe.
uses contains [file, where, ref] if {
	some file, doc in runnable
	walk(doc, [where, ref])
	count(where) > 0
	where[count(where) - 1] == "uses"
	is_string(ref)
	not in_actions_probe(file) # exempts: proved by TestTheConfigurationRulesHold.a-probes-witnesses-taken-for-uses
}

# actions_probe is the job that proves the repository's allowed-actions
# setting straight after the estate converge applies it (#882), as [file,
# name]: the one the suppliers list declares under actions_probe, written as
# its egress entries name a job, <workflow file>/<job>.
default actions_probe := []

actions_probe := [$".github/workflows/{parts[0]}", parts[1]] if {
	some f in at("scripts/approved-suppliers.yml")
	is_string(f.contents.actions_probe)
	parts := split(f.contents.actions_probe, "/")
	count(parts) == 2
}

# actions_probe_list is the action of this repository that job uses, which
# names every allowed action (#1266): the one thing the job does, so a job
# with another step has none.
actions_probe_list := dir if {
	[step] := workflows[actions_probe[0]].jobs[actions_probe[1]].steps
	dir := same_repo_action(step.uses)
}

in_actions_probe(file) if file == $"{actions_probe_list}/action.yml"

# outside_actions is every action from another repository a runnable file
# names, by its whole name without the commit: owner/repository, and the
# path in it when the action is not at its root - as GitHub allows it. This
# repository's own actions are named `$/`, and are not from another. Any
# other form - `./`, `docker://` - is named here as it is written, so a rule
# that holds these to a list refuses it rather than passing it by.
outside_actions contains action if {
	some [_, _, ref] in uses
	not startswith(ref, "$/") # exempts: proved by TestTheConfigurationRulesHold.the-repositorys-own-actions-taken-for-outside-ones
	action := split(ref, "@")[0]
	count(split(action, "/")) >= 2
}

# triggers is the events a workflow runs on. YAML 1.1 reads the bare key `on`
# as the boolean true, which is how Conftest's reader hands it over, so both
# spellings are read; a list, a mapping or one name are all forms GitHub takes.
triggers(doc) := names if {
	on := object.get(doc, "on", object.get(doc, "true", null))
	names := trigger_names(on)
}

trigger_names(on) := {on} if is_string(on)

trigger_names(on) := {e | some e in on} if is_array(on)

trigger_names(on) := object.keys(on) if is_object(on)

trigger_names(null) := set()

# steps_with_env is every step of a runnable file with the environment it
# runs in: [file, where, step, environments], the step's own last.
steps_with_env contains [file, $", job {name}", step, [object.get(doc, "env", {}), object.get(job, "env", {}), object.get(step, "env", {})]] if {
	some file, doc in runnable
	some name, job in object.get(doc, "jobs", {})
	some step in object.get(job, "steps", [])
}

steps_with_env contains [file, "", step, [object.get(doc, "env", {}), object.get(step, "env", {})]] if {
	some file, doc in runnable
	some step in object.get(object.get(doc, "runs", {}), "steps", [])
}

# classes_of is every storage class a document names, at any depth.
classes_of(doc) := {v |
	walk(doc, [path, v])
	count(path) > 0
	path[count(path) - 1] in {"storageClassName", "storageClass"}
	is_string(v)
	v != ""
}

# chart_of is the chart a release installs: the one it names in a Helm
# repository, or the source it takes, which is named for the chart it holds
# (rules.releases).
chart_of(f) := f.contents.spec.chart.spec.chart

chart_of(f) := f.contents.spec.chartRef.name

# outlive_a_machine is the classes the storage driver provides, by its
# release: the chart it installs, and the classes its values declare.
outlive_a_machine contains c.name if {
	some f in objects
	f.contents.kind == "HelmRelease"
	chart_of(f) == "proxmox-csi-plugin"
	some c in f.contents.spec.values.storageClass
}

# lives_on is where a volume on a class is kept: "node" on the storage
# driver's classes, "machine" on any other.
lives_on(class) := object.get({c: "node" | some c in outlive_a_machine}, class, "machine")
