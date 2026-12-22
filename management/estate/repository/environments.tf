# Where a job is handed a credential, and the only places.
#
# Each environment holds one secret, a vault's token, which a person puts
# there by hand: a secret set from here would be written into the estate's
# state. What is set from here is who may ask for it - a job on the branch
# the estate is built from, and on no other. A workflow changed on a pull
# request's branch that names one of these is refused it by the platform,
# before it is handed anything.
#
# policy/conftest/rules/plan_environments holds every one to that branch, and
# every environment a workflow names to being one of these (#829).
locals {
  environments = toset([
    # The estate's own token: the lawyer's.
    "estate",
    # A site's token: the converge's.
    "management",
    # The same, for the tests that need a real estate.
    "integration",
  ])
}

resource "github_repository_environment" "this" {
  for_each = local.environments

  repository        = var.name
  environment       = each.key
  can_admins_bypass = false

  deployment_branch_policy {
    protected_branches     = false
    custom_branch_policies = true
  }
}

resource "github_repository_environment_deployment_policy" "this" {
  for_each = local.environments

  repository     = var.name
  environment    = github_repository_environment.this[each.key].environment
  branch_pattern = var.default_branch
}

moved {
  from = github_repository_environment.estate
  to   = github_repository_environment.this["estate"]
}

moved {
  from = github_repository_environment_deployment_policy.estate
  to   = github_repository_environment_deployment_policy.this["estate"]
}
