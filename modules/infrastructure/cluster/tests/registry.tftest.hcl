# The HCL half of the config-contract corpus.
#
# Every run block below has a twin: a case of the same name in
# tests/fixtures/manifest.json, which drives the Go half of the same corpus
# through config.ResolveSiteNetwork. Both implementations gate a real
# deployment, so both have to reach the same verdict on the same input -
# scripts/contractor/internal/config/contract_test.go is what proves they do, and
# it fails if a case exists on one side and not the other.
#
# Adding a case: write the fixture, add it to manifest.json, add a run block
# here with the identical name.

variables {
  site        = "site0"
  config_path = "./tests/fixtures/valid.json"
}

run "valid_config_plans_cleanly" {
  command = plan

  # terraform_data.invariants needs no provider - it's the built-in
  # terraform.io/builtin/terraform resource. Targeting just it means this
  # test only ever evaluates registry.tf's own locals/preconditions, never
  # compute.tf's real proxmox/talos/kubernetes/tailscale/cloudflare
  # resources, which would need real providers (or extensive mocking) to
  # plan at all.
  plan_options {
    target = [terraform_data.invariants]
  }
}

# The odd one out: this is a variable validation, not a resource
# precondition, so expect_failures names var.site rather than the resource.
# See variables.tf for why it had to move there to fire at all.
run "unknown_site_fails_its_precondition" {
  command = plan

  variables {
    site = "not-a-site"
  }

  plan_options {
    target = [terraform_data.invariants]
  }

  expect_failures = [var.site]
}

run "vendor_mismatch_fails_the_vault_attestation_precondition" {
  command = plan

  variables {
    config_path = "./tests/fixtures/vendor-mismatch.json"
  }

  plan_options {
    target = [terraform_data.invariants]
  }

  expect_failures = [terraform_data.invariants]
}

# Config and vault agree with each other, on a vendor this root does not
# implement. A check that only compared those two would pass this.
run "unimplemented_vendor_fails_even_when_config_and_vault_agree" {
  command = plan

  variables {
    config_path = "./tests/fixtures/unimplemented-vendor.json"
  }

  plan_options {
    target = [terraform_data.invariants]
  }

  expect_failures = [terraform_data.invariants]
}

run "tunnel_vendor_mismatch_fails_its_precondition" {
  command = plan

  variables {
    config_path = "./tests/fixtures/tunnel-vendor-mismatch.json"
  }

  plan_options {
    target = [terraform_data.invariants]
  }

  expect_failures = [terraform_data.invariants]
}

run "certificates_vendor_mismatch_fails_its_precondition" {
  command = plan

  variables {
    config_path = "./tests/fixtures/certificates-vendor-mismatch.json"
  }

  plan_options {
    target = [terraform_data.invariants]
  }

  expect_failures = [terraform_data.invariants]
}

run "missing_vault_provider_fails_its_precondition" {
  command = plan

  variables {
    config_path = "./tests/fixtures/missing-vault-provider.json"
  }

  plan_options {
    target = [terraform_data.invariants]
  }

  expect_failures = [terraform_data.invariants]
}

run "octet_out_of_range_fails_its_precondition" {
  command = plan

  variables {
    config_path = "./tests/fixtures/octet-out-of-range.json"
  }

  plan_options {
    target = [terraform_data.invariants]
  }

  expect_failures = [terraform_data.invariants]
}

run "duplicate_octet_fails_its_precondition" {
  command = plan

  variables {
    config_path = "./tests/fixtures/duplicate-octet.json"
  }

  plan_options {
    target = [terraform_data.invariants]
  }

  expect_failures = [terraform_data.invariants]
}

run "no_hypervisor_nodes_fails_its_precondition" {
  command = plan

  variables {
    config_path = "./tests/fixtures/no-hypervisor-nodes.json"
  }

  plan_options {
    target = [terraform_data.invariants]
  }

  expect_failures = [terraform_data.invariants]
}

run "a_hypervisor_without_datastores_fails_its_precondition" {
  command = plan

  variables {
    config_path = "./tests/fixtures/undeclared-datastores.json"
  }

  plan_options {
    target = [terraform_data.invariants]
  }

  expect_failures = [terraform_data.invariants]
}

run "control_plane_count_below_one_fails_its_precondition" {
  command = plan

  variables {
    config_path = "./tests/fixtures/control-plane-count-zero.json"
  }

  plan_options {
    target = [terraform_data.invariants]
  }

  expect_failures = [terraform_data.invariants]
}

run "aws_shaped_access_key_fails_on_a_cloudflare_site" {
  command = plan

  variables {
    config_path = "./tests/fixtures/aws-shaped-key.json"
  }

  plan_options {
    target = [terraform_data.invariants]
  }

  expect_failures = [terraform_data.invariants]
}

run "negative_worker_count_fails_its_precondition" {
  command = plan

  variables {
    config_path = "./tests/fixtures/negative-worker-count.json"
  }

  plan_options {
    target = [terraform_data.invariants]
  }

  expect_failures = [terraform_data.invariants]
}

run "a_site_that_still_says_worker_count_plans_cleanly" {
  command = plan

  variables {
    config_path = "./tests/fixtures/valid-worker-count.json"
  }

  plan_options {
    target = [terraform_data.invariants]
  }
}

run "a_site_that_says_its_workers_twice_fails_its_precondition" {
  command = plan

  variables {
    config_path = "./tests/fixtures/worker-count-and-pools.json"
  }

  plan_options {
    target = [terraform_data.invariants]
  }

  expect_failures = [terraform_data.invariants]
}

run "a_worker_pool_with_a_negative_count_fails_its_precondition" {
  command = plan

  variables {
    config_path = "./tests/fixtures/worker-pool-negative-count.json"
  }

  plan_options {
    target = [terraform_data.invariants]
  }

  expect_failures = [terraform_data.invariants]
}

run "a_worker_pool_outside_its_band_fails_its_precondition" {
  command = plan

  variables {
    config_path = "./tests/fixtures/worker-pool-outside-band.json"
  }

  plan_options {
    target = [terraform_data.invariants]
  }

  expect_failures = [terraform_data.invariants]
}

run "worker_pools_that_meet_fail_their_precondition" {
  command = plan

  variables {
    config_path = "./tests/fixtures/worker-pools-that-meet.json"
  }

  plan_options {
    target = [terraform_data.invariants]
  }

  expect_failures = [terraform_data.invariants]
}

run "a_worker_pool_on_an_unknown_hypervisor_fails_its_precondition" {
  command = plan

  variables {
    config_path = "./tests/fixtures/worker-pool-unknown-hypervisor.json"
  }

  plan_options {
    target = [terraform_data.invariants]
  }

  expect_failures = [terraform_data.invariants]
}

run "a_worker_pool_in_part_of_a_gibibyte_fails_its_precondition" {
  command = plan

  variables {
    config_path = "./tests/fixtures/worker-pool-part-of-a-gibibyte.json"
  }

  plan_options {
    target = [terraform_data.invariants]
  }

  expect_failures = [terraform_data.invariants]
}

run "negative_zone_node_count_fails_its_precondition" {
  command = plan

  variables {
    config_path = "./tests/fixtures/negative-zone-node-count.json"
  }

  plan_options {
    target = [terraform_data.invariants]
  }

  expect_failures = [terraform_data.invariants]
}

# A site with an untrusted zone is a valid site. What its machine is given
# to keep it for the zone is held by tests/go/repo, which can evaluate it; a
# plan narrowed to the invariants leaves it unknown.
run "a_zones_machine_is_kept_for_its_zone_and_can_be_sent_to" {
  command = plan

  variables {
    config_path = "./tests/fixtures/a-zone.json"
  }

  plan_options {
    target = [terraform_data.invariants]
  }
}
