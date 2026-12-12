# METADATA
# description: A selector that picks files by path is given one written out
# custom:
#   category: selectors
package custom.regal.rules.selectors["computed-selector-path"]

import data.custom.regal.places
import data.custom.regal.selectors
import data.regal.result

aggregate contains result.aggregate(rego.metadata.chain(), selectors.collected)

# METADATA
# schemas:
#   - input: schema.regal.aggregate
aggregate_report contains violation if {
	some entry in places.rule_files
	some use in entry.aggregate_data.written
	places.lib[use.name].function
	places.lib[use.name].reads
	use.computed
	violation := result.fail(rego.metadata.chain(), places.located(entry, use.location))
}
