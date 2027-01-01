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

# Every run targets terraform_data.every_check, which plans every check on
# the config and none of the machines. So a run that expects one check to
# refuse fails if that check passes or if any other refuses too.

# Every check is asked, and the ones on a machine's configuration need these.
mock_provider "talos" {}
mock_provider "tailscale" {}

variables {
  site        = "site0"
  config_path = "./tests/fixtures/valid.json"
}

run "valid_config_plans_cleanly" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

}

# The odd one out: this is a variable validation, not a resource
# precondition, so expect_failures names var.site rather than the resource.
# See variables.tf for why it had to move there to fire at all.
run "unknown_site_fails_its_precondition" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    site = "not-a-site"
  }


  expect_failures = [var.site]
}

run "vendor_mismatch_fails_the_vault_attestation_precondition" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    config_path = "./tests/fixtures/vendor-mismatch.json"
  }


  expect_failures = [terraform_data.vault_attests_the_vendor]
}

# Config and vault agree with each other, on a vendor this root does not
# implement. A check that only compared those two would pass this.
run "unimplemented_vendor_fails_even_when_config_and_vault_agree" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    config_path = "./tests/fixtures/unimplemented-vendor.json"
  }


  # The config and the vault agree with each other and not with the code, so
  # both say a vendor this root does not implement: two checks, both named.
  expect_failures = [terraform_data.vendors_implemented, terraform_data.vault_attests_the_vendor]
}

run "tunnel_vendor_mismatch_fails_its_precondition" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    config_path = "./tests/fixtures/tunnel-vendor-mismatch.json"
  }


  expect_failures = [terraform_data.tunnel_vendor_matches]
}

run "certificates_vendor_mismatch_fails_its_precondition" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    config_path = "./tests/fixtures/certificates-vendor-mismatch.json"
  }


  expect_failures = [terraform_data.certificates_vendor_matches]
}

run "missing_vault_provider_fails_its_precondition" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    config_path = "./tests/fixtures/missing-vault-provider.json"
  }


  expect_failures = [terraform_data.vault_attests_the_vendor]
}

run "octet_out_of_range_fails_its_precondition" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    config_path = "./tests/fixtures/octet-out-of-range.json"
  }


  expect_failures = [terraform_data.octet_in_range]
}

run "duplicate_octet_fails_its_precondition" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    config_path = "./tests/fixtures/duplicate-octet.json"
  }


  expect_failures = [terraform_data.sites_share_no_octet]
}

run "no_hypervisor_nodes_fails_its_precondition" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    config_path = "./tests/fixtures/no-hypervisor-nodes.json"
  }


  # With no hypervisor, the alias the fixture gives the hypervisor's console
  # points at nothing either: two checks, both named.
  expect_failures = [terraform_data.site_has_a_hypervisor, terraform_data.aliases_resolve]
}

run "a_hypervisor_without_datastores_fails_its_precondition" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    config_path = "./tests/fixtures/undeclared-datastores.json"
  }


  expect_failures = [terraform_data.hypervisors_name_their_datastores]
}

run "control_plane_count_below_one_fails_its_precondition" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    config_path = "./tests/fixtures/control-plane-count-zero.json"
  }


  expect_failures = [terraform_data.at_least_one_control_plane]
}

run "aws_shaped_access_key_fails_on_a_cloudflare_site" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    config_path = "./tests/fixtures/aws-shaped-key.json"
  }


  expect_failures = [terraform_data.object_storage_keys_not_aws]
}

run "a_worker_pool_with_a_negative_count_fails_its_precondition" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    config_path = "./tests/fixtures/worker-pool-negative-count.json"
  }


  expect_failures = [terraform_data.worker_pool_counts_whole]
}

run "a_worker_pool_outside_its_band_fails_its_precondition" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    config_path = "./tests/fixtures/worker-pool-outside-band.json"
  }


  expect_failures = [terraform_data.worker_pools_inside_their_band]
}

run "worker_pools_that_meet_fail_their_precondition" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    config_path = "./tests/fixtures/worker-pools-that-meet.json"
  }


  expect_failures = [terraform_data.worker_pools_share_no_address]
}

run "a_worker_pool_on_an_unknown_hypervisor_fails_its_precondition" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    config_path = "./tests/fixtures/worker-pool-unknown-hypervisor.json"
  }


  expect_failures = [terraform_data.worker_pools_on_a_known_hypervisor]
}

run "a_worker_pool_in_part_of_a_gibibyte_fails_its_precondition" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    config_path = "./tests/fixtures/worker-pool-part-of-a-gibibyte.json"
  }


  expect_failures = [terraform_data.worker_pool_sizes_whole]
}

run "negative_zone_node_count_fails_its_precondition" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    config_path = "./tests/fixtures/negative-zone-node-count.json"
  }


  expect_failures = [terraform_data.untrusted_zone_node_counts_not_negative]
}

# A site with an untrusted zone is a valid site. What its machine is given
# to keep it for the zone is held by tests/go/repo, which can evaluate it.
run "a_zones_machine_is_kept_for_its_zone_and_can_be_sent_to" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    config_path = "./tests/fixtures/a-zone.json"
  }

}

run "buckets_that_share_an_access_key_fail_their_precondition" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    config_path = "./tests/fixtures/buckets-share-an-access-key.json"
  }

  expect_failures = [terraform_data.buckets_share_no_access_key]
}

run "sites_that_share_a_slug_fail_their_precondition" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    config_path = "./tests/fixtures/sites-share-a-slug.json"
  }

  expect_failures = [terraform_data.sites_share_no_slug]
}

run "too_many_untrusted_zones_fail_their_precondition" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    config_path = "./tests/fixtures/too-many-untrusted-zones.json"
  }

  expect_failures = [terraform_data.untrusted_zones_within_ceiling]
}

run "a_worker_pool_without_a_core_fails_its_precondition" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    config_path = "./tests/fixtures/worker-pool-without-a-core.json"
  }

  expect_failures = [terraform_data.worker_pool_sizes_whole]
}

run "a_site_name_not_stored_as_its_names_fails_its_precondition" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    config_path = "./tests/fixtures/site-name-not-canonical.json"
  }

  expect_failures = [terraform_data.vault_names_are_stored_as_the_names_carry_them]
}

run "an_organization_name_not_stored_as_its_names_fails_its_precondition" {
  command = plan

  plan_options {
    target = [terraform_data.every_check]
  }

  variables {
    config_path = "./tests/fixtures/organization-name-not-canonical.json"
  }

  expect_failures = [terraform_data.vault_names_are_stored_as_the_names_carry_them]
}
