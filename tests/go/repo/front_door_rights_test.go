package repo

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	rbacv1 "k8s.io/api/rbac/v1"

	"homelab/details/deliveries"
)

// readAs reads an object by the names Kubernetes and a chart give its fields.
func readAs(from, into any) error {
	body, err := json.Marshal(from)
	if err != nil {
		return err
	}
	return json.Unmarshal(body, into)
}

// right is one thing an account may do to one kind of object.
type right struct{ group, resource, verb string }

func rightsIn(rules []rbacv1.PolicyRule) map[right]bool {
	out := map[right]bool{}
	for _, rule := range rules {
		for _, group := range rule.APIGroups {
			for _, resource := range rule.Resources {
				for _, verb := range rule.Verbs {
					out[right{group, resource, verb}] = true
				}
			}
		}
	}
	return out
}

// rightsGiven is what a chart's objects let an account do: by namespace, and
// everywhere under no name. A role nobody is bound to lets nobody do anything.
func rightsGiven(t *testing.T, made []map[string]any, account rbacv1.Subject) map[string]map[right]bool {
	t.Helper()
	type named struct{ kind, namespace, name string }
	roles := map[named]map[right]bool{}
	for _, doc := range made {
		if doc["kind"] != "Role" && doc["kind"] != "ClusterRole" {
			continue
		}
		var role rbacv1.Role
		if err := readAs(doc, &role); err != nil {
			t.Fatal(err)
		}
		roles[named{role.Kind, role.Namespace, role.Name}] = rightsIn(role.Rules)
	}
	out := map[string]map[right]bool{}
	for _, doc := range made {
		if doc["kind"] != "RoleBinding" && doc["kind"] != "ClusterRoleBinding" {
			continue
		}
		var binding rbacv1.RoleBinding
		if err := readAs(doc, &binding); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(binding.Subjects, account) {
			continue
		}
		of := named{binding.RoleRef.Kind, "", binding.RoleRef.Name}
		if of.kind == "Role" {
			of.namespace = binding.Namespace
		}
		if out[binding.Namespace] == nil {
			out[binding.Namespace] = map[right]bool{}
		}
		maps.Copy(out[binding.Namespace], roles[of])
	}
	return out
}

// The front door is what the outside speaks to, and what it can read is what
// is lost when it is broken into. So its rights are written here, for the
// namespaces it looks in, and not by its chart, which gives it every Secret
// (#1519). They are the chart's otherwise: one a new version needs and does not
// get stops the door, and one it needs no longer is taken away.
func TestTheFrontDoorMayDoWhatItsChartSaysAndOnlyWhereItLooks(t *testing.T) {
	light(t)
	tree := repository(t)
	kubernetes := settingsOf(t, tree, versionPins)[deliveries.KubernetesVersion]
	releases := chartReleases(t)
	at := slices.IndexFunc(releases, func(r chartRelease) bool { return r.Chart.Name == "traefik" })
	if at < 0 {
		t.Fatal("no release installs Traefik, so nothing was asked of the front door")
	}
	door := releases[at]
	account := rbacv1.Subject{Kind: rbacv1.ServiceAccountKind, Name: door.Name, Namespace: door.Namespace}
	var set struct {
		Providers struct{ KubernetesGateway struct{ Namespaces []string } }
	}
	if err := readAs(door.Values, &set); err != nil {
		t.Fatal(err)
	}
	looks := set.Providers.KubernetesGateway.Namespaces

	// A door or a route anywhere else is one it never sees, and says nothing of.
	uses := map[string]bool{}
	for _, doc := range fluxDocuments(t) {
		version, _ := doc["apiVersion"].(string)
		if namespace, _ := within(doc, []string{"metadata"})["namespace"].(string); strings.HasPrefix(version, "gateway.networking.k8s.io/") && namespace != "" {
			uses[namespace] = true
		}
	}
	if want := slices.Sorted(maps.Keys(uses)); !slices.Equal(slices.Sorted(slices.Values(looks)), want) {
		t.Errorf("the front door looks in %v, and what it serves is declared in %v. Name those namespaces and no other in its settings.", looks, want)
	}

	ours := rightsGiven(t, rendered(t, tree, door, kubernetes), account)
	asItComes := door
	asItComes.Values = maps.Clone(door.Values)
	delete(asItComes.Values, "rbac")
	delete(asItComes.Values, "extraObjects")
	charts := rightsGiven(t, rendered(t, tree, asItComes, kubernetes), account)
	if len(charts[""]) == 0 {
		t.Fatal("the chart gives the front door no right, so ours were held to nothing")
	}

	for namespace := range ours {
		if namespace != "" && !slices.Contains(looks, namespace) {
			t.Errorf("the front door has rights in %s, where it does not look", namespace)
		}
	}
	for _, namespace := range looks {
		has, wants := maps.Clone(ours[""]), maps.Clone(charts[""])
		if has == nil {
			has = map[right]bool{}
		}
		maps.Copy(has, ours[namespace])
		maps.Copy(wants, charts[namespace])
		for one := range wants {
			if !has[one] {
				t.Errorf("the front door may not %s %s (%q) in %s, and its chart says it needs to. It waits for that and serves nothing.", one.verb, one.resource, one.group, namespace)
			}
		}
		for one := range has {
			if !wants[one] {
				t.Errorf("the front door may %s %s (%q) in %s, and its chart does not ask for it", one.verb, one.resource, one.group, namespace)
			}
		}
	}
}
