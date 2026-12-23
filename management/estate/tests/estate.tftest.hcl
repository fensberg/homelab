# The estate root, planned against a mocked Cloudflare: no account is reached
# and no credential is needed, so this runs wherever `tofu test` does.

mock_provider "cloudflare" {
  mock_data "cloudflare_account_api_token_permission_groups_list" {
    defaults = {
      result = [{ id = "fixture-r2-bucket-write", name = "Workers R2 Storage Bucket Item Write", category = "Workers R2 Storage", is_selectable = true, scopes = ["com.cloudflare.edge.r2.bucket"] }]
    }
  }
}

# The estate's source control, mocked for the same reason: no organisation
# is asked and no credential is needed.
mock_provider "github" {}

variables {
  config_path = "./tests/fixtures/valid.json"
  sites_path  = "./tests/fixtures/sites.json"
}

run "valid_estate_plans_cleanly" {
  command = plan

  assert {
    condition     = length(cloudflare_zero_trust_access_policy.members.include) == 2
    error_message = "the members list should be split on commas and trimmed into one email each"
  }
}

# Every route a site sends through its tunnel must also be one an enrolled
# device sends to Cloudflare, or the site's route leads nowhere from a device.
# Both come from what the applications declare, through the address plan;
# this proves the estate carries every route of every site, each at the
# site's own address. Against applications written for the test, so that it
# holds whichever the estate has: two of them, with three routes between them,
# and one of the core's, which is carried like any other.
run "the_split_tunnel_carries_every_route" {
  command = plan

  variables {
    config_path       = "./tests/fixtures/two-plots.json"
    applications_path = "../../modules/infrastructure/applications/tests/fixtures/declared"
    core_routes_path  = "../../modules/infrastructure/applications/tests/fixtures/core/one.json"
  }

  assert {
    condition = toset([for t in cloudflare_zero_trust_device_default_profile.estate.include : t.address]) == toset([
      "10.196.40.5/32", "10.196.40.7/32", "10.196.40.8/32", "10.196.40.9/32",
      "10.196.80.5/32", "10.196.80.7/32", "10.196.80.8/32", "10.196.80.9/32",
    ])
    error_message = "the split tunnel does not carry every route the applications and the core declare, at each site's own address"
  }
}

# A plot the sites do not declare would get a tunnel that routes nothing.
run "a_plot_with_no_site_is_refused" {
  command = plan

  variables {
    sites_path = "./tests/fixtures/no-sites.json"
  }

  expect_failures = [terraform_data.every_plot_has_a_site]
}

# What a site is granted, end to end: named <estate>-<site>-<purpose> from the
# vault's names made slugs, with a key per bucket whose secret is the SHA-256
# of the token - which is how R2 reads an API token as an S3 key pair.
run "a_site_is_granted_its_buckets_by_name_and_a_key_for_each" {
  command = apply

  assert {
    condition = alltrue([
      for p in ["database", "state", "staging", "production"] :
      output.grants["site0"].object_storage["${p}_bucket"] == "example-north-street-office-${p}"
    ])
    error_message = "the site's buckets are not named <estate>-<site>-<purpose> from the vault's names as slugs"
  }

  assert {
    condition = alltrue([
      for p in ["database", "state", "staging", "production"] :
      length(output.grants["site0"].object_storage["${p}_secret_access_key"]) == 64
    ])
    error_message = "a bucket's secret access key is not a SHA-256 of its token, which is the only form R2 accepts"
  }

  assert {
    condition = alltrue([
      for p in ["database", "state", "staging", "production"] :
      length(output.grants["site0"].object_storage["${p}_reader_secret_access_key"]) == 64 &&
      output.grants["site0"].object_storage["${p}_reader_access_key_id"] != ""
    ])
    error_message = "a bucket has no read-only key of its own for the safety officer"
  }

  assert {
    condition     = output.grants["site0"].identity.name == "North Street Office" && output.grants["site0"].tunnel.provider == "cloudflare"
    error_message = "the site is not granted its name and its tunnel"
  }
}

# An enrollment policy that admits nobody is refused rather than converged -
# or, worse, read by the vendor as admitting anyone.
run "no_members_fails_the_members_precondition" {
  command = plan

  variables {
    config_path = "./tests/fixtures/no-members.json"
  }

  expect_failures = [cloudflare_zero_trust_access_policy.members]
}

# R2 refuses a name over 63 characters. Refused at plan, before any bucket or
# token exists, rather than part way through an apply.
run "a_bucket_name_too_long_for_r2_fails_before_anything_is_created" {
  command = plan

  variables {
    config_path = "./tests/fixtures/long-site-name.json"
  }

  expect_failures = [terraform_data.bucket_names_fit_r2]
}

run "a_site_name_with_nothing_to_name_a_bucket_by_fails" {
  command = plan

  variables {
    config_path = "./tests/fixtures/unnameable-site.json"
  }

  expect_failures = [terraform_data.bucket_names_fit_r2]
}

# The workstation has a tunnel of its own with one route - itself - and an
# enrolled device sends that address to Cloudflare beside every site's. Its
# token is granted to nobody: the workstation pulls it when it installs.
run "the_workstation_has_a_tunnel_of_its_own_with_one_route" {
  command = plan

  assert {
    condition     = [for m in module.workstation : m.route] == ["192.0.2.50/32"]
    error_message = "the workstation's tunnel does not route the workstation's own address, and only that"
  }

  assert {
    condition     = contains([for t in cloudflare_zero_trust_device_default_profile.estate.include : t.address], "192.0.2.50/32")
    error_message = "an enrolled device does not send the workstation's address to Cloudflare, so the route leads nowhere from a device"
  }

  assert {
    condition     = [for m in module.workstation : m.name] == ["example-workstation"]
    error_message = "the workstation's tunnel is not named for the estate and the workstation"
  }

  assert {
    condition     = !contains(keys(output.grants), "workstation") && output.workstation_route == ["192.0.2.50/32"]
    error_message = "the workstation's tunnel token is granted into a vault, or its route is not said"
  }
}

# An estate that gives the workstation no address has no such tunnel.
run "an_estate_with_no_workstation_has_no_tunnel_for_one" {
  command = plan

  variables {
    config_path = "./tests/fixtures/two-plots.json"
  }

  assert {
    condition     = length(module.workstation) == 0 && output.workstation_route == []
    error_message = "a tunnel was made for a workstation the estate does not have"
  }
}

# What the estate's config holds for the workstation has to be one address.
run "a_workstation_address_that_is_not_one_is_refused" {
  command = plan

  variables {
    config_path = "./tests/fixtures/workstation-not-an-address.json"
  }

  expect_failures = [output.workstation_route]
}

# The watchman is what says a site has gone quiet, and a site is granted what
# it rings with. The watchman is given the SHA-256 of each site's secret and
# never the secret, so nothing read out of its settings can ring for a site.
run "a_site_is_granted_what_it_rings_the_watchman_with" {
  command = apply

  variables {
    config_path = "./tests/fixtures/two-plots.json"
  }

  assert {
    condition = alltrue([
      for k, g in output.grants :
      g.heartbeat.url == "https://watchman.example.workers.dev/${k}" && length(g.heartbeat.secret) == 48
    ])
    error_message = "a site is not granted the watchman's address for it, at the account's own address for Workers, and a secret to ring with"
  }

  assert {
    condition     = length(distinct([for g in output.grants : g.heartbeat.secret])) == length(output.grants)
    error_message = "two sites ring with the same secret, so one could ring for the other after it has stopped"
  }

  assert {
    condition     = jsondecode(module.watchman.given_in_the_clear.SITES) == { for k, g in output.grants : k => sha256(g.heartbeat.secret) }
    error_message = "the watchman is not given exactly the SHA-256 of each site's secret, by the site's key"
  }

  assert {
    condition = alltrue([
      for k, g in output.grants : !strcontains(jsonencode(module.watchman.given_in_the_clear), g.heartbeat.secret)
    ])
    error_message = "the watchman is given a site's secret in the clear, which is what reading its settings would yield"
  }
}

# The operator's bound on the watchman, which is tighter than the plan's: no
# more than 200 writes a day for a site, and no silence said before two rings
# have been missed.
run "the_watchman_rings_no_more_often_than_the_operator_allows" {
  command = plan

  assert {
    condition     = module.watchman.use.writes_a_day / length(local.sites) <= 200
    error_message = "a site costs the watchman more than 200 writes a day, which is the operator's bound"
  }

  assert {
    condition     = module.watchman.timings.quiet_after > 2 * module.watchman.timings.looks_every
    error_message = "a silence is said before two rings have been missed, so one late ring is called a site gone quiet"
  }
}

# Everything the estate runs on the free plan is added up and held to it, and
# what the estate uses today fits.
run "what_the_estate_uses_fits_the_free_plan" {
  command = plan

  assert {
    condition     = output.free_plan_use.timers == 1 && output.free_plan_use.writes_a_day == 154 && output.free_plan_use.requests_a_day == 144
    error_message = "one site's watchman is not counted as one timer, 144 requests and 154 writes a day"
  }
}

# A plan that would go over is refused before anything changes. Planned here
# against a smaller plan than the real one: two sites, and room for one.
run "an_estate_that_would_go_over_the_free_plan_is_refused" {
  command = plan

  variables {
    config_path = "./tests/fixtures/two-plots.json"
    free_plan   = { timers = 5, requests_a_day = 100000, reads_a_day = 100000, writes_a_day = 300 }
  }

  expect_failures = [output.free_plan_use]
}

# The same for the timers, which are counted for the account and not by use.
run "a_timer_too_many_for_the_free_plan_is_refused" {
  command = plan

  variables {
    free_plan = { timers = 0, requests_a_day = 100000, reads_a_day = 100000, writes_a_day = 1000 }
  }

  expect_failures = [output.free_plan_use]
}

# The account's name under workers.dev is the name alone. Written as the
# address it makes, every site would be granted an address that is nowhere.
run "an_accounts_name_written_as_an_address_is_refused" {
  command = plan

  variables {
    config_path = "./tests/fixtures/workers-name-is-an-address.json"
  }

  expect_failures = [terraform_data.the_workers_name_is_a_name]
}

# What a person types is answered for an enrolled device by a rule at the
# vendor: the names reached at one address, and that address, which is the
# site's own. Against names written for the test: two, at two addresses.
run "the_names_a_site_serves_are_answered_with_where_each_is_reached" {
  command = plan

  variables {
    config_path       = "./tests/fixtures/two-plots.json"
    applications_path = "../../modules/infrastructure/applications/tests/fixtures/declared"
    core_routes_path  = "../../modules/infrastructure/applications/tests/fixtures/core/named.json"
  }

  assert {
    condition = jsonencode({ for site, m in module.site : site => { for at, rule in m.served : at => "${rule.traffic} -> ${join(",", rule.rule_settings.override_ips)}" } }) == jsonencode({
      site0 = {
        "front-door" = "dns.fqdn in {\"porch.site0.example.org\"} -> 10.196.40.7"
        "the-yard"   = "dns.fqdn in {\"gate.site0.example.org\"} -> 10.196.40.5"
      }
      site1 = {
        "front-door" = "dns.fqdn in {\"porch.site1.example.org\"} -> 10.196.80.7"
        "the-yard"   = "dns.fqdn in {\"gate.site1.example.org\"} -> 10.196.80.5"
      }
    })
    error_message = "a site's names are not answered with the address each is reached at, in that site's own range"
  }
  assert {
    condition     = alltrue(flatten([for m in module.site : [for rule in m.served : rule.action == "override" && rule.enabled && rule.filters == tolist(["dns"])]]))
    error_message = "a rule for a site's names is not one that answers a question about a name, or is not on"
  }
  # The account holds rules the estate did not make, from 10000 on. A rule
  # of the estate's that came after one of those would never be asked.
  assert {
    condition     = alltrue(flatten([for m in module.site : [for rule in m.served : rule.precedence >= 1000 && rule.precedence < 10000]]))
    error_message = "a rule for a site's names is not ahead of the rules the estate did not make"
  }
  assert {
    condition     = length(distinct(flatten([for m in module.site : [for rule in m.served : rule.precedence]]))) == 4
    error_message = "two rules were given one place in the order"
  }
}

# A site that serves something by name is granted what its certificates are
# got with: one credential, for the estate's domain and nothing else of the
# account.
run "a_site_that_serves_a_name_is_granted_a_credential_for_the_domain" {
  command = plan

  variables {
    applications_path = "../../modules/infrastructure/applications/tests/fixtures/declared"
    core_routes_path  = "../../modules/infrastructure/applications/tests/fixtures/core/named.json"
  }

  assert {
    condition     = length(module.site["site0"].served) == 2 && nonsensitive(output.grants["site0"].certificates.provider) == "cloudflare"
    error_message = "a site that serves a name is not granted what gets it a certificate"
  }
}

# And one that serves nothing by name is granted none and has no rule.
run "a_site_that_serves_no_name_is_granted_no_credential_for_the_domain" {
  command = plan

  variables {
    applications_path = "../../modules/infrastructure/applications/tests/fixtures/declared"
    core_routes_path  = "../../modules/infrastructure/applications/tests/fixtures/core/one.json"
  }

  assert {
    condition     = !contains(keys(nonsensitive(output.grants["site0"])), "certificates") && length(module.site["site0"].served) == 0
    error_message = "a site that serves nothing by name was granted a credential for the domain, or a rule for a name"
  }
}

# What the vendor's list shows for a route is the site by its own name and
# what of it the route is, so nobody reading that list has to know which key
# is which site or what a word in git meant.
run "a_route_is_shown_under_the_sites_own_name" {
  command = plan

  variables {
    applications_path = "../../modules/infrastructure/applications/tests/fixtures/declared"
    core_routes_path  = "../../modules/infrastructure/applications/tests/fixtures/core/named.json"
  }

  assert {
    condition     = contains([for t in cloudflare_zero_trust_device_default_profile.estate.include : t.description], "North Street Office front door") && contains([for t in cloudflare_zero_trust_device_default_profile.estate.include : t.description], "North Street Office the yard")
    error_message = "what a device is sent through the tunnel is not described by the site's own name and what of it that is"
  }
  assert {
    condition     = module.site["site0"].served["the-yard"].name == "North Street Office names at the yard"
    error_message = "the rule for a site's names is not shown under the site's own name"
  }
}

# A private name has an address only while the vendor is set to carry what a
# device sends to one.
run "the_vendor_is_set_to_carry_what_a_device_sends_to_a_private_name" {
  command = plan

  assert {
    condition     = cloudflare_zero_trust_device_settings.estate.gateway_proxy_enabled && cloudflare_zero_trust_device_settings.estate.gateway_udp_proxy_enabled
    error_message = "the vendor is not set to carry an enrolled device's traffic to a private name, so a name would be known and have no address"
  }
  # Every setting of the object is said. One left out is one the next plan
  # takes away, and the vendor refuses the write.
  assert {
    condition     = cloudflare_zero_trust_device_settings.estate.disable_for_time == 0 && cloudflare_zero_trust_device_settings.estate.root_certificate_installation_enabled == true && cloudflare_zero_trust_device_settings.estate.use_zt_virtual_ip == false
    error_message = "a device setting of the account's is left unsaid, so a plan would take it away and the vendor would refuse the write"
  }
}

# A site's tunnel serves no public name. Its one rule refuses whatever
# arrives by one, so the vendor's edge ends no HTTPS of the estate's and
# holds no certificate for anything in a site: what a device reaches is
# served by the site's own front door, with the site's own certificate
# (docs/epochs/04-observability.md). A public name on a tunnel is a
# decision, made here on purpose and for that name alone.
run "a_sites_tunnel_serves_no_public_name" {
  command = plan

  variables {
    config_path = "./tests/fixtures/two-plots.json"
  }

  assert {
    condition     = alltrue([for m in module.site : jsonencode(m.tunnel_serves) == jsonencode([{ service = "http_status:404" }])])
    error_message = "a site's tunnel has a rule besides the one that refuses a public name, so the vendor's edge would end HTTPS for something of the estate's"
  }
}

# The estate reads its own organisation and repository with a credential of
# its own, finds both in the address every site reconciles from, and says
# what it read as counts and switches.
run "the_estate_reads_its_own_organisation_and_repository" {
  command = plan

  assert {
    condition     = local.source_control_owner == "example" && local.source_control_repository == "homelab"
    error_message = "the organisation and the repository were not read out of the address the sites reconcile from"
  }
  assert {
    condition     = data.github_collaborators.estate[0].repository == "homelab" && data.github_organization.estate[0].name == "example"
    error_message = "the estate did not ask about its own repository and its own organisation"
  }
}

# What the estate sets, it sets on its own repository; and the token a
# workflow is handed for asking nothing can read and cannot approve.
run "a_workflows_token_reads_and_approves_nothing" {
  command = plan

  assert {
    condition     = module.repository["homelab"].walls.a_workflows_token == "read" && module.repository["homelab"].walls.a_workflow_may_approve == false
    error_message = "a workflow that asks for nothing is handed a token that can write, or one that can approve a pull request"
  }
  assert {
    condition     = keys(module.repository) == ["homelab"] && module.repository["homelab"].walls.repository == "homelab" && module.repository["homelab"].walls.actions_set_on == "homelab"
    error_message = "the estate set what workflows may do on a repository that is not its own"
  }
}

# No rule the estate sets on a repository's branches and tags has anybody
# who may pass it by, but the review, which the App that delivers passes,
# and a bot's own branches, which only that bot may write (#871, #1098).
run "nobody_passes_a_rule_on_the_repository_by" {
  command = plan

  assert {
    condition     = length(module.repository["homelab"].rules) == 7 && alltrue([for name, passers in module.repository["homelab"].rules : passers == (contains(["review", "dependabot_branches", "renovate_branches"], name) ? 1 : 0)])
    error_message = "somebody may pass a rule on the repository's branches by"
  }
}

# Dependabot's branches have two levels or more under its name, and GitHub's
# `**` at the end of a pattern reaches one (#871).
run "dependabots_branches_are_named_at_every_depth" {
  command = plan

  assert {
    condition     = module.repository["homelab"].bots_branches.own.dependabot.branches == tolist(["refs/heads/dependabot/**/*"])
    error_message = "a rule names Dependabot's branches by a pattern that does not reach the ones it makes"
  }
}

# A bot brings a pull request up to date by rewriting its branch, so that
# branch is held by the bot's own rule and not by the one for every other.
run "a_bots_branches_are_moved_by_that_bot_and_nobody_else" {
  command = plan

  assert {
    condition     = module.repository["homelab"].bots_branches.own.renovate.branches == tolist(["refs/heads/renovate/**/*"]) && module.repository["homelab"].bots_branches.own.renovate.moved_by == 3
    error_message = "the branches Renovate makes are not Renovate's to move"
  }
  assert {
    condition     = toset(module.repository["homelab"].bots_branches.left_out) == toset(flatten([for rule in values(module.repository["homelab"].bots_branches.own) : rule.branches]))
    error_message = "the rule that refuses a rewrite holds a bot's own branches, or leaves out one that is nobody's"
  }
  assert {
    condition     = alltrue([for rule in values(module.repository["homelab"].bots_branches.own) : rule.only])
    error_message = "a bot's branches may be made or moved by somebody else, or hold a commit nobody signed"
  }
}

# The estate's runners take work from the estate's own repository, and from
# it only the workflows named, as they are on its default branch.
run "the_estates_runners_take_only_named_workflows_from_the_default_branch" {
  command = plan

  override_data {
    target = data.github_repository.estate
    values = {
      repo_id        = 7
      default_branch = "trunk"
    }
  }

  assert {
    condition     = module.runners.admits.visibility == "selected" && module.runners.admits.repositories == toset([7]) && module.runners.admits.restricted
    error_message = "the estate's runners admit a repository that is not the estate's, or any workflow at all"
  }
  assert {
    condition = module.runners.admits.workflows == tolist([
      "example/homelab/.github/workflows/converge-estate.yml@refs/heads/trunk",
      "example/homelab/.github/workflows/deploy-infrastructure.yml@refs/heads/trunk",
      "example/homelab/.github/workflows/integration-tests.yml@refs/heads/trunk",
    ])
    error_message = "the workflows the estate's runners admit are not the named ones on the default branch"
  }
}

# Every credential is handed to a job on the default branch and on no other,
# and nobody passes that by.
run "the_estates_credential_is_handed_out_on_the_default_branch_only" {
  command = plan

  override_data {
    target = data.github_repository.estate
    values = {
      repo_id        = 7
      default_branch = "trunk"
    }
  }

  assert {
    condition = (
      keys(module.repository["homelab"].credentials_are_handed_to) == ["estate", "integration", "management"] &&
      alltrue([for to in values(module.repository["homelab"].credentials_are_handed_to) : to.branch == "trunk" && to.held_to_it && !to.admins_pass_by])
    )
    error_message = "a credential may be handed to a job on a branch that is not the default one, or somebody may pass that by"
  }
}

# The estate's own repository is watched for a vulnerable dependency.
run "the_repository_is_watched" {
  command = plan

  assert {
    condition = module.repository["homelab"].watched_for == {
      a_known_vulnerability = true
      and_mends_it          = true
      in                    = "homelab"
    }
    error_message = "a vulnerable dependency in the estate's repository would raise nothing"
  }
}

# A pull request's jobs are sent to the site the config names, and the group
# their pools join takes the estate's own repository and no other.
run "a_pull_requests_jobs_go_to_the_site_the_config_names" {
  command = plan

  override_data {
    target = data.github_repository.estate
    values = {
      repo_id        = 7
      default_branch = "trunk"
    }
  }

  assert {
    condition     = module.repository["homelab"].pull_request_runners_site == "site0"
    error_message = "workflows are told a site for a pull request's jobs that is not the one the config names"
  }
  assert {
    condition     = module.pull_request_runners.admits.visibility == "selected" && module.pull_request_runners.admits.repositories == toset([7]) && module.pull_request_runners.admits.name != module.runners.admits.name
    error_message = "the pull-request pools' group admits a repository that is not the estate's, or is the group the estate's own runners join"
  }
}

# Being a member of the organisation gives nothing but reading.
run "a_member_is_given_nothing_but_reading" {
  command = plan

  assert {
    condition = (
      github_organization_settings.estate.default_repository_permission == "read" &&
      !github_organization_settings.estate.members_can_create_repositories &&
      !github_organization_settings.estate.members_can_create_public_repositories &&
      !github_organization_settings.estate.members_can_create_private_repositories &&
      !github_organization_settings.estate.members_can_create_pages &&
      !github_organization_settings.estate.members_can_fork_private_repositories
    )
    error_message = "a member of the organisation may make a repository or pages, or do more than read"
  }
}

run "a_source_control_this_does_not_implement_is_refused" {
  command = plan

  variables {
    config_path = "./tests/fixtures/another-source-control.json"
  }

  expect_failures = [output.source_control]
}

# Planned offline, as the rule harness plans it from nothing with no
# credential: nothing of either vendor is read, and every read stands in.
run "an_offline_plan_reads_nothing_of_the_vendors" {
  command = plan

  variables {
    offline = true
  }

  assert {
    condition = (
      length(data.cloudflare_zone.estate) + length(data.cloudflare_account_api_token_permission_groups_list.zone_read) +
      length(data.cloudflare_account_api_token_permission_groups_list.dns_write) + length(data.cloudflare_account_api_token_permission_groups_list.r2_bucket_write) +
      length(data.cloudflare_account_api_token_permission_groups_list.r2_bucket_read) + length(data.github_organization.estate) +
      length(data.github_collaborators.estate) + length(data.github_repository.estate)
    ) == 0
    error_message = "an offline plan read something of a vendor's, so it needs a credential and the rule harness cannot make it"
  }
}

# Cloudflare does not keep the split tunnel in the order it is sent, so the
# order it holds is not a difference: the same routes the other way round
# plan cleanly. The assert is that the override took, so the order did differ.
run "a_split_tunnel_held_in_another_order_is_the_same_split_tunnel" {
  command = plan

  variables {
    applications_path = "../../modules/infrastructure/applications/tests/fixtures/declared"
    core_routes_path  = "../../modules/infrastructure/applications/tests/fixtures/core/named.json"
  }

  override_resource {
    target = terraform_data.split_tunnel
    values = {
      output = [
        { address = "10.196.40.5/32", description = "North Street Office the yard" },
        { address = "10.196.40.8/32", description = "North Street Office side door" },
        { address = "10.196.40.7/32", description = "North Street Office front door" },
        { address = "10.196.40.9/32", description = "North Street Office back door" },
        { address = "192.0.2.50/32", description = "workstation" },
      ]
    }
  }

  assert {
    condition     = terraform_data.split_tunnel.output[0].address != cloudflare_zero_trust_device_default_profile.estate.include[0].address
    error_message = "the routes were not given in another order, so this proves nothing about order"
  }
}

# The account's split tunnel is held to the routes the estate sent it, in any
# order Cloudflare keeps them. One that holds other routes - put there by hand,
# or by another tool - fails the converge: it is neither undone quietly nor
# left in place. The routes last sent are made to differ from what the account
# holds, which is what such a change looks like to the next converge.
run "a_split_tunnel_changed_outside_the_estate_is_refused" {
  command = plan

  override_resource {
    target = terraform_data.split_tunnel
    values = {
      output = [{ address = "192.0.2.99/32", description = "put there by hand" }]
    }
  }

  expect_failures = [cloudflare_zero_trust_device_default_profile.estate]
}
