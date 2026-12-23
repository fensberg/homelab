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
      renovate_branches   = github_repository_ruleset.renovate_branches
    } : name => length(rule.bypass_actors)
  }
}

output "bots_branches" {
  description = "The branches that are a bot's own, as the rule that takes them in names them and by whom they may be moved, and what the rule for every other branch leaves out: for the root's tests."
  value = {
    left_out = one(one(github_repository_ruleset.all_branches.conditions).ref_name).exclude
    own = {
      for bot, rule in {
        dependabot = github_repository_ruleset.dependabot_branches
        renovate   = github_repository_ruleset.renovate_branches
        } : bot => {
        branches = one(one(rule.conditions).ref_name).include
        moved_by = one(rule.bypass_actors).actor_id
        only     = one(rule.rules).creation && one(rule.rules).update && one(rule.rules).required_signatures
      }
    }
  }
}
