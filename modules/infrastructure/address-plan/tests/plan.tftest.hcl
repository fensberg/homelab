# The address plan, asserted on its own: what one site gets, that two sites
# never share a range, what it refuses, and when it names things.

variables {
  sites = {
    site0 = {
      name                = "North Street Office"
      octet               = 10
      control_plane_count = 3
      worker_pools = {
        general = { hypervisor = "node0", first = 200, count = 1, num_cores = 6, memory_mib = 8192 }
        large   = { hypervisor = "node1", first = 201, count = 1, num_cores = 8, memory_mib = 16384 }
      }
      dmz_zones = { games = { node_count = 2 } }
      hypervisor = { nodes = {
        node0 = { hostname = "hv-a", ip = "192.0.2.10" }
        node1 = { hostname = "hv-b", ip = "192.0.2.11" }
      } }
    }
    site1 = {
      name                = ""
      octet               = 20
      control_plane_count = 1
      hypervisor          = { nodes = { node0 = { hostname = "hv-c", ip = "198.51.100.10" } } }
    }
  }
}

# The addresses machines already have. A change to any of these is a machine
# the next converge replaces.
run "a_site_keeps_its_machines_addresses" {
  command = plan

  assert {
    condition     = output.sites.site0.control_planes["100"].ip == "10.10.10.100" && output.sites.site0.control_planes["100"].vm_id == 10100
    error_message = "the first control plane moved"
  }
  assert {
    condition     = output.sites.site0.workers["201"].ip == "10.10.10.201" && output.sites.site0.workers["201"].vm_id == 10201
    error_message = "a worker moved"
  }
  assert {
    condition     = output.sites.site0.dmz["games-101"].ip == "10.10.30.101" && output.sites.site0.dmz["games-101"].vm_id == 10301
    error_message = "an untrusted machine moved"
  }
  assert {
    condition     = output.sites.site0.control_planes["101"].hypervisor == "node1"
    error_message = "placement is no longer round-robin over the sorted hypervisors, or a machine names its hypervisor by something other than its config key"
  }
  assert {
    condition     = output.sites.site0.slug == "north-street-office" && output.sites.site1.slug == "site1"
    error_message = "a slug is not the sanitised name, falling back to the key"
  }
}

# Pods and services are the site's own, site0 included, and no two sites
# share any range at all.
run "no_two_sites_share_a_range" {
  command = plan

  assert {
    condition     = output.sites.site0.pod_cidr == "10.110.0.0/16" && output.sites.site0.service_cidr == "10.196.40.0/22"
    error_message = "site0's pods and services are not its own"
  }
  assert {
    condition = length(distinct(flatten([
      for s in values(output.sites) : [s.site_cidr, s.pod_cidr, s.service_cidr]
    ]))) == 3 * length(output.sites)
    error_message = "two sites share a range"
  }
  assert {
    condition     = output.sites.site1.asn == 65020 && output.sites.site1.vnet_vni == 11020
    error_message = "a site's SDN identities are not derived from its octet"
  }
  # Proxmox caps a vnet id at eight characters, and the nodes' vnet must not
  # be an untrusted zone's: that is the whole of what a zone's own vnet buys.
  assert {
    condition = alltrue([
      for s in values(output.sites) :
      length(s.vnet) > 0 && length(s.vnet) <= 8 && !contains([for z in values(s.dmz_zones) : z.vnet], s.vnet)
    ])
    error_message = "a site's nodes do not sit on a vnet of their own that Proxmox accepts"
  }
}

# A route is declared once and lands in each site's own service range, at
# the same host number, inside the band Kubernetes never allocates itself.
run "a_fixed_address_is_each_sites_own" {
  command = plan

  variables {
    fixed_addresses = { game-server = 46 }
  }

  assert {
    condition     = output.sites.site0.fixed_addresses["game-server"] == "10.196.40.46" && output.sites.site1.fixed_addresses["game-server"] == "10.196.80.46"
    error_message = "a fixed address is not the host number in each site's own service range"
  }
}

run "a_fixed_address_outside_the_hand_picked_band_is_refused" {
  command = plan

  variables {
    fixed_addresses = { game-server = 64 }
  }

  expect_failures = [var.fixed_addresses]
}

run "two_fixed_addresses_cannot_share_a_host" {
  command = plan

  variables {
    fixed_addresses = { game-server = 46, dashboard = 46 }
  }

  expect_failures = [terraform_data.fixed_addresses_share_no_host]
}

run "names_wait_for_a_domain" {
  command = plan

  assert {
    condition     = length(output.records) == 0
    error_message = "names were invented with no domain declared"
  }
}

run "names_and_aliases_once_there_is_a_domain" {
  command = plan

  variables {
    domain  = "example.com"
    aliases = { proxmox = "site0" }
  }

  assert {
    condition     = output.records["cp-100.site0.example.com"] == "10.10.10.100"
    error_message = "a machine has no name"
  }
  assert {
    condition     = output.records["proxmox.site0.example.com"] == "192.0.2.10"
    error_message = "a site's hypervisor has no name"
  }
  assert {
    condition     = output.records["proxmox.example.com"] == output.records["proxmox.site0.example.com"]
    error_message = "the alias does not point where it says"
  }
}

run "an_alias_to_an_undeclared_site_is_refused" {
  command = plan

  variables {
    domain  = "example.com"
    aliases = { proxmox = "site9" }
  }
  expect_failures = [var.aliases]
}

# The control-plane and worker bands cannot meet. talos.tf merges the two maps
# keyed by host octet, and a duplicate key there drops a machine silently
# rather than failing. A hundred control planes is the most the band holds.
run "the_bands_cannot_collide" {
  command = plan

  variables {
    sites = {
      a = { octet = 10, control_plane_count = 100, worker_pools = { w = { hypervisor = "node0", first = 200, count = 1, num_cores = 1, memory_mib = 1024 } } }
    }
  }

  assert {
    condition = length(distinct(concat(
      [for m in values(output.sites.a.control_planes) : m.ip],
      [for m in values(output.sites.a.workers) : m.ip],
    ))) == 101
    error_message = "a control plane and a worker share an address; the bands overlap"
  }
}

# An alias to something the site does not have is reported for the edge to
# refuse, rather than failing the plan here or vanishing without a word.
run "an_alias_to_a_missing_service_is_reported" {
  command = plan

  variables {
    domain  = "example.invalid"
    aliases = { grafana = "site0" }
  }

  assert {
    condition     = length(output.unresolved_aliases) == 1 && output.unresolved_aliases[0] == "grafana -> site0" && !contains(keys(output.records), "grafana.example.invalid")
    error_message = "an alias with no target was not reported, or was given a record"
  }
}

# What a person types is a name, reached at a fixed address. Every site that
# has the address has the name with the site in it, and the site an alias
# points at has the short one, which is the one it is then served by.
run "a_name_is_each_sites_own_and_short_where_an_alias_says_so" {
  command = plan

  variables {
    domain          = "example.com"
    aliases         = { porch = "site1" }
    fixed_addresses = { the-yard = 5 }
    served          = { porch = "the-yard", gate = "the-yard" }
  }

  assert {
    condition     = output.records["porch.site0.example.com"] == "10.196.40.5" && output.records["porch.site1.example.com"] == "10.196.80.5" && output.records["porch.example.com"] == "10.196.80.5"
    error_message = "a name does not resolve to its fixed address in each site, with the alias at the site it points to"
  }
  assert {
    condition     = output.sites.site0.served.porch == { hostname = "porch.site0.example.com", at = "the-yard", address = "10.196.40.5" }
    error_message = "a site an alias does not point at is not served by the name with the site in it"
  }
  assert {
    condition     = output.sites.site1.served.porch.hostname == "porch.example.com" && output.sites.site1.served.gate.hostname == "gate.site1.example.com"
    error_message = "the site an alias points at is not served by the short name, or a name with no alias was given one"
  }
}

run "nothing_is_served_by_name_until_there_is_a_domain" {
  command = plan

  variables {
    fixed_addresses = { the-yard = 5 }
    served          = { porch = "the-yard" }
  }

  assert {
    condition     = length(output.sites.site0.served) == 0
    error_message = "a name was made with no domain declared"
  }
}

run "a_name_at_an_address_the_plan_was_not_given_is_refused" {
  command = plan

  variables {
    domain = "example.com"
    served = { porch = "the-yard" }
  }

  expect_failures = [var.served]
}

# A worker is where its pool says, at the size its pool says, and keeps the
# address its octet gives it whichever pools are beside it.
run "a_worker_is_placed_and_sized_by_its_pool" {
  command = plan

  assert {
    condition     = output.sites.site0.workers["200"].hypervisor == "node0" && output.sites.site0.workers["201"].hypervisor == "node1"
    error_message = "a worker is not on the hypervisor its pool names"
  }
  assert {
    condition     = output.sites.site0.workers["200"].memory_mib == 8192 && output.sites.site0.workers["201"].memory_mib == 16384 && output.sites.site0.workers["201"].cores == 8
    error_message = "a worker is not the size its pool declares"
  }
  assert {
    condition     = output.sites.site0.workers["201"].pool == "large" && output.sites.site0.workers["201"].name == "north-street-office-wk-201"
    error_message = "a worker does not carry its pool, or its name moved"
  }
  assert {
    condition     = length(output.sites.site1.workers) == 0
    error_message = "a site with no pools has workers"
  }
}

# A site that still says worker_count gets the workers it had before pools:
# the same addresses, ids and names, dealt round its hypervisors, at the size
# workers were. Its pinned release reads only worker_count, so until every
# site's config says worker_pools this is what keeps its workers where they
# are.
run "a_site_that_still_says_worker_count_keeps_its_workers" {
  command = plan

  variables {
    sites = {
      site0 = {
        name                = "North Street Office"
        octet               = 10
        control_plane_count = 1
        worker_count        = 2
        hypervisor = { nodes = {
          node0 = { hostname = "hv-a", ip = "192.0.2.10" }
          node1 = { hostname = "hv-b", ip = "192.0.2.11" }
        } }
      }
    }
  }

  assert {
    condition     = output.sites.site0.workers["200"].hypervisor == "node0" && output.sites.site0.workers["201"].hypervisor == "node1"
    error_message = "the workers are no longer dealt round the hypervisors as they were"
  }
  assert {
    condition     = output.sites.site0.workers["201"].vm_id == 10201 && output.sites.site0.workers["201"].name == "north-street-office-wk-201"
    error_message = "a worker counted the old way moved"
  }
  assert {
    condition     = output.sites.site0.workers["200"].cores == 6 && output.sites.site0.workers["200"].memory_mib == 8192
    error_message = "a worker counted the old way is not the size workers were"
  }
}
