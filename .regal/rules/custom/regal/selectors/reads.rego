# METADATA
# description: |
#   What a policy file reads through lib, collected for the selector rules.
#   A configuration rule reads its files only through lib's selectors, so
#   the places it reads are named in it: the selectors it names, and the
#   path it gives one that picks files by a path. Each of the rules beside
#   this one asks one thing of what this collects.
package custom.regal.selectors

# The names a file gives package lib: lib, or the alias it imports it as.
aliases contains object.get(imp, "alias", "lib") if {
	some imp in input.imports
	[{"type": "var", "value": "data"}, {"type": "string", "value": "lib"}] == [
	{"type": term.type, "value": term.value} |
		some term in imp.path.value
	]
}

# The lib rule a reference names, through an alias or through data.
lib_name(ref) := ref[1].value if {
	ref[0].type == "var"
	ref[0].value in aliases
	ref[1].type == "string"
}

lib_name(ref) := ref[2].value if {
	ref[0].type == "var"
	ref[0].value == "data"
	ref[1].value == "lib"
	ref[2].type == "string"
}

# A rule of this file that is one written-out string: config := "a/b.yml".
constants[rule.head.ref[0].value] := rule.head.value.value if {
	some rule in input.rules
	count(rule.head.ref) == 1
	not rule.head.args
	rule.head.value.type == "string"
}

# What a call gives a selector: a path written out, in place or as a
# constant, or one worked out as the rule runs.
default given(_) := {"computed": true}

given(call) := {"path": call[1].value} if call[1].type == "string"

given(call) := {"path": constants[call[1].value]} if {
	call[1].type == "var"
	constants[call[1].value]
}

# Every use of lib in a piece of syntax: each reference to a lib rule, and
# each call of one with what it is given. Whether a name is a selector is
# lib's to say, so the reports decide which count.
uses_in(node) := {use |
	walk(node, [_, term])
	use := _use(term)
}

_use(term) := {"name": name} if {
	term.type == "ref"
	name := lib_name(term.value)
}

_use(term) := object.union({"name": name}, given(term.value)) if {
	term.type == "call"
	term.value[0].type == "ref"
	name := lib_name(term.value[0].value)
}

# The rules this file declares, each by the other rules of this file it
# names.
locals[name] := {term.value |
	some rule in input.rules
	rule.head.ref[0].value == name
	walk(rule, [_, term])
	term.type == "var"
	term.value != name
	term.value in declared
} if {
	some name in declared
}

declared contains rule.head.ref[0].value if some rule in input.rules

# What a rule of this file reads through lib, itself or through the rules
# it names.
reached(names) := {use |
	some name in graph.reachable(locals, names)
	some rule in input.rules
	rule.head.ref[0].value == name
	some use in uses_in(rule)
}

# A refusal of reading nothing: a deny that does not iterate, so it can fire
# when there is nothing to iterate, and asks either how many there are,
# count(what) == 0 or != 1, or that something is not there, not what. What
# it reaches through lib is what it shows was read.
refusals contains uses if {
	some rule in input.rules
	rule.head.ref[0].value == "deny"
	not _iterates(rule)
	some expr in rule.body
	some what in _asked(expr)
	uses := uses_in(what) | reached({term.value |
		walk(what, [_, term])
		term.type == "var"
		term.value in declared
	})
}

# A body iterates where it declares a variable: some, or walk.
_iterates(rule) if {
	some expr in rule.body
	expr.terms.symbols
}

_iterates(rule) if {
	some expr in rule.body
	expr.terms[0].value[0].value == "walk"
}

_asked(expr) := [term |
	expr.terms[0].value[0].value in {"equal", "neq", "lt", "lte", "gt", "gte"}
	some term in array.slice(expr.terms, 1, 3)
	term.type == "call"
	term.value[0].value[0].value == "count"
] if not expr.negated

_asked(expr) := [expr.terms] if expr.negated

# The facts about lib a reader needs: each rule by name, whether it takes
# arguments, whether it names the input, and the lib rules it names.
lib_rules[name] := {
	"function": _function(name),
	"reads": _reads(name),
	"names": names,
} if {
	some name, names in locals
}

default _function(_) := false

_function(name) if {
	some rule in input.rules
	rule.head.ref[0].value == name
	count(object.get(rule.head, "args", [])) > 0
}

default _reads(_) := false

_reads(name) if {
	some rule in input.rules
	rule.head.ref[0].value == name
	walk(rule, [_, term])
	term.type == "var"
	term.value == "input"
}

# Each use as written, where it is written.
written contains object.union(use, {"location": row_col(term.location)}) if {
	walk(input.rules, [_, term])
	use := _use(term)
}

package_name := concat(".", [term.value | some i, term in input["package"].path; i > 0])

# What every selector rule collects of a file.
collected := {
	"package": package_name,
	"written": written,
	"refusals": refusals,
	"lib": _lib,
	"location": row_col(input["package"].location),
}

default _lib := {}

_lib := lib_rules if package_name == "lib"

# A location as Regal writes it, row:col:end-row:end-col, as [row, col].
row_col(location) := [to_number(n) | some n in array.slice(split(location, ":"), 0, 2)]
