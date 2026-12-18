# The cloud controllers (#1073, docs/epochs/05-node-lifecycle.md).
#
# Vendors: Proxmox's cloud controller (sergelogvinov) for the machines, and
# Talos's (Sidero Labs) for approving kubelet serving certificates, both
# approved in scripts/approved-suppliers.yml and pinned by version in
# scripts/versions.env. Rendered into cloud-controllers/ beside this file by
# `task render-cloud-controllers`.
#
# Here and not in Flux's tree, for the CNI's reason. Every kubelet starts
# with an external cloud provider, so a machine's Node waits, tainted, until
# a cloud controller has seen it, and nothing that does not tolerate that
# taint runs: Flux, CoreDNS, everything. So the controllers come up with the
# cluster, after Cilium (they run on the pod network) and before the health
# gate (which waits for CoreDNS).
#
# The machines' controller holds a token for the hypervisor. It is put in a
# Secret by kubectl here, from the vault, and never in a resource, so it
# never enters OpenTofu's state (agreed 2026-12-14). What the token can read
# is decided on the hypervisor (management/hypervisor/hypervisor-prep.yml,
# the cloud controller's token): the site's machines, and nothing to change.

locals {
  cloud_controller = local.site.hypervisor.cloud_controller

  # A Proxmox cluster answers for every one of its nodes on any of them, so
  # the controller is given one: the first, in key order, as the storage
  # driver is.
  cloud_controller_hypervisor = local.site.hypervisor.nodes[sort(keys(local.site.hypervisor.nodes))[0]]

  # The controller's own configuration file. By name and not by address: the
  # certificate names the host. The region is the site, which is what the
  # storage driver reads from a Node; the zone is the hypervisor the machine
  # is on, read from the hypervisor itself.
  cloud_controller_config = yamlencode({
    features = {
      # proxmox://<region>/<vm id>, the provider ID of a machine this estate
      # builds; the other form is Cluster API's.
      provider = "default"
      # A machine's addresses as its kubelet reports them, as they are
      # today; the other modes ask the guest agent. An object, not a word:
      # v0.16 refuses a string here, and a controller that cannot read its
      # configuration initialises no node, so every node kept the taint that
      # holds Flux off it (#1111).
      network = { mode = "default" }
    }
    clusters = [{
      url      = "https://${local.cloud_controller_hypervisor.hostname}:8006/api2/json"
      insecure = false
      # The hypervisor's authority, where the manifest mounts it, said rather
      # than left to the image finding it among the system's.
      ca_file      = "/etc/ssl/certs/hypervisor.pem"
      token_id     = local.cloud_controller.token_id
      token_secret = local.cloud_controller.token_secret
      region       = var.site
    }]
  })

  cloud_controllers = "${path.module}/cloud-controllers"
}

resource "terraform_data" "cloud_controllers" {
  # Cilium first: both controllers run on the pod network.
  depends_on = [terraform_data.cilium]

  # Applied again when either render changes, or the configuration does. A
  # hash and not the configuration: the token stays out of state.
  triggers_replace = [
    filesha256("${local.cloud_controllers}/machines.yaml"),
    filesha256("${local.cloud_controllers}/certificates.yaml"),
    sha256(local.cloud_controller_config),
    sha256(local.cloud_controller.authority),
  ]

  provisioner "local-exec" {
    # In the environment of the command and nowhere else: a provisioner's
    # environment is not kept in state.
    environment = {
      KUBECONFIG_CONTENT  = talos_cluster_kubeconfig.this.kubeconfig_raw
      CONFIG              = local.cloud_controller_config
      AUTHORITY           = local.cloud_controller.authority
      HYPERVISOR_HOSTNAME = local.cloud_controller_hypervisor.hostname
      HYPERVISOR_ADDRESS  = local.cloud_controller_hypervisor.ip
    }
    interpreter = ["/bin/bash", "-c"]
    command     = <<-EOT
      set -euo pipefail
      dir=$(mktemp -d)
      trap 'rm -rf "$dir"' EXIT
      printf '%s' "$KUBECONFIG_CONTENT" >"$dir/kubeconfig"
      export KUBECONFIG="$dir/kubeconfig"

      # The Secret, written whole each time, so a token the play has made
      # again replaces the old one. The authority is kept base64-encoded on
      # one line in the vault, as the play stores it.
      printf '%s' "$CONFIG" >"$dir/config.yaml"
      printf '%s' "$AUTHORITY" | base64 -d >"$dir/authority.crt"
      kubectl -n kube-system create secret generic cloud-controller \
        --from-file=config.yaml="$dir/config.yaml" \
        --from-file=authority.crt="$dir/authority.crt" \
        --dry-run=client -o yaml | kubectl apply -f -

      # The render names the hypervisor by placeholder, as a Flux manifest
      # would, because the name and the address are the site's. Only these
      # two are filled; any other $${...} would be left and refused by the
      # API server as an invalid value, not silently emptied.
      sed -e "s|\$${HYPERVISOR_HOSTNAME}|$HYPERVISOR_HOSTNAME|g" \
        -e "s|\$${HYPERVISOR_ADDRESS}|$HYPERVISOR_ADDRESS|g" \
        "${local.cloud_controllers}/machines.yaml" | kubectl apply -f -
      kubectl apply -f "${local.cloud_controllers}/certificates.yaml"

      # A Secret's change reaches a running pod's mounted files but not a
      # process that read them at start. Restarted every time this runs,
      # which is only when something above changed, so a new token is the
      # one in use.
      kubectl -n kube-system rollout restart deployment/cloud-controller

      # Waited for here, so a controller that cannot start is reported at
      # the step that installed it, not as a health gate that times out.
      kubectl -n kube-system rollout status deployment/cloud-controller --timeout=5m
      kubectl -n kube-system rollout status deployment/kubelet-certificate-approver --timeout=5m
    EOT
  }
}
