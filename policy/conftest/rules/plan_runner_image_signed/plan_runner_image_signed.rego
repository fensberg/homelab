# Every machine refuses a runner image main did not sign, and checks nothing
# else.
#
# WHY. The image the runners start from holds what converges the site. Talos
# asks who signed it before it pulls it, and pulls an image no rule names
# without a word. So a rule with the image's name wrong looks like a check and
# is none: the name is held here to the image the scale sets start from.
#
# AND NOTHING ELSE, because a machine that has just started cannot check a
# signature until Sigstore answers. An image the site needs to come back up,
# under a rule, would keep the site down with it. Widening this is a decision
# (epoch 18).
package rules.plan_runner_image_signed

import data.lib
import rego.v1

issuer := "https://token.actions.githubusercontent.com"

configurations contains r if {
	some [_, r] in lib.plan
	r.type == "talos_machine_configuration"
}

# The images the scale sets start from, without their tag or digest.
images contains name if {
	some f in lib.objects
	f.contents.kind == "HelmRelease"
	lib.chart_of(f) == "gha-runner-scale-set"
	walk(f.contents.spec.values, [path, v])
	path[count(path) - 1] == "image"
	is_string(v)
	name := regex.replace(v, `(:[^:/@]+)?(@sha256:[0-9a-f]+)?$`, "")
}

# Who signs an image of ours: the fabricator, on main, in the repository the
# image is named after.
signer(image) := $"https://github.com/{trim_suffix(trim_prefix(image, "ghcr.io/"), "-runner")}/.github/workflows/fabricator.yml@refs/heads/main"

documents(r) := [d |
	some patch in object.get(r.values, "config_patches", [])
	is_string(patch)
	d := yaml.unmarshal(patch)
	d.kind == "ImageVerificationConfig"
]

wanted contains {"image": image, "keyless": {"issuer": issuer, "subject": signer(image)}} if some image in images

deny contains msg if {
	count(configurations) == 0
	msg := "no talos_machine_configuration is in any plan, so this checked nothing"
}

deny contains msg if {
	count(images) == 0
	msg := "no runner scale set names an image, so which image the machines must check is unknown"
}

deny contains msg if {
	some r in configurations
	count(documents(r)) != 1
	msg := $"{r.address} is given {count(documents(r))} ImageVerificationConfig document(s), and must be given one. Without it the machine starts a runner from any image that carries the name."
}

deny contains msg if {
	some r in configurations
	some d in documents(r)
	{rule | some rule in object.get(d, "rules", [])} != wanted
	msg := $"{r.address} checks {json.marshal(object.get(d, "rules", []))}, and must check {json.marshal(wanted)}: the image the runners start from, signed by the fabricator on main, and no other image. One Talos has no rule for is pulled unchecked, and one the site needs to start would keep it down while Sigstore is."
}
