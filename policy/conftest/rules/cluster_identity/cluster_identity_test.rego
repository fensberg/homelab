package rules.cluster_identity_test

import data.rules.cluster_identity
import rego.v1

layer(docs) := {"path": "/tmp/layer-0.json", "contents": {"layer": {"name": "infra", "path": "infrastructure/configs"}, "documents": docs}}

plan(resources) := {"path": "/plans/site/platform.json", "contents": {"planned_values": {"root_module": {"resources": resources}}}}

resource(type, values) := {"address": $"{type}.it", "type": type, "values": values}

pod(spec) := {"kind": "Pod", "metadata": {"name": "web"}, "spec": object.union({"containers": [{"name": "app"}]}, spec)}

binding(kind, account) := {"kind": kind, "metadata": {"name": "gives"}, "subjects": [{"kind": "ServiceAccount", "name": account}]}

quiet := pod({"automountServiceAccountToken": false})

named := binding("RoleBinding", "web")

planned := plan([resource("other", {})])

test_a_pod_that_says_either_way_is_accepted if {
	count(cluster_identity.deny) == 0 with input as [layer([quiet, named, pod({"automountServiceAccountToken": true})]), planned]
}

test_a_pod_that_does_not_say_is_refused if {
	refused := cluster_identity.deny with input as [layer([pod({}), named]), planned]
	count(refused) == 1
	some msg in refused
	startswith(msg, "infrastructure/configs: Pod web does not say whether its pods hold a token")
}

test_a_pod_that_names_its_account_has_said_so_and_the_default_one_is_none if {
	count(cluster_identity.deny) == 0 with input as [layer([pod({"serviceAccountName": "web"}), named]), planned]
	count(cluster_identity.deny) == 1 with input as [layer([pod({"serviceAccountName": "default"}), named]), planned]
}

test_rights_given_to_the_default_account_are_refused if {
	every kind in ["ClusterRoleBinding", "RoleBinding"] {
		refused := cluster_identity.deny with input as [layer([quiet, binding(kind, "default")]), planned]
		count(refused) == 1
		some msg in refused
		startswith(msg, $"infrastructure/configs: {kind} gives gives rights to the default account")
	}
}

test_a_user_named_default_is_not_an_account if {
	count(cluster_identity.deny) == 0 with input as [layer([quiet, {"kind": "RoleBinding", "metadata": {"name": "b"}, "subjects": [{"kind": "User", "name": "default"}]}]), planned]
}

test_a_binding_opentofu_makes_is_held_to_it_too if {
	every type in ["kubernetes_cluster_role_binding", "kubernetes_role_binding_v1"] {
		refused := cluster_identity.deny with input as [layer([quiet]), plan([resource(type, {"subject": [{"kind": "ServiceAccount", "name": "default"}]})])]
		count(refused) == 1
		some msg in refused
		startswith(msg, $"/plans/site/platform.json: {type}.it gives rights to the default account")
	}
}

test_reading_nothing_is_refused if {
	cluster_identity.deny == {
		"no pod was read from what Flux applies, so none was checked for the token it holds",
		"no plan was read, so no binding OpenTofu makes was checked for whom it gives rights to",
		"nothing Flux applies was read, so no binding was checked for whom it gives rights to",
	} with input as []
}
