variable "name" {
  description = "The repository, as its organisation knows it."
  type        = string
}

variable "default_branch" {
  description = "The branch the estate is built from: the only one a job may be handed the estate's credential on."
  type        = string
}

variable "delivers_unreviewed" {
  description = "The App that brings a pin or a delivery to the branch, as the platform numbers it: the one party that may pass the review by."
  type        = number
}

variable "proposes_versions" {
  description = "Renovate's App, as the platform numbers it: the one party that may make a branch under renovate/ or rewrite one."
  type        = number
}

variable "finishes_updates" {
  description = "The agent's App, as the platform numbers it: beside Renovate, the one party that may add a commit to a branch under renovate/."
  type        = number
}
