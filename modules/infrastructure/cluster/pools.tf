# =============================================================================
# Resource pools: the hypervisor's machine list, grouped by what a machine is for.
# Vendor: Proxmox VE (bpg/proxmox provider).
# =============================================================================

# WHY THIS EXISTS
#
# Proxmox's left-hand tree is one flat list of machines per node, ordered by VM
# id. That is legible at five machines and stops being legible well before the
# estate stops growing, and the thing an operator actually wants to know when
# looking at it - is this one holding etcd, or is it a worker I can drain - is
# exactly what a flat list does not say.
#
# A pool is Proxmox's own answer, so this is not a scheme invented here.
#
# BY FUNCTION, NOT BY ANYTHING ELSE
#
# The grouping is what a machine is FOR. Not where it runs: the hypervisor
# already groups by node, and a second copy of that answer adds nothing. Not
# who owns it: there is one operator. Not lifecycle stage: the management tier
# has no staging and no production, and borrowing those words from the workload
# tier is the mistake CLAUDE.md names explicitly.
#
# Function is also the only axis that stays true as the estate grows. A machine
# can move between hypervisors, change size, be rebuilt on a new image - and
# remain a control plane throughout. The pool it belongs to should survive all
# of that, and this one does.
#
# A POOL FOR EACH FUNCTION, AND NOT ONE RESOURCE OVER A MAP OF THEM
#
# redactKeys strips any `for_each` key that is not purely numeric, and it is
# right to: a key can be a hypervisor's real hostname, which is a vault value.
# So pools keyed by function would each be `<redacted>` in a plan. A resource's
# name is public by construction - it is written in this file and cannot carry
# a value from the vault - so the function is there, and a plan says which pool
# it is about.

# --- the pools ---------------------------------------------------------------
#
# pool_id carries the site name, and that is a real decision rather than
# decoration. Pools are datacenter-scoped objects: two sites sharing a Proxmox
# cluster would collide on an unprefixed `control-plane`, and the collision does
# not error - Proxmox silently adopts the other estate's machines into this
# estate's pool. The config supports several sites by design, so the collision
# is expressible, and a prefix is the cheapest way to make it impossible.
#
# site_name rather than the site key, because a pool id is estate-facing: the
# hypervisor console shows it, and the console is where somebody is working out
# what they are looking at. The VM names already do the same.
#
# The comment reaches that console too, which is the whole point of the
# exercise - somebody looking at the tree should be told what a group is
# without coming back here to read HCL.

locals {
  # The names the hypervisor confines the converge's, the storage driver's and
  # the cloud controller's tokens by, written once for these pools and for what
  # the contractor tells the hypervisor to grant.
  storage_names = jsondecode(file("${path.module}/../../../config/facts/storage-names.json"))

  # The storage the hypervisor's playbook makes for this site's machine images.
  image_storage = "${var.site}${local.storage_names.image_storage_suffix}"
}

resource "proxmox_virtual_environment_pool" "control_plane" {
  pool_id = "${local.site_name}${local.storage_names.control_plane_pool_suffix}"
  comment = "Talos control planes. etcd quorum lives here, so draining one is a quorum decision."
}

resource "proxmox_virtual_environment_pool" "workers" {
  pool_id = "${local.site_name}${local.storage_names.worker_pool_suffix}"
  comment = "Talos workers. CI and anything else that may be evicted and rescheduled."
}

resource "proxmox_virtual_environment_pool" "untrusted" {
  pool_id = "${local.site_name}${local.storage_names.untrusted_pool_suffix}"
  comment = "Untrusted zones. Off the overlay, tainted, one per workload - and the machines an operator should look at first when something is wrong."
}

resource "proxmox_virtual_environment_pool" "templates" {
  pool_id = "${local.site_name}${local.storage_names.template_pool_suffix}"
  comment = "Talos templates, one per hypervisor for the version the site runs. Clone sources rather than running machines."
}

# --- who is in them ----------------------------------------------------------
#
# A machine is made inside its pool: compute.tf gives each its `pool_id`. The
# converge's token may make a machine nowhere else (#923), and a machine made
# first and added afterwards is for a moment in none.
#
# Read off the pool's resource, so that a site taken down loses its machines
# before their pool, which Proxmox will not delete with a machine in it.
#
# A machine that stands is not changed by it. The provider reads the pool a
# machine is in back from the hypervisor, so one already in its pool has
# nothing to alter.
#
# Until 2026-12 a resource of its own put each machine in its pool. Those are
# forgotten, and not destroyed: destroying one takes a running machine out of
# its pool, and then the token cannot reach it.
removed {
  from = proxmox_pool_membership.control_plane
  lifecycle { destroy = false }
}

removed {
  from = proxmox_pool_membership.workers
  lifecycle { destroy = false }
}

removed {
  from = proxmox_pool_membership.untrusted
  lifecycle { destroy = false }
}
