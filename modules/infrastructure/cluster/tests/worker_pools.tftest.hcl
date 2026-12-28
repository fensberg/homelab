# A worker is built at its pool's size, and a pool's new size changes no
# running worker: it is left at its size and named as behind its pool until
# it is replaced.

mock_provider "proxmox" {
  # The provider checks a file id's shape, so a mock's invented one fails.
  mock_resource "proxmox_download_file" {
    defaults = { id = "images:import/talos.qcow2" }
  }
}

# The hypervisor picks a template's number, and a mock's is none it could.
override_resource {
  target = proxmox_virtual_environment_vm.talos_template
  values = { vm_id = 100 }
}
override_resource {
  target = proxmox_virtual_environment_vm.dmz_template
  values = { vm_id = 101 }
}

mock_provider "talos" {}
mock_provider "tailscale" {}

variables {
  config_path = "./tests/fixtures/valid.json"
}

run "a_worker_is_built_at_its_pools_size" {
  command = apply

  plan_options {
    target = [proxmox_virtual_environment_vm.talos_worker]
  }

  assert {
    condition     = proxmox_virtual_environment_vm.talos_worker["200"].memory[0].dedicated == 8192 && proxmox_virtual_environment_vm.talos_worker["200"].cpu[0].cores == 6
    error_message = "a worker is not built at the size its pool declares"
  }
}

# The pool is given a new size. The running worker keeps the one it was built
# with, and is named as behind its pool.
run "a_pools_new_size_changes_no_running_worker" {
  command = plan

  variables {
    config_path = "./tests/worker-pools/resized.json"
  }

  plan_options {
    target = [proxmox_virtual_environment_vm.talos_worker]
  }

  assert {
    condition     = proxmox_virtual_environment_vm.talos_worker["200"].memory[0].dedicated == 8192
    error_message = "a pool's new size reached a running worker, which restarts it where it stands"
  }
  assert {
    condition     = output.workers_behind_their_pool == tolist(["200"])
    error_message = "a worker still at its old size is not named as behind its pool"
  }
}

# The same for a pool given more cores: a worker behind on its processors is
# behind as surely as one behind on its memory.
run "a_pools_new_core_count_changes_no_running_worker" {
  command = plan

  variables {
    config_path = "./tests/worker-pools/more-cores.json"
  }

  plan_options {
    target = [proxmox_virtual_environment_vm.talos_worker]
  }

  assert {
    condition     = proxmox_virtual_environment_vm.talos_worker["200"].cpu[0].cores == 6
    error_message = "a pool's new core count reached a running worker, which restarts it where it stands"
  }
  assert {
    condition     = output.workers_behind_their_pool == tolist(["200"])
    error_message = "a worker still at its old core count is not named as behind its pool"
  }
}
