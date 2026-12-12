# METADATA
# description: |
#   The places a configuration rule reads, worked out from what each file
#   reads through lib (custom.regal.selectors) and what lib says of its
#   own rules.
package custom.regal.places

# lib, as its file describes it.
lib := entry.aggregate_data.lib if {
	some entry in input.aggregate
	entry.aggregate_data["package"] == "lib"
}

# The configuration rules, by file: not lib, and not a test.
rule_files contains entry if {
	some entry in input.aggregate
	startswith(entry.aggregate_data["package"], "rules.")
	not endswith(entry.aggregate_data["package"], "_test")
}

# The rules that read the input which a lib rule reaches, itself among them
# if it reaches it.
base(facts, name) := {other |
	some other in graph.reachable({n: r.names | some n, r in facts}, {name})
	facts[other].reads
}

# The places a use of lib reads, as narrow as the selector it names: a
# selector that picks by path, at the path it is given; a helper, where the
# selectors it reaches read; and a selector, itself.
default of(_, _) := set()

of(facts, use) := {place(use.name, use.path)} if {
	facts[use.name].function
	facts[use.name].reads
	use.path
}

of(facts, use) := {place(b, "") | some b in base(facts, use.name); not facts[b].function} if {
	facts[use.name].function
	not facts[use.name].reads
}

of(facts, use) := {place(use.name, "")} if {
	not facts[use.name].function
	count(base(facts, use.name)) > 0
}

place(name, "") := $"lib.{name}"

place(name, path) := $"lib.{name}(\"{path}\")" if path != ""

# Each place a file reads, by where it reads it.
read_at(facts, entry) := {p: {use.location |
	some use in entry.aggregate_data.written
	p in of(facts, use)
} |
	some use in entry.aggregate_data.written
	some p in of(facts, use)
}

# A report's location: the file an entry came from, at a [row, col].
located(entry, [row, col]) := {"location": {
	"file": entry.aggregate_source.file,
	"row": row,
	"col": col,
}}
