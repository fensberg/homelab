# Every Flux controller in Flux's install is pinned by digest.
#
# Flux's own output pins its controllers by TAG. `task render-flux-digests`
# resolves a digest for each tag and renders it into `gotk-components.yaml`,
# the one file Flux reconciles and Talos creates at a build (#963). The image
# transformer it renders with matches on image NAME, so a controller it does
# not name keeps the mutable tag - and the file still builds, with every other
# check green.
#
# So this reads the images as they are deployed: each ghcr.io/fluxcd image in
# the file must carry a digest. The task reads the tags out of Flux's output
# rather than a list (#104); this is the half that fails when that stops being
# enough, a controller added upstream or renamed.
package rules.flux_controllers

import data.lib
import rego.v1

components := "gotk-components.yaml"

# Every Flux controller image the install carries, by name, and whether it is
# pinned by digest.
shipped contains [m[1], pinned] if {
	some f in lib.named(components)
	walk(f.contents, [path, v])
	count(path) > 0
	path[count(path) - 1] == "image"
	is_string(v)
	some m in regex.find_all_string_submatch_n(`^ghcr\.io/fluxcd/([a-z-]+)[:@]`, v, 1)
	pinned := regex.match(`@sha256:[0-9a-f]{64}$`, v)
}

deny contains msg if {
	count({name | some [name, _] in shipped}) < 4
	msg := $"found {count({name | some [name, _] in shipped})} controller image(s) in {components}, and Flux ships at least four. The parse has stopped matching, so a controller running unpinned would be invisible to this - which is the same green as everything being pinned."
}

deny contains msg if {
	some [name, false] in shipped
	msg := $"{components} runs ghcr.io/fluxcd/{name} by tag, not by digest. The render's image transformer matches on NAME, so a controller it does not name keeps the mutable tag Flux's output carries - on the component that applies everything else in the cluster. Run: task render-flux-digests"
}
