package rules.default_namespace_test

import data.rules.default_namespace
import rego.v1

layer(docs) := {"path": "/tmp/layer-0.json", "contents": {"layer": {"name": "infra", "path": "infrastructure/configs"}, "documents": docs}}

plan(resources) := {"path": "/plans/site/platform.json", "contents": {"planned_values": {"root_module": {"resources": resources}}}}

resource(type, values) := {"address": $"{type}.it", "type": type, "values": values}

service(metadata) := {"kind": "Service", "metadata": object.union({"name": "web"}, metadata)}

made(namespace) := plan([resource("kubernetes_secret", {"metadata": [{"name": "s", "namespace": namespace}]}), resource("other", {"metadata": [{"namespace": "default"}]})])

test_a_namespace_of_its_own_is_accepted if {
	count(default_namespace.deny) == 0 with input as [layer([service({"namespace": "shop"})]), made("shop")]
}

test_what_lives_in_no_namespace_need_name_none if {
	count(default_namespace.deny) == 0 with input as [layer([{"kind": "ClusterRole", "metadata": {"name": "r"}}]), made("shop")]
}

test_the_default_namespace_by_name_is_refused_for_any_kind if {
	default_namespace.deny == {"infrastructure/configs: Cluster db is put in the default namespace. Put it in one of its own."} with input as [layer([{"kind": "Cluster", "metadata": {"name": "db", "namespace": "default"}}]), made("shop")]
}

test_naming_none_is_refused if {
	default_namespace.deny == {"infrastructure/configs: Service web names no namespace, and lands in the default one. Name the one it belongs in."} with input as [layer([service({})]), made("shop")]
}

test_what_opentofu_puts_there_is_refused if {
	default_namespace.deny == {"/plans/site/platform.json: kubernetes_secret.it is put in the default namespace. Put it in one of its own."} with input as [layer([]), made("default")]
}

test_reading_nothing_is_refused if {
	default_namespace.deny == {
		"no plan was read, so nothing OpenTofu makes was checked for the namespace it is in",
		"nothing Flux applies was read, so nothing was checked for the namespace it is in",
	} with input as []
}
