# Every site the estate grants a plot to, one module instance per site key.
# The estate vault lists them (config/estate.tpl.json), and each is the same
# set of objects in management/estate/site.

# Looked up rather than written down: Cloudflare's own docs say a permission's
# name is cosmetic and its id is what a token holds. one() fails the plan if
# the name ever matches nothing or more than one.
data "cloudflare_account_api_token_permission_groups_list" "r2_bucket_write" {
  count = var.offline ? 0 : 1

  account_id = local.access.account_id
  name       = "Workers R2 Storage Bucket Item Write"
}

# The same, for a key that can list and read a bucket and change nothing in
# it: what the safety officer holds, so the party that checks a copy exists
# can never be what destroys one.
data "cloudflare_account_api_token_permission_groups_list" "r2_bucket_read" {
  count = var.offline ? 0 : 1

  account_id = local.access.account_id
  name       = "Workers R2 Storage Bucket Item Read"
}

# A name becomes a slug the same way every time: lower case, runs of anything
# but a letter or digit made one hyphen, none at either end.
locals {
  estate_slug = trim(replace(lower(local.organization), "/[^a-z0-9]+/", "-"), "-")
  bucket_prefix = {
    for k, s in local.sites : k => "${local.estate_slug}-${trim(replace(lower(s.name), "/[^a-z0-9]+/", "-"), "-")}"
  }
}

module "site" {
  source   = "./site"
  for_each = local.sites

  account_id      = local.access.account_id
  estate          = local.estate_slug
  prefix          = local.bucket_prefix[each.key]
  site            = each.key
  name            = each.value.name
  tunnel_routes   = local.site_routes[each.key]
  served          = local.site_served[each.key]
  rules_from      = local.rules_from[each.key]
  zone            = local.read.zone
  zone_read       = local.read.zone_read
  dns_write       = local.read.dns_write
  r2_bucket_write = local.read.r2_bucket_write
  r2_bucket_read  = local.read.r2_bucket_read
}

# Read by the lawyer after an apply, and written into each site's -shared
# vault. Sensitive: it is every credential the estate grants.
output "grants" {
  sensitive = true
  value     = { for k, m in module.site : k => merge(m.grants, { heartbeat = module.watchman.heartbeat[k] }) }
}

# The checks the grants are held to, one to an object, so a test that expects
# one to refuse names it alone (#929). They are asked before any site is
# granted anything, at plan.
# A plot with no site in the sites' template has no addresses, so its tunnel
# would route nothing while looking granted.
resource "terraform_data" "every_plot_has_a_site" {
  lifecycle {
    precondition {
      condition     = length(local.unplanned_plots) == 0
      error_message = "A plot in the estate vault has no site of that key in config/management.tpl.json, so the address plan has no addresses to route through its tunnel: ${join(", ", local.unplanned_plots)}."
    }
  }
}

# The address every site rings is built from the account's name under
# workers.dev, and a site is granted that address. Written as the whole
# address - with workers.dev on the end, or a scheme on the front - it
# builds an address that is nowhere, every site is granted it, and every
# ring fails with nothing at the estate saying why. That is how the first
# site's rings failed. Refused here, before any site is granted anything,
# and without printing what was written.
resource "terraform_data" "the_workers_name_is_a_name" {
  lifecycle {
    precondition {
      condition     = can(regex("^[a-z0-9]([a-z0-9-]*[a-z0-9])?$", local.access.workers_subdomain))
      error_message = "The account's name under workers.dev, in the estate vault, must be the name alone: lower-case letters, digits and hyphens, with no dots, no scheme and no workers.dev on the end. The watchman's address is built from it, and each site is granted that address."
    }
  }
}

# R2 names are 3 to 63 characters, and the longest a site gets is its
# production bucket. Checked here, before anything is created, so an estate
# or site name too long for it fails the plan rather than half an apply.
resource "terraform_data" "bucket_names_fit_r2" {
  lifecycle {
    precondition {
      condition = local.estate_slug != "" && alltrue([
        for k, p in local.bucket_prefix : length("${p}-production") <= 63 && !endswith(p, "-")
      ])
      error_message = "A site's bucket names would exceed R2's 63-character limit, or the estate or a site has a name with no letters or digits to name buckets by. Shorten the name in the vault."
    }
  }
}
