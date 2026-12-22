output "walls" {
  description = "What is set on the repository, as switches: for the root's tests and its read-out."
  value = {
    repository               = github_workflow_repository_permissions.this.repository
    a_workflows_token        = github_workflow_repository_permissions.this.default_workflow_permissions
    a_workflow_may_approve   = github_workflow_repository_permissions.this.can_approve_pull_request_reviews
    actions_run              = github_actions_repository_permissions.this.allowed_actions
    actions_at_a_commit_only = github_actions_repository_permissions.this.sha_pinning_required
    actions_set_on           = github_actions_repository_permissions.this.repository
  }
}

output "credentials_are_handed_to" {
  description = "For each environment, the only branch a job may be handed its credential on, and whether it is held to it: for the root's tests."
  value = {
    for name, environment in github_repository_environment.this : name => {
      branch         = github_repository_environment_deployment_policy.this[name].branch_pattern
      held_to_it     = one(environment.deployment_branch_policy).custom_branch_policies && !one(environment.deployment_branch_policy).protected_branches
      admins_pass_by = environment.can_admins_bypass
    }
  }
}

output "watched_for" {
  description = "What GitHub watches the repository for, as switches: for the root's tests."
  value = {
    a_known_vulnerability = github_repository_vulnerability_alerts.this.enabled
    and_mends_it          = github_repository_dependabot_security_updates.this.enabled
    in                    = github_repository_vulnerability_alerts.this.repository
  }
}

output "pull_request_runners_site" {
  description = "The site a pull request's jobs are sent to, as workflows read it: for the root's tests."
  value       = github_actions_variable.pull_request_runners_site.value
}

output "rules" {
  description = "Who may pass each rule on the repository's branches and tags by, as a count per rule: for the root's tests."
  value = {
    for name, rule in {
      releases            = github_repository_ruleset.releases
      all_branches        = github_repository_ruleset.all_branches
      default_branch      = github_repository_ruleset.default_branch
      checks              = github_repository_ruleset.checks
      review              = github_repository_ruleset.review
      dependabot_branches = github_repository_ruleset.dependabot_branches
    } : name => length(rule.bypass_actors)
  }
}

output "dependabot_branches" {
  description = "The branches that are Dependabot's, as the rule that takes them in and the rule that leaves them out each name them: for the root's tests."
  value = {
    own_rules_take_in    = one(one(github_repository_ruleset.dependabot_branches.conditions).ref_name).include
    all_branches_excepts = one(one(github_repository_ruleset.all_branches.conditions).ref_name).exclude
  }
}
