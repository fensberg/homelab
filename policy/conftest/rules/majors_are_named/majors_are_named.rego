# A major version does not arrive unseen in a lock (#1439).
#
# WHY. A lock made again takes any version the package above allows, and most
# allow every later one. Its pull request says "all locks refreshed", so a
# major version of a package nobody here names came in green and unsaid: from
# python-dateutil 2.9 to 4.0 (#1380).
#
# WHAT IT REFUSES. A package a lock held already, arriving at a major version
# it did not hold, unless something our own files name moved in the same change
# and brings it. Then the change says what it updates, and what that needs is
# its publisher's to choose.
#
# TURNING ONE GREEN. Name the package where we name versions: a tools entry and
# scripts/versions.env for Python, package.json or an override in
# pnpm-workspace.yaml for npm. From then on Renovate proposes its majors in a
# pull request of their own.
#
# WHAT IS NO MAJOR. A package numbered by the year moves its first number each
# January. A package the lock did not hold is new, and not an update.
#
# WHAT IT READS. What the weakening gate reads, from the same script: each file
# the change touches, before and after (lib.weakening). Go is not here: a major
# version of a Go package is another package.
package rules.majors_are_named

import data.lib
import rego.v1

is_uv(path) if endswith(path, "uv.lock")

is_pnpm(path) if endswith(path, "pnpm-lock.yaml")

is_lock(path) if is_uv(path)

is_lock(path) if is_pnpm(path)

# --- What a lock holds ----------------------------------------------------

# Each package, by its name and major version.
held(doc) := {[p.name, major(p.version)] | some p in doc.package; not p.source.virtual} | {[named[1], to_number(named[2])] |
	some key, _ in doc.packages
	named := regex.find_all_string_submatch_n(`^(@?[^@]+)@(\d+)`, key, 1)[0]
}

major(version) := to_number(regex.find_n(`\d+`, version, 1)[0])

majors(doc, name) := {m | some [n, m] in held(doc); n == name}

# What our own files name, each with what it is held to.
named_by_us(doc) := ({[want.name, object.get(want, "specifier", "")] |
	some p in doc.package
	p.source.virtual
	some wants in p.metadata["requires-dev"]
	some want in wants
} | {[name, want.specifier] |
	some importer in doc.importers
	some kind in ["dependencies", "devDependencies", "optionalDependencies"]
	some name, want in importer[kind]
}) | {[name, at] | some name, at in doc.overrides}

# What each package asks for, by name.
asks_for(doc) := {name: wants |
	some [name, _] in held(doc)
	wants := {want.name |
		some p in doc.package
		p.name == name
		some want in p.dependencies
	} | {want |
		some key, snapshot in doc.snapshots
		startswith(key, $"{name}@")
		some kind in ["dependencies", "optionalDependencies"]
		some want, _ in snapshot[kind]
	}
}

# --- What arrives ---------------------------------------------------------

# What a change of ours moved, and all that comes with it.
brought(f) := graph.reachable(asks_for(f.after), {name |
	some [name, at] in named_by_us(f.after)
	not [name, at] in named_by_us(f.before)
})

by_the_year(m) if m > 1900

arrives contains {"name": name, "from": from, "to": to, "in": f.path} if {
	some f in lib.weakening.files
	is_lock(f.path)
	some [name, to] in held(f.after)
	before := majors(f.before, name)
	count(before) > 0
	not to in before
	from := max(before)
	not all_years(from, to)
	not name in brought(f)
}

all_years(from, to) if {
	by_the_year(from)
	by_the_year(to)
}

# --- Read, or refused -----------------------------------------------------

there("before", status) if status != "A"

there("after", status) if not status in {"D", "R"}

unread contains $"{f.path} {side} this change" if {
	some f in lib.weakening.files
	is_lock(f.path)
	some side in ["before", "after"]
	there(side, f.status)
	not holds_some(f[side])
}

holds_some(doc) if count(held(doc)) > 0

deny contains msg if {
	some a in arrives
	msg := $"{a.name} goes from {a.from} to {a.to} in {a["in"]}, a major version, and nothing of ours that this change moves brings it. A major version comes with its name on it: name {a.name} where we name versions (scripts/approved-suppliers.yml and scripts/versions.env, or package.json), and Renovate proposes it by itself (#1439)."
}

# A lock that could not be read has not been found to bring nothing.
deny contains msg if {
	count(unread) > 0
	msg := $"{concat(", ", sort(unread))} could not be read, so it is not known whether it takes a major version"
}
