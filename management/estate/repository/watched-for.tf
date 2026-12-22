# What GitHub watches the repository for: a dependency with a published
# vulnerability raises an alert, and one with a fix a pull request (#864).
#
# THE REPOSITORY ITSELF IS NOT DECLARED. A resource that is the repository
# can delete it, with everything the estate is built from. What it is set to
# is written down in scripts/lawyer/kept.go instead, and read back every
# night (#833).
resource "github_repository_vulnerability_alerts" "this" {
  repository = var.name
  enabled    = true
}

resource "github_repository_dependabot_security_updates" "this" {
  # The alerts first: GitHub mends nothing it has not been asked to watch.
  repository = github_repository_vulnerability_alerts.this.repository
  enabled    = true
}
