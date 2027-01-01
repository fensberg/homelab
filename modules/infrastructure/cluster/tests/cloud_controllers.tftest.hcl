# Every machine waits for a cloud controller, and the controller verifies the
# hypervisor it reads (#1073).
#
# A kubelet with an external cloud provider is what makes a Node wait for the
# machines' controller; one without it is never initialised, and its labels
# for the storage driver are never set. A kubelet that signs its own serving
# certificate leaves the API server, which now checks kubelets, unable to
# reach it. And the controller holds a token for the hypervisor, so it must
# know which hypervisor it is talking to and never be told to skip checking.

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
  config_path = "./tests/fixtures/a-zone.json"
}

run "every_machine_waits_for_a_cloud_controller_and_asks_for_a_signed_certificate" {
  command = plan

  assert {
    condition     = length(local.machine_patches) > 0 && length(local.dmz) > 0
    error_message = "the fixture plans no machine, or no untrusted one, so this asserts nothing"
  }

  assert {
    condition = alltrue([
      for k, patches in local.machine_patches : anytrue([
        for p in patches : try(yamldecode(p).cluster.externalCloudProvider.enabled, false)
      ])
    ])
    error_message = "a machine's kubelet starts without an external cloud provider, so no cloud controller initialises its Node and the storage driver never learns where it is"
  }

  assert {
    condition = alltrue([
      for k, patches in local.machine_patches : anytrue([
        for p in patches : try(yamldecode(p).kind, "") == "KubeletConfig" && try(yamldecode(p).config.serverTLSBootstrap, false)
      ])
    ])
    error_message = "a machine's kubelet signs its own serving certificate, which the API server, checking kubelets, refuses"
  }

  # Where a machine is comes from the hypervisor now, and only from there.
  assert {
    condition = alltrue(flatten([
      for k, patches in local.machine_patches : [
        for p in patches : [
          for l in keys(try(yamldecode(p).kind, "") == "KubeNodeConfig" ? try(yamldecode(p).labels, {}) : {}) : !startswith(l, "topology.kubernetes.io/")
        ]
      ]
    ]))
    error_message = "a machine still labels its own region or zone, which the machines' cloud controller sets from the hypervisor"
  }
}

run "the_api_server_checks_kubelets_and_the_approver_can_read_talos" {
  command = plan

  assert {
    condition = alltrue([
      for cp in data.talos_machine_configuration.controlplane : anytrue([
        for p in cp.config_patches :
        try(yamldecode(p).kind, "") == "KubeAPIServerConfig" &&
        try(yamldecode(p).extraArgs["kubelet-certificate-authority"], "") == "/system/secrets/kubernetes/kube-apiserver/ca.crt"
      ])
    ])
    error_message = "a control plane's API server does not check a kubelet's certificate against the cluster's authority"
  }

  assert {
    condition = alltrue([
      for cp in data.talos_machine_configuration.controlplane : anytrue([
        for p in cp.config_patches :
        try(yamldecode(p).kind, "") == "KubeTalosAPIAccessConfig" &&
        try(yamldecode(p).allowedRoles, []) == ["os:reader", "os:admin"] &&
        try(yamldecode(p).allowedKubernetesNamespaces, []) == ["kube-system", "tuppr"]
      ])
    ])
    error_message = "a control plane does not give a key to its API to the kubelet certificate approver and to Tuppr, or gives one in another namespace; who gets which is the rule undeclared-talos-keys"
  }
}

run "the_machines_controller_verifies_the_hypervisor_and_names_the_site" {
  command = plan

  assert {
    condition = alltrue([
      for c in yamldecode(local.cloud_controller_config).clusters :
      c.insecure == false && c.region == var.site && startswith(c.url, "https://") && c.token_id == "fixture-cloud-controller@pve!fixture"
    ])
    error_message = "the machines' controller is told to skip verifying the hypervisor, names a region other than the site, which the storage driver reads, or is not given the site's own token"
  }
}

# The shape v0.16 of the controller parses, which a plan does not check and a
# controller that cannot parse it reports only by crashing: `network` was a
# string once, and every node kept its uninitialized taint, so nothing without
# a toleration for it - Flux - was ever scheduled (#1111).
run "the_machines_controller_reads_its_configuration_and_trusts_the_mounted_authority" {
  command = plan

  assert {
    condition = (
      can(yamldecode(local.cloud_controller_config).features.network.mode) &&
      contains(["default", "qemu", "auto"], yamldecode(local.cloud_controller_config).features.network.mode)
    )
    error_message = "the machines' controller is given a network setting it cannot parse: it is an object with a mode of default, qemu or auto"
  }

  assert {
    condition = alltrue([
      for c in yamldecode(local.cloud_controller_config).clusters :
      can(c.ca_file) && strcontains(file("${path.module}/cloud-controllers/machines.yaml"), "mountPath: ${c.ca_file}")
    ])
    error_message = "the machines' controller is told to trust an authority at a path its manifest does not mount"
  }
}
