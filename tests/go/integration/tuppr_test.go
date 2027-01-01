//go:build integration

package integration_test

import (
	"testing"

	"github.com/gruntwork-io/terratest/modules/k8s"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Tuppr is installed, and its key is there only while it is switched on.
//
// The key may do anything to every machine, and Talos makes it when it is
// asked to. Nothing read from the repository says whether one was left behind.
// So the key goes before Tuppr does, and comes after it.
//
// Secrets are asked for by their names alone. What one holds is never read.
//
// covers: integration:tuppr
func TestTupprHasAKeyOnlyWhileItIsSwitchedOn(t *testing.T) {
	t.Parallel()
	opts := k8s.NewKubectlOptions("", kubeconfig(t), tupprNamespace)

	installed := k8s.ListDeployments(t, opts, metav1.ListOptions{LabelSelector: "app.kubernetes.io/name=tuppr"})
	require.Len(t, installed, 1, "Tuppr is not installed: has Flux reconciled its HelmRelease?")
	if wanted := installed[0].Spec.Replicas; wanted == nil || *wanted > 0 {
		t.Skip("Tuppr is switched on, so an upgrade is under way and its key belongs there")
	}

	keys, err := k8s.RunKubectlAndGetOutputE(t, opts, "get", "secret/tuppr-talosconfig", "serviceaccounts.talos.dev/tuppr-talosconfig",
		"--ignore-not-found", "--output", "name")
	require.NoError(t, err, "asking whether Tuppr has a key")
	require.Empty(t, keys, "Tuppr is switched off, and a key that may do anything to every machine is still there")
}
