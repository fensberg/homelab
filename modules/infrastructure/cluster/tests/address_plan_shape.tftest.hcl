# Checks on what the module makes of a config, not on the config: whether
# machines are keyed and named by their host octet, and whether control
# planes and workers share one. No config can break these while the address
# plan is right, so each case hands the cluster an address plan with one
# thing wrong (override_module) and expects that check, and no other, to
# refuse. They are not in the config corpus (tests/fixtures/manifest.json)
# because the contractor's Go makes no address plan of its own to hold to
# them.

variables {
  site        = "site0"
  config_path = "./tests/fixtures/valid.json"
}

# A control plane keyed by anything but its host octet: its identity would be its position, and removing one would replace the others.
run "a_control_plane_keyed_by_its_position_is_refused" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  override_module {
    target = module.address_plan
    outputs = {
      unresolved_aliases = []
      sites = {
        site0 = {
          slug               = "north-street-office"
          site_cidr          = "10.10.0.0/16"
          node_cidr          = "10.10.10.0/24"
          node_gateway       = "10.10.10.1"
          pod_cidr           = "10.244.0.0/16"
          service_cidr       = "10.96.0.0/22"
          vnet               = "vnet10"
          template_vm_id     = 10099
          dmz_template_vm_id = 10399
          dmz_zones          = {}
          dmz                = {}
          control_planes     = { "100" = { host_octet = 101, ip = "10.10.10.100", name = "north-street-office-cp-100", vm_id = 10100, hypervisor = "node0" } }
          workers            = { "200" = { pool = "workers", host_octet = 200, ip = "10.10.10.200", name = "north-street-office-wk-200", vm_id = 10200, hypervisor = "node0", cores = 6, memory_mib = 8192 } }
        }
      }
    }
  }

  expect_failures = [terraform_data.control_planes_keyed_by_host_octet]
}

# A control plane whose name ends in a number other than its address and VM id: one number read three ways is the point.
run "a_control_plane_whose_name_ends_in_another_number_is_refused" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  override_module {
    target = module.address_plan
    outputs = {
      unresolved_aliases = []
      sites = {
        site0 = {
          slug               = "north-street-office"
          site_cidr          = "10.10.0.0/16"
          node_cidr          = "10.10.10.0/24"
          node_gateway       = "10.10.10.1"
          pod_cidr           = "10.244.0.0/16"
          service_cidr       = "10.96.0.0/22"
          vnet               = "vnet10"
          template_vm_id     = 10099
          dmz_template_vm_id = 10399
          dmz_zones          = {}
          dmz                = {}
          control_planes     = { "100" = { host_octet = 100, ip = "10.10.10.100", name = "north-street-office-cp-101", vm_id = 10100, hypervisor = "node0" } }
          workers            = { "200" = { pool = "workers", host_octet = 200, ip = "10.10.10.200", name = "north-street-office-wk-200", vm_id = 10200, hypervisor = "node0", cores = 6, memory_mib = 8192 } }
        }
      }
    }
  }

  expect_failures = [terraform_data.control_plane_names_end_in_their_octet]
}

# The same for a worker.
run "a_worker_whose_name_ends_in_another_number_is_refused" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  override_module {
    target = module.address_plan
    outputs = {
      unresolved_aliases = []
      sites = {
        site0 = {
          slug               = "north-street-office"
          site_cidr          = "10.10.0.0/16"
          node_cidr          = "10.10.10.0/24"
          node_gateway       = "10.10.10.1"
          pod_cidr           = "10.244.0.0/16"
          service_cidr       = "10.96.0.0/22"
          vnet               = "vnet10"
          template_vm_id     = 10099
          dmz_template_vm_id = 10399
          dmz_zones          = {}
          dmz                = {}
          control_planes     = { "100" = { host_octet = 100, ip = "10.10.10.100", name = "north-street-office-cp-100", vm_id = 10100, hypervisor = "node0" } }
          workers            = { "200" = { pool = "workers", host_octet = 200, ip = "10.10.10.200", name = "north-street-office-wk-201", vm_id = 10200, hypervisor = "node0", cores = 6, memory_mib = 8192 } }
        }
      }
    }
  }

  expect_failures = [terraform_data.worker_names_end_in_their_octet]
}

# A control plane and a worker on one octet: talos.tf merges the two maps, and the merge would drop one machine silently.
run "a_control_plane_and_a_worker_on_one_octet_are_refused" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  override_module {
    target = module.address_plan
    outputs = {
      unresolved_aliases = []
      sites = {
        site0 = {
          slug               = "north-street-office"
          site_cidr          = "10.10.0.0/16"
          node_cidr          = "10.10.10.0/24"
          node_gateway       = "10.10.10.1"
          pod_cidr           = "10.244.0.0/16"
          service_cidr       = "10.96.0.0/22"
          vnet               = "vnet10"
          template_vm_id     = 10099
          dmz_template_vm_id = 10399
          dmz_zones          = {}
          dmz                = {}
          control_planes     = { "200" = { host_octet = 200, ip = "10.10.10.200", name = "north-street-office-cp-200", vm_id = 10200, hypervisor = "node0" } }
          workers            = { "200" = { pool = "workers", host_octet = 200, ip = "10.10.10.200", name = "north-street-office-wk-200", vm_id = 10200, hypervisor = "node0", cores = 6, memory_mib = 8192 } }
        }
      }
    }
  }

  expect_failures = [terraform_data.control_planes_and_workers_share_no_octet]
}
