# What a change replaces rather than takes away or adds, which weakens
# nothing: a proof by one of the same thing, and a definition by another from
# the same place. Both were refused as weakenings, and let through by the
# bypass that is meant to be rare (#1474, #1541).
package rules.weakening

import data.lib
import rego.v1

# A proof has not gone while the change leaves as many of what it proved, as a
# test renamed has not. One guard runs every rule, so its name alone would let
# a proof of one rule stand for another's: what a proof proves is its guard,
# with the rule it names or else the file it changes. The removal still says
# why, below.
replaced(f) if {
	proves := proven(f.before)
	count(proofs_of("after", proves)) >= count(proofs_of("before", proves))
}

proven(doc) := [doc.guard, object.get(doc, "rule", doc.file)]

proofs_of(which, proves) := {f.path |
	some f in lib.weakening.files
	proof(f.path)
	proven(f[which]) == proves
}

# A proof removed says why, in the change's own commits, so the reason
# travels in history and nothing is kept to clear (#814).
unexplained contains $"{f.path} is removed and no commit of the change says why. Name it in a trailer: Removes-proof: {name}: <why the guard no longer needs it>" if {
	some f in lib.weakening.files
	proof(f.path)
	f.status == "D"
	name := basename(f.path)
	not object.get(object.get(lib.weakening, "proof_reasons", {}), name, "") != ""
}

deny contains concat("\n", sort(unexplained)) if count(unexplained) > 0

basename(path) := parts[count(parts) - 1] if parts := split(path, "/")

# A definition is what a validator checks our settings against. Nothing runs
# it, and the lock holds its bytes. So another file from a folder its source
# was approved for already is the same approval: the same publisher, at the
# same version. A new folder, a new source, or anything of a tool that runs is
# still more allowed.
known_definition(entry) if {
	entry[0] == "tools"
	entry[2] == "schema"
	folders := {folder(url) |
		some known in entries_of(suppliers, "before")
		array.slice(known, 0, 3) == array.slice(entry, 0, 3)
		some url in split(known[3], " ")
	}
	every url in split(entry[3], " ") {
		folder(url) in folders
	}
}

# The folder of an address that ends in a plain file name. Any other address
# has none: an encoded slash or a query could lead somewhere else.
folder(url) := dir(url) if regex.match(`/[A-Za-z0-9_-][A-Za-z0-9._-]*$`, url)
