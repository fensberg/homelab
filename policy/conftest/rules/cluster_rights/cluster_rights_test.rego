package rules.cluster_rights_test

import data.rules.cluster_rights
import rego.v1

layer(docs) := {"path": "/tmp/layer-0.json", "contents": {"layer": {"name": "infra", "path": "infrastructure/configs"}, "documents": docs}}

plan(resources) := {"path": "/plans/site/platform.json", "contents": {"planned_values": {"root_module": {"resources": resources}}}}

resource(type, values) := {"address": $"{type}.it", "type": type, "values": values}

says(refusals, part) if {
	some msg in refusals
	contains(msg, part)
}

may(kind, group, resources, verbs) := [layer([{"kind": kind, "metadata": {"name": "reader"}, "rules": [{"apiGroups": [group], "resources": resources, "verbs": verbs}]}]), plan([resource("other", {})])]

rbac := "rbac.authorization.k8s.io"

test_a_role_that_reads_is_accepted if {
	count(cluster_rights.deny) == 0 with input as may("ClusterRole", rbac, ["roles"], ["get", "list"])
}

test_a_role_with_no_rules_is_accepted if {
	count(cluster_rights.deny) == 0 with input as [layer([{"kind": "Role", "metadata": {"name": "none"}}]), plan([resource("kubernetes_role", {})])]
}

test_impersonating_is_refused if {
	refused := cluster_rights.deny with input as may("ClusterRole", "", ["users"], ["impersonate"])
	refused == {"infrastructure/configs: whoever has ClusterRole reader may impersonate others, which leads to every other right. Take it out of the role."}
}

test_every_verb_on_a_tools_own_objects_is_accepted if {
	count(cluster_rights.deny) == 0 with input as may("ClusterRole", "source.example.org", ["*"], ["*"])
}

test_approving_certificates_is_refused if {
	every resources in [["certificatesigningrequests/approval"], ["signers"]] {
		every verb in ["approve", "patch", "update"] {
			refused := cluster_rights.deny with input as may("ClusterRole", "certificates.k8s.io", resources, [verb])
			count(refused) == 1
			says(refused, "may approve certificates for any name")
		}
	}
}

test_binding_and_escalating_a_role_are_refused if {
	every resource in ["clusterrolebindings", "clusterroles", "rolebindings", "roles"] {
		every verb in ["bind", "escalate"] {
			refused := cluster_rights.deny with input as may("Role", rbac, [resource], [verb])
			count(refused) == 1
			says(refused, "whoever has Role reader may give themselves any role")
		}
	}
}

test_writing_a_services_status_is_refused if {
	every verb in ["patch", "update"] {
		refused := cluster_rights.deny with input as may("Role", "", ["services/status"], [verb])
		count(refused) == 1
		says(refused, "may have a Service's traffic sent to them")
	}
}

test_the_same_verb_on_something_else_is_accepted if {
	count(cluster_rights.deny) == 0 with input as may("Role", "", ["configmaps"], ["update", "patch", "bind", "approve"])
	count(cluster_rights.deny) == 0 with input as may("Role", "apps", ["services/status"], ["update"])
}

test_everything_is_each_of_them if {
	refused := cluster_rights.deny with input as may("ClusterRole", "*", ["*"], ["*"])
	count(refused) == 4
}

test_a_role_opentofu_makes_is_held_to_it_too if {
	every type in ["kubernetes_cluster_role_v1", "kubernetes_role"] {
		refused := cluster_rights.deny with input as [layer([]), plan([resource(type, {"rule": [{"api_groups": [""], "resources": ["users"], "verbs": ["impersonate"]}]})])]
		refused == {$"/plans/site/platform.json: whoever has {type}.it may impersonate others, which leads to every other right. Take it out of the role."}
	}
}

test_reading_nothing_is_refused if {
	cluster_rights.deny == {
		"no plan was read, so no role OpenTofu makes was checked for the rights it gives",
		"nothing Flux applies was read, so no role was checked for the rights it gives",
	} with input as []
}
