# A converge moves no machine to another version.
#
# Which Kubernetes a machine runs is a line of its configuration, and Talos acts
# on it at once. Written from the release, a new version reached every machine
# in one converge, beside the one thing that upgrades a site (#1520).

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

run "a_site_that_runs_nothing_is_built_at_the_release" {
  command = plan

  assert {
    condition = alltrue([
      for m in concat(values(data.talos_machine_configuration.controlplane), values(data.talos_machine_configuration.worker), values(data.talos_machine_configuration.dmz)) :
      m.kubernetes_version == local.kubernetes_version && m.talos_version == local.talos_version
    ])
    error_message = "a new site is not built at the versions its release says"
  }
}

# A configuration is generated, and held, once the secrets in it are known.
# A site that stands has them, so those are made here, and nothing else is.
run "a_site_stands" {
  command = apply

  plan_options {
    target = [talos_machine_secrets.this, tailscale_tailnet_key.nodes]
  }
}

run "a_site_that_runs_keeps_its_versions" {
  command = plan

  override_data {
    target = data.talos_machine_configuration.controlplane
    values = { machine_configuration = <<-EOT
      version: v1alpha1
      ---
      apiVersion: v1alpha1
      kind: KubeletConfig
      image: kubelet:old
      ---
      apiVersion: v1alpha1
      kind: KubeAPIServerConfig
      image: apiserver:moved-already
    EOT
    }
  }

  variables {
    running = {
      talos      = "v0.1.2"
      kubernetes = "0.3.4"
      images = {
        "100" = { KubeletConfig = "kubelet:old", KubeAPIServerConfig = "apiserver:moved-already" }
      }
    }
  }

  assert {
    condition = alltrue([
      for m in concat(values(data.talos_machine_configuration.controlplane), values(data.talos_machine_configuration.worker), values(data.talos_machine_configuration.dmz)) :
      m.kubernetes_version == "0.3.4" && m.talos_version == "v0.1.2"
    ])
    error_message = "a converge writes another version than the site runs into a machine's configuration, which moves it there"
  }

  # The last document of a kind is the one that counts.
  assert {
    condition = [
      for p in data.talos_machine_configuration.controlplane["100"].config_patches :
      yamldecode(p).image if can(yamldecode(p).image)
    ] == ["apiserver:moved-already", "kubelet:old"]
    error_message = "a machine halfway through an upgrade is put back or moved on by a converge"
  }
}

run "half_an_answer_is_refused" {
  command = plan

  variables {
    running = {
      talos      = "v0.1.2"
      kubernetes = "0.3.4"
      images     = {}
    }
  }

  expect_failures = [var.running]
}

# One of the two documents names what the machine runs and the other does not.
run "a_configuration_that_would_move_a_machine_is_refused" {
  command = plan

  override_data {
    target = data.talos_machine_configuration.controlplane
    values = { machine_configuration = <<-EOT
      version: v1alpha1
      ---
      apiVersion: v1alpha1
      kind: KubeletConfig
      image: kubelet:old
      ---
      apiVersion: v1alpha1
      kind: KubeAPIServerConfig
      image: apiserver:new
    EOT
    }
  }

  variables {
    running = {
      talos      = "v0.1.2"
      kubernetes = "0.3.4"
      images     = { "100" = { KubeletConfig = "kubelet:old", KubeAPIServerConfig = "apiserver:moved-already" } }
    }
  }

  expect_failures = [data.talos_machine_configuration.controlplane]
}

run "a_worker_is_held_too" {
  command = plan

  variables {
    running = {
      talos      = "v0.1.2"
      kubernetes = "0.3.4"
      images     = { "200" = { KubeletConfig = "kubelet:old" } }
    }
  }

  expect_failures = [data.talos_machine_configuration.worker]
}

run "a_zones_machine_is_held_too" {
  command = plan

  variables {
    running = {
      talos      = "v0.1.2"
      kubernetes = "0.3.4"
      images     = { "example-100" = { KubeletConfig = "kubelet:old" } }
    }
  }

  expect_failures = [data.talos_machine_configuration.dmz]
}
