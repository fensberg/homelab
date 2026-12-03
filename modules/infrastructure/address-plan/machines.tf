# Every machine a site runs: its address, VM id, name and hypervisor (by its
# key in the config).
#
# Reproduced exactly from what the cluster root computed before this module
# existed, because a machine whose address or VM id moves is a machine the
# next plan replaces.
locals {
  # A site's name, sanitised into something DNS-shaped: VM names, the Talos
  # cluster name and every derived name use it. Falls back to the key.
  slugs = {
    for key, s in var.sites : key => (
      trim(lower(replace(try(s.name, ""), "/[^A-Za-z0-9]+/", "-")), "-") != ""
      ? trim(lower(replace(s.name, "/[^A-Za-z0-9]+/", "-")), "-")
      : key
    )
  }

  # A site's hypervisors by their key in the config (node0, node1), in key
  # order. The key, never the hostname: a machine's hypervisor becomes part of
  # resource addresses in the site root, an address is printed by every tool
  # that touches it, and the hostname is a vault value (#585).
  hypervisors = {
    for key, s in var.sites : key => sort(keys(try(s.hypervisor.nodes, {})))
  }

  control_planes = {
    for key, s in var.sites : key => {
      for i in range(s.control_plane_count) : tostring(local.control_plane_band + i) => {
        host_octet = local.control_plane_band + i
        ip         = cidrhost(local.ranges[key].node_cidr, local.control_plane_band + i)
        name       = format("%s-cp-%d", local.slugs[key], local.control_plane_band + i)
        vm_id      = s.octet * 1000 + local.control_plane_band + i
        hypervisor = length(local.hypervisors[key]) > 0 ? local.hypervisors[key][i % length(local.hypervisors[key])] : ""
      }
    }
  }

  # Workers come in pools, as a cloud's node pools and Cluster API's
  # MachineDeployments do: each pool a count, a size and where it runs. A
  # pool says which hypervisor its machines are on, so adding a hypervisor
  # moves no machine that is already placed, and where its addresses start
  # (first), because here a machine's address is its identity: its VM id and
  # its name are worked out from the same octet. That is the one field of our
  # own, and it goes when addresses come from IPAM (epoch 05, "Cluster API
  # evaluated").
  #
  # Pools that overlap would merge into one machine here, the later pool
  # winning; the cluster root's registry refuses that before it can happen.
  workers = {
    for key, s in var.sites : key => merge(
      # A site that still says worker_count: its workers are one pool, dealt
      # round the hypervisors and sized as workers were before pools. Kept
      # while a site's pinned release reads only worker_count, and removed
      # when every site's config says worker_pools (epoch 05, "Worker pools").
      {
        for i in range(try(s.worker_count, 0)) : tostring(local.worker_band + i) => {
          pool       = "workers"
          host_octet = local.worker_band + i
          ip         = cidrhost(local.ranges[key].node_cidr, local.worker_band + i)
          name       = format("%s-wk-%d", local.slugs[key], local.worker_band + i)
          vm_id      = s.octet * 1000 + local.worker_band + i
          hypervisor = length(local.hypervisors[key]) > 0 ? local.hypervisors[key][i % length(local.hypervisors[key])] : ""
          cores      = 6
          memory_mib = 8192
        }
      },
      [
        for pool, p in try(s.worker_pools, {}) : {
          # An address past the subnet is left out rather than computed, so a
          # pool that runs off the band reaches the registry's refusal instead
          # of failing here first.
          for i in range(p.count) : tostring(p.first + i) => {
            pool       = pool
            host_octet = p.first + i
            ip         = cidrhost(local.ranges[key].node_cidr, p.first + i)
            name       = format("%s-wk-%d", local.slugs[key], p.first + i)
            vm_id      = s.octet * 1000 + p.first + i
            hypervisor = p.hypervisor
            cores      = p.num_cores
            memory_mib = p.memory_mib
          } if p.first + i >= 0 && p.first + i <= 255
        }
      ]...
    )
  }

  dmz_zones = {
    for key, s in var.sites : key => {
      for i, zone in sort(keys(try(s.dmz_zones, {}))) : zone => {
        name    = zone
        index   = i
        cidr    = "10.${s.octet}.${local.dmz_first_subnet + i}.0/24"
        gateway = "10.${s.octet}.${local.dmz_first_subnet + i}.1"
        vnet    = "vnetdmz${i}"
        vni     = 12000 + s.octet * 100 + i
        nodes   = try(s.dmz_zones[zone].node_count, 0) > 0 ? s.dmz_zones[zone].node_count : 1
      }
    }
  }

  dmz = {
    for key, s in var.sites : key => merge({}, [
      for zone, z in local.dmz_zones[key] : {
        for j in range(z.nodes) : "${zone}-${local.dmz_band + j}" => {
          zone       = zone
          host_octet = local.dmz_band + j
          ip         = cidrhost(z.cidr, local.dmz_band + j)
          # Named for what it is, as a control plane is cp and a worker wk,
          # and numbered by the end of its address as they are. A second
          # zone's machines have the same addresses on another subnet, so
          # from the second zone on the zone's number is in the name too.
          name       = "${local.slugs[key]}-dmz${z.index == 0 ? "" : z.index}-${local.dmz_band + j}"
          vm_id      = s.octet * 1000 + 300 + z.index * 10 + j
          hypervisor = length(local.hypervisors[key]) > 0 ? local.hypervisors[key][(z.index + j) % length(local.hypervisors[key])] : ""
        }
      }
    ]...)
  }
}

# No two fixed addresses share a host number, or two Services would claim one
# address. Its own object and not a second validation on the variable, so a
# test that expects it to refuse names it alone (#929); the variable keeps the
# one about the band.
resource "terraform_data" "fixed_addresses_share_no_host" {
  lifecycle {
    precondition {
      condition     = length(distinct(values(var.fixed_addresses))) == length(var.fixed_addresses)
      error_message = "Two fixed addresses share a host number, so two Services would claim one address."
    }
  }
}
