package rules.pod_probes_test

import data.rules.pod_probes
import rego.v1

layer(docs) := {"path": "/tmp/layer-0.json", "contents": {"layer": {"name": "infra", "path": "infrastructure/configs"}, "documents": docs}}

running(kind, container) := layer([{"kind": kind, "metadata": {"name": "web"}, "spec": {"template": {"spec": {"containers": [object.union({"name": "app"}, container)]}}}}])

probe := {"httpGet": {"path": "/"}}

test_a_container_with_both_probes_is_accepted if {
	count(pod_probes.deny) == 0 with input as [running("Deployment", {"livenessProbe": probe, "readinessProbe": probe})]
}

test_each_probe_left_out_is_refused_for_what_it_costs if {
	pod_probes.deny == {"infrastructure/configs: Deployment web, container app has no livenessProbe, so one that hangs is never restarted."} with input as [running("Deployment", {"readinessProbe": probe})]
	pod_probes.deny == {"infrastructure/configs: Deployment web, container app has no readinessProbe, so it is sent requests before it can answer them."} with input as [running("Deployment", {"livenessProbe": probe})]
}

test_what_runs_to_its_end_needs_none if {
	count(pod_probes.deny) == 0 with input as [running("Job", {})]
}

test_reading_no_pod_is_refused if {
	pod_probes.deny == {"no pod was read from what Flux applies, so none was checked for its probes"} with input as [layer([])]
}
