# METADATA
# description: A configuration rule refuses to have read nothing, for every place it reads
# custom:
#   category: selectors
package custom.regal.rules.selectors["refuses-reading-nothing"]

import data.custom.regal.places
import data.custom.regal.selectors
import data.regal.result

aggregate contains result.aggregate(rego.metadata.chain(), selectors.collected)

# METADATA
# schemas:
#   - input: schema.regal.aggregate
aggregate_report contains violation if {
	some entry in places.rule_files
	refused := {p | some uses in entry.aggregate_data.refusals; some use in uses; some p in places.of(places.lib, use)}
	some p, rows in places.read_at(places.lib, entry)
	not p in refused
	violation := object.union(
		result.fail(rego.metadata.chain(), places.located(entry, min(rows))),
		{"description": $"Nothing refuses {p} reading nothing: write a deny that fires when it reads nothing there, by count(...) == 0 or by not"},
	)
}
