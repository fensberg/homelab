# =============================================================================
# Invariants on the config contract.
#
# Preconditions rather than tests, deliberately: a test has to be remembered
# and run, while a precondition fails `tofu plan` and cannot be skipped.
# =============================================================================

locals {
  all_octets = [for k, s in local.config.sites : s.octet]

  # Every site's slug, computed the same way local.site_name computes the
  # selected one's. Two sites are two Proxmox clusters, so duplicate VM names
  # never met - but every site in an estate shares ONE object storage account,
  # and the slug names the buckets, so a collision here is two sites writing
  # into each other's state dumps.
  all_site_slugs = [
    for k, s in local.config.sites :
    trim(lower(replace(try(s.name, ""), "/[^A-Za-z0-9]+/", "-")), "-") != ""
    ? trim(lower(replace(s.name, "/[^A-Za-z0-9]+/", "-")), "-")
    : k
  ]

  # Which vault name fields are not stored as the names made from them carry
  # them: field paths only, so a refusal says where and never what.
  vault_names_not_stored_as_carried = concat(
    can(regex("^[a-z0-9]+(-[a-z0-9]+)*$", try(local.config.organization.name, "x"))) ? [] : ["organization.name"],
    [for k, s in local.config.sites : "sites.${k}.name" if !can(regex("^[a-z0-9]+(-[a-z0-9]+)*$", try(s.name, "x")))],
  )

  # Octets stop at 95 so every site's /16 stays below the pod ranges the
  # address plan allocates from 10.101.0.0/16 up, and the service block at
  # 10.196.0.0/14 (modules/infrastructure/address-plan).
  octet_min = 1
  octet_max = 95

  # What this root actually implements, per concern. source_control is absent
  # on purpose: Flux's GitRepository source speaks plain git over HTTPS and
  # works against GitHub, GitLab or Gitea alike, so asserting a vendor the
  # code does not depend on would be noise rather than a guard.
  required_providers_by_concern = {
    hypervisor      = "proxmox"
    overlay_network = "tailscale"
    object_storage  = "cloudflare"
  }

  # Access key IDs that begin AKIA or ASIA are AWS long-term and temporary
  # credentials respectively. R2 issues 32 hex characters, so this prefix is a
  # positive identification rather than a heuristic.
  # Every credential, not the first one. There are two and there will be four,
  # and a check that reads one of them is a check somebody walks past by
  # pasting the wrong key into the other field - the vault fields sit next to
  # each other with near-identical names.
  object_storage_keys = [
    for bucket in ["database", "state", "staging", "production"] :
    try(local.object_storage[bucket].access_key_id, "")
  ]
  # The same ids with the empty ones dropped, for the check that no two
  # buckets share a token.
  object_storage_keys_declared = [for k in local.object_storage_keys : k if trimspace(k) != ""]
  looks_like_aws_key           = anytrue([for k in local.object_storage_keys : can(regex("^(AKIA|ASIA)", k))])
}

# Every check on the config, one to an object (#929).
#
# Each is a terraform_data of its own, named for what must hold, with one
# precondition. A test that expects a check to refuse a config names that one
# object, and OpenTofu then fails the test if that check passes or if any
# other check refuses too. When every check sat on one object, a test proved
# only that something refused, and two checks were held by nothing for a
# while. tests/go/repo refuses an object holding more than one check, and a
# check no test names.
#
# "Is var.site a real site?" is deliberately NOT here. It used to be, and
# it was dead code: local.site indexes sites[var.site] directly, so an
# unknown site failed on a raw "Invalid index" against variables.tf before
# any precondition here was ever evaluated. It now lives as a validation
# block on the variable itself, which runs before locals are evaluated and
# cannot be targeted away. See variables.tf.


resource "terraform_data" "sites_share_no_octet" {
  lifecycle {
    precondition {
      condition     = length(local.all_octets) == length(distinct(local.all_octets))
      error_message = "Duplicate octet in sites. Each site owns 10.<octet>.0.0/16; two sites sharing one collide on the overlay network and present as a broken network rather than a config mistake."
    }
  }
}

resource "terraform_data" "buckets_share_no_access_key" {
  lifecycle {
    precondition {
      # No key in two fields. Each credential is scoped to one bucket, and the
      # scoping is the whole of what the split buys: one token pasted into two
      # fields lets the holder of either reach both buckets.
      condition     = length(local.object_storage_keys_declared) == length(distinct(local.object_storage_keys_declared))
      error_message = "Two buckets under sites.${var.site}.object_storage carry the same access_key_id. Each is meant to be a token scoped to its own bucket - one key in two fields lets the holder of either reach both buckets."
    }
  }
}

resource "terraform_data" "sites_share_no_slug" {
  lifecycle {
    precondition {
      condition     = length(local.all_site_slugs) == length(distinct(local.all_site_slugs))
      error_message = "Duplicate site slug. A site's name becomes the slug that names its VMs and its object-storage buckets, and every site in an estate shares one storage account - so two sites sharing a slug write into each other's state dumps rather than colliding noisily. Asserted on the slug, not the name: \"North Street Office\" and \"north-street-office \" are two names and one bucket."
    }
  }
}

# A name from the vault - the organization's and each site's - is stored in
# the form the machines', the cluster's and the buckets' names carry it:
# lower-case letters, digits and hyphens. Those names are printed by every
# tool that shows the thing they name, and the vault's masking hides a value
# only as it is stored, so a name rewritten on its way to a machine is a
# string the masking never saw (#968, #972). Refused rather than rewritten,
# and the message names the field and never the value.
resource "terraform_data" "vault_names_are_stored_as_the_names_carry_them" {
  lifecycle {
    precondition {
      # Read through the fields that fail, never the values: a failed
      # condition prints what it read, and this one reads vault values.
      condition     = length(local.vault_names_not_stored_as_carried) == 0
      error_message = "${join(", ", local.vault_names_not_stored_as_carried)} is not stored in the form the names made from it carry. Both are vault values, printed in every machine's, cluster's and bucket's name, and the vault's masking hides a value only as it is stored. Store it in lower-case letters, digits and hyphens, as those names already carry it."
    }
  }
}

resource "terraform_data" "octet_in_range" {
  lifecycle {
    precondition {
      condition     = alltrue([for o in local.all_octets : o >= local.octet_min && o <= local.octet_max])
      error_message = "Octet out of range. Use ${local.octet_min}-${local.octet_max}: above that, a site's network runs into the estate's pod and service ranges."
    }
  }
}

resource "terraform_data" "site_has_a_hypervisor" {
  lifecycle {
    precondition {
      condition     = length(local.hypervisors) > 0
      error_message = "Site '${var.site}' has no hypervisor nodes. Add at least one to sites.${var.site}.hypervisor.nodes."
    }
  }
}

resource "terraform_data" "aliases_resolve" {
  lifecycle {
    precondition {
      condition     = length(module.address_plan.unresolved_aliases) == 0
      error_message = "An alias under organization.aliases points at something its site does not have: ${join(", ", module.address_plan.unresolved_aliases)}. An alias names one of a site's own services, such as proxmox."
    }
  }
}

# Where a host keeps disks and images is a fact about that host, so each
# node declares it rather than the code assuming every host has the same.
resource "terraform_data" "hypervisors_name_their_datastores" {
  lifecycle {
    precondition {
      condition = alltrue([
        for h in local.hypervisors :
        trimspace(try(h.datastores.disks, "")) != "" && trimspace(try(h.datastores.images, "")) != ""
      ])
      error_message = "A node under sites.${var.site}.hypervisor.nodes does not name its datastores. Declare datastores.disks (where machine disks go) and datastores.images (where Talos images are downloaded)."
    }
  }
}

# A node's identity must be its host octet, not its position in a list.
#
# With count the key is a position, so removing a node renumbers every node
# after it and OpenTofu resolves that as destroying and recreating each one
# - a running etcd member torn down for being third instead of fourth, with
# nothing calling `talosctl etcd remove-member` first. Keyed by host octet,
# replacing one node is one create and one destroy.
#
# Checked here rather than in a test because a test can only assert it for
# the fixtures somebody wrote; this asserts it for whatever config is
# actually being deployed, at plan time, before anything is built.
resource "terraform_data" "control_planes_keyed_by_host_octet" {
  lifecycle {
    precondition {
      condition     = alltrue([for k, v in local.control_plane : k == tostring(v.host_octet)])
      error_message = "control_plane is not keyed by host octet, so a node's identity is its position rather than the machine. Removing one node would renumber and replace the others."
    }
  }
}

# One number per node, used three ways. They were three different numbers
# once - .100 was cp-01 was vm 1000 - and every cross-reference between
# Proxmox, kubectl and the network needed arithmetic.
resource "terraform_data" "control_plane_names_end_in_their_octet" {
  lifecycle {
    precondition {
      condition = alltrue([
        for k, v in local.control_plane :
        endswith(v.name, "-cp-${k}") && endswith(tostring(v.vm_id), k) && endswith(v.ip, ".${k}")
      ])
      error_message = "A node's name, VM id and address must all end in its host octet. They are meant to be one number read three ways."
    }
  }
}

resource "terraform_data" "at_least_one_control_plane" {
  lifecycle {
    precondition {
      condition     = local.node_count >= 1
      error_message = "control_plane_count must be at least 1. Use an odd number: etcd needs a quorum, and an even count adds a member without adding a tiebreaker."
    }
  }
}

# Workers get the same three-ways-one-number check the control plane has,
# because the property is the point rather than the resource: a machine's
# name, id and address all end in its host octet so an incident needs no
# arithmetic to cross-reference them.
resource "terraform_data" "worker_names_end_in_their_octet" {
  lifecycle {
    precondition {
      condition = alltrue([
        for k, v in local.workers :
        endswith(v.name, "-wk-${k}") && endswith(tostring(v.vm_id), k) && endswith(v.ip, ".${k}")
      ])
      error_message = "A worker's name, VM id and address must all end in its host octet. They are meant to be one number read three ways."
    }
  }
}

# The bands must not meet.
#
# talos.tf merges the control plane and the workers into one map to share
# their config patches, and a duplicate key there would silently drop a
# machine rather than fail - the merge keeps the last value. This is what
# makes that merge safe, so it is a precondition rather than a comment.
# 100 control planes is already far past what etcd should ever run.
resource "terraform_data" "control_planes_and_workers_share_no_octet" {
  lifecycle {
    precondition {
      condition     = length(setintersection(toset(keys(local.control_plane)), toset(keys(local.workers)))) == 0
      error_message = "A control plane and a worker share a host octet. The bands are 100+ for control planes and 200+ for workers; they must not overlap."
    }
  }
}

# Worker pools: each a count, a size and the hypervisor it runs on, and
# where its addresses start. No pool at all is valid and means no workers.
resource "terraform_data" "worker_pool_counts_whole" {
  lifecycle {
    precondition {
      condition     = alltrue([for n, p in local.worker_pools_in : can(p.count + 0) && try(floor(p.count) == p.count && p.count >= 0, false)])
      error_message = "A worker pool's count must be a whole number, zero or more. Zero is valid and means the pool has no machines."
    }
  }
}

resource "terraform_data" "worker_pools_inside_their_band" {
  lifecycle {
    precondition {
      condition     = alltrue([for n, p in local.worker_pools_in : try(p.first >= 200 && p.first + p.count - 1 <= 254, false)])
      error_message = "A worker pool's addresses must sit inside the worker band, 200 to 254: its first plus its count, less one, may not pass 254."
    }
  }
}

resource "terraform_data" "worker_pools_share_no_address" {
  lifecycle {
    precondition {
      # Asked of the addresses the pools declare, and nothing else: a count or
      # a band that is wrong is its own check's to refuse, and this one
      # answering for them would leave theirs proved by nothing.
      condition     = length(local.worker_pool_addresses) == length(distinct(local.worker_pool_addresses))
      error_message = "Two worker pools share an address. Each pool's addresses run from its first for its count, and no two may meet."
    }
  }
}

resource "terraform_data" "worker_pools_on_a_known_hypervisor" {
  lifecycle {
    precondition {
      condition     = alltrue([for n, p in local.worker_pools_in : contains(keys(local.site.hypervisor.nodes), try(p.hypervisor, ""))])
      error_message = "A worker pool names a hypervisor this site does not have. Its hypervisor is a key under hypervisor.nodes."
    }
  }
}

resource "terraform_data" "worker_pool_sizes_whole" {
  lifecycle {
    precondition {
      condition = alltrue([for n, p in local.worker_pools_in : try(
        floor(p.num_cores) == p.num_cores && p.num_cores >= 1 && p.memory_mib >= 1024 && p.memory_mib % 1024 == 0,
      false)])
      error_message = "A worker pool's size must be whole cores (num_cores), at least one, and memory_mib in whole gibibytes, at least 1024."
    }
  }
}

resource "terraform_data" "untrusted_zones_within_ceiling" {
  lifecycle {
    precondition {
      condition     = length(local.dmz_zone_names) <= local.dmz_max_zones
      error_message = "Too many untrusted zones. The ceiling is what keeps every zone's subnet inside the band reserved for tenants; none is valid and is the right default."
    }
  }
}

resource "terraform_data" "untrusted_zone_node_counts_not_negative" {
  lifecycle {
    precondition {
      condition     = alltrue([for zone, z in local.dmz_zones_in : try(z.node_count, 0) >= 0])
      error_message = "An untrusted zone declares a negative node_count. Absent means one machine; negative is the meaningless value, and it would otherwise reach range() in variables.tf."
    }
  }
}

# --- vendor lock, checked three ways -----------------------------------
#
# 1. The code implements one vendor per concern.
# 2. The config declares one, in git, where it is reviewable.
# 3. The vault attests one, travelling with the credentials themselves.
#
# Checking only 1 against 2 compares two things that are both in git and
# both change together in the same commit. It cannot see the failure that
# actually matters: someone swapping the vault item's contents for another
# vendor's credentials while every file here stays untouched.
resource "terraform_data" "vendors_implemented" {
  lifecycle {
    precondition {
      condition = alltrue([
        for concern, want in local.required_providers_by_concern :
        try(local.site[concern].provider, null) == want
      ])
      error_message = "Provider mismatch in site '${var.site}': the config declares a vendor this root does not implement. It implements ${join(", ", [for c, p in local.required_providers_by_concern : "${c}=${p}"])}. Change the code before changing the declaration."
    }
  }
}

resource "terraform_data" "vault_attests_the_vendor" {
  lifecycle {
    precondition {
      condition = alltrue([
        for concern, want in local.required_providers_by_concern :
        try(local.site[concern].vault_provider, null) == want
      ])
      error_message = "Vault attestation mismatch in site '${var.site}': a 1Password item declares a different vendor than the config does. Either the wrong item is referenced, or its credentials were replaced without updating its provider field. This is the check that stops one vendor's credentials reaching another vendor's API."
    }
  }
}

# The tunnel is fleet-level, so it is not in the per-site loop above, but
# its token decides who may enroll a device and what that device reaches -
# exactly the credential the three-way agreement exists for.
resource "terraform_data" "tunnel_vendor_matches" {
  lifecycle {
    precondition {
      condition     = local.config.tunnel.provider == "cloudflare" && trimspace(local.config.tunnel.vault_provider) == "cloudflare"
      error_message = "Tunnel vendor mismatch: tunnel.provider and the 1Password item's tunnel.vault_provider must both be 'cloudflare', which is what this root implements. Either the wrong item is referenced, or its credentials were replaced without updating its provider field."
    }
  }
}

# And what gets a site its certificates, for the tunnel's reason: the
# credential changes the records of the estate's domain, and arrives by
# a grant like the tunnel's token does.
resource "terraform_data" "certificates_vendor_matches" {
  lifecycle {
    precondition {
      condition     = local.config.certificates.provider == "cloudflare" && trimspace(local.config.certificates.vault_provider) == "cloudflare"
      error_message = "Certificates vendor mismatch: certificates.provider and the 1Password item's certificates.vault_provider must both be 'cloudflare', which is what this root implements. Either the wrong item is referenced, or its credentials were replaced without updating the declaration."
    }
  }
}

# A declaration only catches someone who updates the declaration. This
# catches the careless case: credentials pasted in without touching the
# provider field at all.
resource "terraform_data" "object_storage_keys_not_aws" {
  lifecycle {
    precondition {
      condition     = !local.looks_like_aws_key
      error_message = "An access_key_id under sites.${var.site}.object_storage begins with AKIA or ASIA, which is an AWS credential, but this site declares cloudflare. R2 access key IDs are 32 hex characters."
    }
  }
}

# Every check of this module, as one thing to plan. A test of the config targets this,
# which plans every check and none of the machines: a config the tests refuse
# would otherwise fail somewhere in compute.tf before its check is asked.
# Holds no check of its own. tests/go/repo refuses a test that targets
# objects and leaves out one of its module's checks, so a check added
# and not here fails the pull request.
resource "terraform_data" "every_check" {
  depends_on = [
    terraform_data.sites_share_no_octet,
    terraform_data.buckets_share_no_access_key,
    terraform_data.sites_share_no_slug,
    terraform_data.vault_names_are_stored_as_the_names_carry_them,
    terraform_data.octet_in_range,
    terraform_data.site_has_a_hypervisor,
    terraform_data.aliases_resolve,
    terraform_data.hypervisors_name_their_datastores,
    terraform_data.control_planes_keyed_by_host_octet,
    terraform_data.control_plane_names_end_in_their_octet,
    terraform_data.at_least_one_control_plane,
    terraform_data.worker_names_end_in_their_octet,
    terraform_data.control_planes_and_workers_share_no_octet,
    terraform_data.worker_pool_counts_whole,
    terraform_data.worker_pools_inside_their_band,
    terraform_data.worker_pools_share_no_address,
    terraform_data.worker_pools_on_a_known_hypervisor,
    terraform_data.worker_pool_sizes_whole,
    terraform_data.untrusted_zones_within_ceiling,
    terraform_data.untrusted_zone_node_counts_not_negative,
    terraform_data.vendors_implemented,
    terraform_data.vault_attests_the_vendor,
    terraform_data.tunnel_vendor_matches,
    terraform_data.certificates_vendor_matches,
    terraform_data.object_storage_keys_not_aws,
    # Held in talos.tf, on each configuration as it is generated.
    data.talos_machine_configuration.controlplane,
    data.talos_machine_configuration.worker,
    data.talos_machine_configuration.dmz,
  ]
}
