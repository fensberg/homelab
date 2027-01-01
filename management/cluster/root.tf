# =============================================================================
# A site's cluster root: the machines, Talos and the cluster's network, ending
# when every node is Ready.
#
# Everything it builds is the module's (modules/infrastructure/cluster). What
# is here is what makes this a root rather than a module: which providers, at
# which versions, configured from which credentials (versions.tf), and where
# its state is kept (backend_pg.tf.disabled). A second site is this root again
# with another site selected, so nothing a site builds is written twice.
# =============================================================================

variable "release" {
  type        = string
  default     = ""
  description = <<-EOT
    Where the platform's releases are published: the registry address of this
    repository's platform package. Handed in by the contractor, which reads
    the repository's name rather than having it written here.
  EOT
}

variable "digest" {
  type        = string
  default     = ""
  description = <<-EOT
    Which release of the platform this root runs: the digest of the package,
    from the site's line in management/versions.json. A digest and not the
    version beside it, because a version is a name a registry can be made to
    answer differently and a digest is the contents.
  EOT
}

variable "unreleased" {
  type        = string
  default     = ""
  description = <<-EOT
    A tree holding the modules as they are in a checkout, read instead of a
    release. For a check that has to see a change before it is released, and
    never for a run against a site: the contractor clears it. With none of
    the three given there is no source to read, and the root runs nothing.
  EOT
}

variable "site" {
  type        = string
  default     = "site0"
  description = "Which key in the config's sites map to build. Checked by the module."
}

variable "config_path" {
  type        = string
  default     = "../../config/management.rendered.json"
  description = "Path to the rendered config JSON, read by the module and by the provider blocks."
}

variable "offline" {
  type        = bool
  default     = false
  description = "Whether this plan must reach nothing. See the module."
}

variable "overlay_key_wanted" {
  type        = bool
  default     = false
  description = "Whether the hypervisor's overlay key should exist. See the module."
}

# Only what the provider blocks need. Everything else the config holds is
# read by the module.
locals {
  config          = jsondecode(file(var.config_path))
  site            = local.config.sites[var.site]
  hypervisors     = [for k in sort(keys(local.site.hypervisor.nodes)) : local.site.hypervisor.nodes[k]]
  overlay_network = local.site.overlay_network
}

variable "hardware" {
  type = object({
    nodes = map(object({
      memory_bytes = number
      cores        = number
      sockets      = number
      cpu_model    = string
      gpus         = list(object({ vendor = string, device = string }))
      machines     = list(object({ id = number, memory_bytes = number, cores = number, is_template = optional(bool, false) }))
    }))
  })
  default     = null
  description = <<-EOT
    What each of the site's hypervisors has, by its key in the config: read
    off the host by the contractor and handed over, never written down. Its
    memory, processors, display devices, and every machine already on it:
    the readings that hold still, because this is recorded and the estate is
    held to matching it. Not the size of a datastore, which moves by the
    minute and is a measurement for a chart. Null only where nothing has
    asked a hypervisor yet - a plan of a site no record has these for.
  EOT
}

variable "running" {
  type = object({
    talos      = string
    kubernetes = string
    images     = map(map(string))
  })
  default     = null
  description = <<-EOT
    What the site's machines run now, read off them by the contractor and
    handed over, so that a converge writes each one the versions it has. See
    the module. Null only where no machine runs yet, or in a plan of a site no
    record has this for.
  EOT
}

module "cluster" {
  # Fetched by the digest of the package, which is the contents.
  # policy/semgrep/released-modules.yml and
  # policy/conftest/rules/plan_released_modules hold it to that.
  source = var.unreleased != "" ? "${var.unreleased}/modules/infrastructure/cluster" : "oci://${var.release}//modules/infrastructure/cluster?digest=${var.digest}"

  site               = var.site
  config_path        = var.config_path
  offline            = var.offline
  overlay_key_wanted = var.overlay_key_wanted
  running            = var.running
}

# The module's outputs, under the names the contractor and the platform root
# read them by.
output "kubeconfig" {
  value     = module.cluster.kubeconfig
  sensitive = true
}

output "talosconfig" {
  value     = module.cluster.talosconfig
  sensitive = true
}

output "cluster_access" {
  value     = module.cluster.cluster_access
  sensitive = true
}

output "overlay_network_auth_key" {
  value     = module.cluster.overlay_network_auth_key
  sensitive = true
}

output "overlay_router_tag" {
  value = module.cluster.overlay_router_tag
}

output "site_network" {
  value = module.cluster.site_network
}

# Each worker still at a size its pool no longer says, by address octet. The
# replace path reads it to know which workers to replace (#926), and the as-
# built record carries it. It reaches here only now that every site's pinned
# release has it (#924).
output "workers_behind_their_pool" {
  value = module.cluster.workers_behind_their_pool
}

# What the hypervisors have, as it was handed in. An output so that the state
# holds it: the as-built record is taken from the state, and a pull request's
# plan, which can ask no hypervisor anything, reads the facts from the record.
#
# Here in the root and not in the module, for now. A site's module is the one
# its release holds, and a root that handed this to a module released before
# the module had anywhere to take it would not plan.
output "hardware" {
  value = var.hardware
}

# What the machines run, as it was handed in, for the same reason.
output "running" {
  value = var.running
}
