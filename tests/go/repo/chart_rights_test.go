package repo

import (
	"fmt"
	"maps"
	"slices"
	"testing"

	"homelab/details/deliveries"
)

const certificates = "it keeps each certificate in a Secret beside what uses it, and the chart has no narrower setting (#1519)"

// secretReaders is each account's role that may read the Secrets of every
// namespace, and why it has to. A chart asks for this without a word, and
// what reads a Secret can be broken into like anything else, so a role that
// is not here is refused, and one that no chart makes any more is too.
var secretReaders = map[string]string{
	"cert-manager ClusterRole/cert-manager-cainjector":                certificates,
	"cert-manager ClusterRole/cert-manager-controller-certificates":   certificates,
	"cert-manager ClusterRole/cert-manager-controller-challenges":     certificates,
	"cert-manager ClusterRole/cert-manager-controller-clusterissuers": certificates,
	"cert-manager ClusterRole/cert-manager-controller-issuers":        certificates,
	"cert-manager ClusterRole/cert-manager-controller-orders":         certificates,

	"cloudnative-pg ClusterRole/cloudnative-pg":                        "it makes each database's credentials beside the database, in any namespace (#1519)",
	"kube-prometheus-stack ClusterRole/kube-prometheus-stack-operator": "it writes each Prometheus and Alertmanager its settings as a Secret, and the chart has no setting for its role (#1519)",
	"traefik ClusterRole/traefik-traefik":                              "it serves the certificates a Gateway names, and the chart cannot narrow it with the Gateway provider (#1519)",
}

// No chart gives what it installs the Secrets of every namespace, unless it
// is said here why it cannot do without them (#1261).
//
// Read off what the chart makes of our settings and not off the settings: a
// chart gives the right by default, and takes a setting it does not read
// without a word. A Role is not asked: it reaches its own namespace alone.
func TestNoChartReadsEverySecretUnlessItSaysWhy(t *testing.T) {
	light(t)
	tree := repository(t)
	kubernetes := settingsOf(t, tree, versionPins)[deliveries.KubernetesVersion]
	roles, seen := 0, map[string]bool{}
	for _, r := range chartReleases(t) {
		for _, doc := range rendered(t, tree, r, kubernetes) {
			if doc["kind"] != "ClusterRole" {
				continue
			}
			roles++
			metadata, _ := doc["metadata"].(map[string]any)
			what := fmt.Sprintf("%s ClusterRole/%s", r.Name, metadata["name"])
			if !readsSecrets(doc) {
				continue
			}
			seen[what] = true
			if secretReaders[what] == "" {
				t.Errorf("%s may read the Secrets of every namespace: the storage driver's token, the database's passwords and the runners' keys.\n\nTurn it off or down to one namespace in the chart's settings. If it cannot work without them, say why in secretReaders.", what)
			}
		}
	}
	if roles == 0 {
		t.Error("no chart makes a ClusterRole, so nothing was asked of one")
	}
	for _, what := range slices.Sorted(maps.Keys(secretReaders)) {
		if !seen[what] {
			t.Errorf("%s is let read every Secret, and no chart gives it that. Take it out of secretReaders.", what)
		}
	}
}

// readsSecrets is whether a role may read a Secret it is not told the name of.
func readsSecrets(role map[string]any) bool {
	rules, _ := role["rules"].([]any)
	return slices.ContainsFunc(rules, func(rule any) bool {
		names := func(key string, wanted ...string) bool {
			given, _ := rule.(map[string]any)[key].([]any)
			return slices.ContainsFunc(given, func(one any) bool {
				return one == "*" || slices.ContainsFunc(wanted, func(w string) bool { return one == w })
			})
		}
		named, _ := rule.(map[string]any)["resourceNames"].([]any)
		return len(named) == 0 && names("apiGroups", "") && names("resources", "secrets") && names("verbs", "get", "list", "watch")
	})
}
