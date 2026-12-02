output "kubeconfig" {
  value     = talos_cluster_kubeconfig.this.kubeconfig_raw
  sensitive = true
}

output "talosconfig" {
  value     = data.talos_client_configuration.this.talos_config
  sensitive = true
}

# What management/platform/ configures its kubernetes provider from. The
# provider's structured form rather than the kubeconfig to parse: each
# certificate is a value of its own, so a plan against the as-built record
# gets a stand-in of the right shape for each.
output "cluster_access" {
  value     = talos_cluster_kubeconfig.this.kubernetes_client_configuration
  sensitive = true
}

# Each worker still at a size its pool no longer says, by its address octet,
# which is no secret where its name would be. A pool's new size reaches a
# worker only when it is replaced (compute.tf), so this is what is left to
# replace. Empty when every worker is the size its pool says.
output "workers_behind_their_pool" {
  value = sort([
    for k, vm in proxmox_virtual_environment_vm.talos_worker : k
    if vm.cpu[0].cores != local.workers[k].cores || vm.memory[0].dedicated != local.workers[k].memory_mib
  ])
}
