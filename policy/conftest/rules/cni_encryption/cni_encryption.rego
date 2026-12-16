# Pod traffic between machines is encrypted, and the committed render says so.
#
# It was not encrypted at all until the site0 rebuild (epoch 05): anything
# that could see the hypervisor's network could read what one pod sent
# another. Cilium encrypts it with WireGuard when its config carries
# enable-wireguard, and the cluster runs the committed render, not the values
# it was made from - so this reads the render. Turning it off reads as a
# small values change, and nothing at runtime would say traffic is in the
# clear again.
package rules.cni_encryption

import data.lib
import rego.v1

config := [f | some f in lib.objects; f.contents.kind == "ConfigMap"; f.contents.metadata.name == "cilium-config"]

deny contains msg if {
	count(config) != 1
	msg := $"{count(config)} ConfigMap named cilium-config were found, so whether pod traffic is encrypted cannot be read"
}

deny contains msg if {
	some f in config
	object.get(f.contents, ["data", "enable-wireguard"], "") != "true"
	msg := $"{f.path}: Cilium does not encrypt pod traffic between machines, so anything that can see the hypervisor's network reads it. Set encryption to WireGuard in cilium-values.yaml and re-render with `task render-cni`."
}
