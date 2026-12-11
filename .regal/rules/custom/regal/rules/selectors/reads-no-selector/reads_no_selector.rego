# METADATA
# description: A configuration rule reads its files through a selector
# custom:
#   category: selectors
package custom.regal.rules.selectors["reads-no-selector"]

import data.custom.regal.places
import data.custom.regal.selectors
import data.regal.result

aggregate contains result.aggregate(rego.metadata.chain(), selectors.collected)

# METADATA
# schemas:
#   - input: schema.regal.aggregate
aggregate_report contains violation if {
	some entry in places.rule_files
	count({p | some use in entry.aggregate_data.written; some p in places.of(places.lib, use)}) == 0
	violation := result.fail(rego.metadata.chain(), places.located(entry, entry.aggregate_data.location))
}
