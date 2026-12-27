# What a playbook fetches or installs is what its publisher made.
#
# A playbook runs as root on the machine under everything else. What it
# fetches over plain HTTP, or without checking whose certificate answered,
# is whatever somebody on the way made it. A package installed unsigned, or
# forced past the checks of its signature, is the same. And what it asks
# over plain HTTP, whoever is on the way reads.
#
# It reads what is written: an address handed in by a variable is not
# worked out here.
#
# Checkov held this until it was retired (docs/epochs/18-renovate.md).
package rules.playbook_downloads

import data.lib
import rego.v1

# Every module given arguments, as [path, module, arguments]: whatever is
# keyed by its name, with its collection or without, so a task in a block and
# the defaults a play gives a module are read as a task is.
modules contains [f.path, module, args] if {
	some f in lib.yaml_files
	walk(f.contents, [where, args])
	is_object(args)
	module := trim_prefix(trim_prefix(where[count(where) - 1], "ansible.builtin."), "ansible.legacy.")
	module in object.keys(turned_off)
}

fetches := {"get_url", "uri"}

# What turns a check off, by the module that takes it: [setting, the value
# that turns it off, what is no longer known].
turned_off := {
	"apt": {
		["allow_unauthenticated", true, "who made the package"],
		["force", true, "who made the package"],
	},
	"dnf": {
		["disable_gpg_check", true, "who made the package"],
		["sslverify", false, "who answered"],
		["validate_certs", false, "who answered"],
	},
	"get_url": {["validate_certs", false, "who answered"]},
	"uri": {["validate_certs", false, "who answered"]},
	"yum": {
		["disable_gpg_check", true, "who made the package"],
		["sslverify", false, "who answered"],
		["validate_certs", false, "who answered"],
	},
}

# Ansible takes yes and no for true and false, quoted or not.
means(value, wanted) if value == wanted

means(value, true) if {
	is_string(value)
	lower(value) in {"1", "on", "true", "yes"}
}

means(value, false) if {
	is_string(value)
	lower(value) in {"0", "false", "no", "off"}
}

deny contains "no playbook was read that fetches or installs anything, so none was checked for how" if {
	count(modules) == 0
}

deny contains msg if {
	some [path, module, args] in modules
	module in fetches
	startswith(lower(args.url), "http://")
	msg := $"{path}: {module} asks {args.url} over plain HTTP, so whoever is on the way reads it and can change the answer. Ask over HTTPS."
}

deny contains msg if {
	some [path, module, args] in modules
	some [setting, off, unknown] in turned_off[module]
	means(args[setting], off)
	msg := $"{path}: {module} sets {setting}: {args[setting]}, and then nothing knows {unknown}. Take the setting away."
}
