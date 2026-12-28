# Talos creates Flux once, at a build: every control plane's configuration
# carries Flux's install and the site's own sync as inline manifests, which
# Talos applies after bootstrap and never touches again (#963). Nothing else
# installs Flux on a site built from nothing, so a control plane without them,
# or carrying another site's sync, builds a cluster with no Flux, or one
# reconciling the wrong site's directory.

mock_provider "proxmox" {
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

run "every_control_plane_creates_flux_and_the_sites_own_sync" {
  command = plan

  assert {
    condition     = length(data.talos_machine_configuration.controlplane) > 0
    error_message = "the fixture plans no control plane, so this asserts nothing"
  }

  # Each control plane's inline manifests, by name, from the patches it is
  # given.
  assert {
    condition = alltrue([
      for cp in data.talos_machine_configuration.controlplane : join(",", sort(flatten([
        for p in cp.config_patches : try(yamldecode(p).kind, "") == "KubeInlineManifestConfig" ? [yamldecode(p).name] : []
      ]))) == "flux-components,flux-sync"
    ])
    error_message = "a control plane does not carry exactly Flux's install and the site's sync as inline manifests, so a site built from nothing starts without Flux"
  }

  assert {
    condition = alltrue([
      for cp in data.talos_machine_configuration.controlplane : alltrue(flatten([
        for p in cp.config_patches : [
          for m in(try(yamldecode(p).kind, "") == "KubeInlineManifestConfig" ? [yamldecode(p)] : []) :
          strcontains(m.manifest, "kind: Kustomization") && strcontains(m.manifest, "path: ./clusters/${var.site}\n")
          if m.name == "flux-sync"
        ]
      ]))
    ])
    error_message = "the sync a control plane creates does not point Flux at this site's own directory, so the site reconciles another site's work"
  }

  assert {
    condition = alltrue([
      for cp in data.talos_machine_configuration.controlplane : alltrue(flatten([
        for p in cp.config_patches : [
          for m in(try(yamldecode(p).kind, "") == "KubeInlineManifestConfig" ? [yamldecode(p)] : []) :
          strcontains(m.manifest, "name: kustomize-controller") && strcontains(m.manifest, "kind: CustomResourceDefinition")
          if m.name == "flux-components"
        ]
      ]))
    ])
    error_message = "what a control plane creates as Flux's install has no kustomize-controller or no definitions, so Flux does not start"
  }
}
