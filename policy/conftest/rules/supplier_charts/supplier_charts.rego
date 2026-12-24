# Charts decide what images get deployed, so an unapproved chart repository is
# an unapproved registry one level up.
package rules.supplier_charts

import data.lib
import rego.v1

suppliers_list := "scripts/approved-suppliers.yml"

flux contains f if {
	some f in lib.flux
	endswith(f.path, ".yaml")
}

list := [f.contents | some f in lib.at(suppliers_list)][0]

# The repository's own address, from the source its Flux reads it from.
own := $"{m[1]}/{m[2]}" if {
	some f in lib.objects
	f.contents.kind == "GitRepository"
	f.contents.metadata.name == "flux-system"
	some m in regex.find_all_string_submatch_n(`^https://github\.com/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?$`, f.contents.spec.url, 1)
}

sources contains [f.path, u] if {
	some f in flux
	walk(f.contents, [path, u])
	count(path) > 0
	path[count(path) - 1] == "url"
	is_string(u)
	regex.match(`^(?:oci|https)://[^\s"']+$`, u)
}

charted contains [path, u] if {
	some [path, u] in sources
	not contains(u, own)
	not startswith(u, "oci://${RELEASE_REPOSITORY}-")
}

approved(u) if {
	some ch in object.get(list, "charts", [])
	u == ch.url
}

# One chart, by its own address in a registry approved for the charts it
# holds.
approved(u) if {
	some ch in object.get(list, "charts", [])
	startswith(ch.url, "oci://")
	startswith(u, $"{ch.url}/")
	not contains(trim_prefix(u, $"{ch.url}/"), "/")
}

deny contains msg if {
	count(lib.at(suppliers_list)) == 0
	msg := "the suppliers list was not read, so no chart repository was checked against it"
}

deny contains msg if {
	not own
	msg := "the flux-system GitRepository names no repository on GitHub, so the repository's own address is unknown"
}

deny contains msg if {
	count(charted) == 0
	msg := "no chart sources found in what Flux applies, so this rule proves nothing"
}

deny contains msg if {
	some [path, u] in charted
	not approved(u)
	msg := $"{path}: chart source \"{u}\" is not an approved supplier. Add it to scripts/approved-suppliers.yml with a reason."
}
