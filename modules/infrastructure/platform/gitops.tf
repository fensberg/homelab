# =============================================================================
# GitOps controller. Vendor: Flux.
#
# Flux is not installed from here. Talos creates it once, at a build, from the
# control planes' inline manifests: the rendered components every site shares
# and the site's own sync, clusters/<site>/flux-system/gotk-sync.yaml, with its
# path written out. Flux reconciles both from git after that, and
# kustomize-controller takes them over from Talos (--override-manager=talos).
# See modules/infrastructure/cluster/talos.tf and #963.
#
# What stays here is the namespace. OpenTofu writes secrets Flux reads into
# it, cluster-vars among them, so it has to exist before Flux does.
#
# The sync is anonymous, and there is no credential here to create. This
# repository is public, so the GitRepository's https:// clone succeeds
# unauthenticated; the secret that used to live here held a source-control
# token to authenticate a request that never needed authenticating. The cost
# was not theoretical - a secret OpenTofu creates is a secret in OpenTofu
# state, so it made a leaked state file yield a live token in exchange for
# nothing. If this repository is ever made private, the credential comes back
# with that cost attached and belongs in the decision, not in a quiet edit;
# policy/conftest/rules/gitops/gitops.rego says so where somebody would be about to.
# =============================================================================

resource "kubernetes_namespace" "flux_system" {
  metadata {
    name = "flux-system"
  }

  # Flux labels its own namespace once it is running - app.kubernetes.io/*
  # and kustomize.toolkit.fluxcd.io/*. OpenTofu did not put them there and
  # would strip them on every run, so Flux re-added them, so the next converge
  # showed the same update again.
  #
  # Harmless on its own, and that is the problem: a change that appears in
  # every plan is a change nobody reads, and it is the one a real change hides
  # behind. Ownership of those labels belongs to Flux.
  lifecycle {
    ignore_changes = [metadata[0].labels]
  }
}
