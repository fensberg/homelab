# A machine's configuration names the installer of the image it was built from.
#
# Left out, Talos's generator names the one for bare metal with no extensions.
# A tool that upgrades a machine from its configuration then brings it back as
# another kind of machine, and a worker was lost to that (#1508).

mock_provider "proxmox" {
  mock_resource "proxmox_download_file" {
    defaults = { id = "images:import/talos.qcow2" }
  }
}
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
  config_path = "./tests/fixtures/a-zone.json"
}

run "every_machine_names_the_installer_it_was_built_with" {
  command = plan

  assert {
    condition     = length(local.control_plane) > 0 && length(local.workers) > 0 && length(local.dmz) > 0
    error_message = "the fixture plans no machine of some kind, so that kind is not looked at"
  }

  assert {
    condition = alltrue([
      for k, patches in local.machine_patches : anytrue([
        for p in patches :
        try(yamldecode(p).kind, "") == "UnattendedInstallConfig" &&
        try(yamldecode(p).installer.image, "") == (contains(keys(local.dmz), k) ? module.machine_image.dmz_installer_image : module.machine_image.installer_image)
      ])
    ])
    error_message = "a machine's configuration does not name the installer of its own image, so an upgrade may bring it back as another kind of machine"
  }

  # Merging drops the disk the generator names, and Talos refuses the document
  # without one.
  assert {
    condition = alltrue([
      for k, patches in local.machine_patches : anytrue([
        for p in patches :
        try(yamldecode(p).kind, "") == "UnattendedInstallConfig" &&
        try(yamldecode(p).provisioning.diskSelector.match, "") == "system_disk"
      ])
    ])
    error_message = "a machine's configuration names an installer and not the disk it is for"
  }
}
