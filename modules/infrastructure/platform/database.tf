# =============================================================================
# State database plumbing. Vendor: CloudNativePG (deployed by Flux, not here).
#
# OpenTofu creates only the things Flux cannot: the namespace and the secrets.
# The operator and the Cluster resource itself are declared in git under
# infrastructure/ and reconciled by Flux.
#
# WHY SECRETS COME FROM HERE
# --------------------------
# Flux reconciles from git, so a password cannot live in a manifest. The usual
# answers are SOPS or External Secrets, both of which are their own epoch of
# work. Until then OpenTofu writes the secrets directly - it already holds the
# 1Password-rendered values, and ignition is a local, human-run operation.
# =============================================================================

resource "kubernetes_namespace" "database" {
  metadata {
    name = local.state_db_namespace
  }
}

resource "kubernetes_secret" "state_db_credentials" {
  metadata {
    name      = "${local.state_db_cluster}-app"
    namespace = kubernetes_namespace.database.metadata[0].name
  }

  type = "kubernetes.io/basic-auth"

  data = {
    username = local.state_db_owner
    password = local.site_database.password
  }
}

# Credentials the database uses to write its own WAL archive and base backups
# to object storage. These never leave the cluster.
#
# LEAST PRIVILEGE: these need Object Read & Write, scoped to this bucket only.
# The Postgres pod writes the backups itself, so it needs write - read alone
# would break WAL archiving. It never creates or deletes buckets, so it must
# not carry admin scope. Retention pruning is a DELETE on objects, which
# object-level write already covers.
#
# This is the credential that lives in the cluster indefinitely, so it is the
# one worth tightening hardest. The separate admin token in versions.tf exists
# only to create the bucket and is wiped after ignition.
resource "kubernetes_secret" "object_storage_credentials" {
  metadata {
    name      = "object-storage-credentials"
    namespace = kubernetes_namespace.database.metadata[0].name
  }

  data = {
    ACCESS_KEY_ID     = local.object_storage.database.access_key_id
    SECRET_ACCESS_KEY = local.object_storage.database.secret_access_key
  }
}

locals {
  # The keys a machine in an untrusted zone is known by, written once for
  # every language that names them.
  untrusted_zone = jsondecode(file("${path.module}/../../../config/facts/untrusted-zone.json"))
}

# Non-secret-but-not-in-git values that the Flux Kustomizations substitute into
# the manifests at reconcile time (postBuild.substituteFrom). This is how the
# bucket name and account-specific endpoint stay out of the repository.
resource "kubernetes_secret" "cluster_vars" {
  depends_on = [kubernetes_namespace.flux_system]

  metadata {
    name      = "cluster-vars"
    namespace = "flux-system"
  }

  # Each tunnel route's address in this site, as ADDRESS_<NAME>: the Service of
  # that name sets it as its clusterIP, so the address the tunnel routes and the
  # one that answers come from the same plan.
  #
  # And what a person types for each thing served by name, as NAME_<NAME>,
  # which is what its certificate is for and what its route answers to.
  data = merge({
    for name, addr in local.net.fixed_addresses : "ADDRESS_${upper(replace(name, "-", "_"))}" => addr
    }, {
    for name, s in local.net.served : "NAME_${upper(replace(name, "-", "_"))}" => s.hostname
    }, {
    # Which site this is, by its key. The shared core is written once for
    # every site, so anything in it that differs by site is one of these.
    SITE = var.site

    # The key a machine in an untrusted zone is labelled and tainted by, for
    # the queries that tell such a machine from the estate's own.
    UNTRUSTED_ZONE = local.untrusted_zone.key

    # What the machines should run, and the talosctl that moves them there. They
    # are this release's, so a site is ordered to upgrade when its release moves
    # and by nothing else, and no version is written a second time.
    TALOS_VERSION      = module.machine_image.talos_version
    TALOSCTL_TAG       = module.machine_image.talosctl_tag
    KUBERNETES_VERSION = module.machine_image.kubernetes_version

    # Which machine is upgraded before the others, so that the site is tested
    # with one moved. By name, because an order picks a machine by its name,
    # and a name is the site's own. A worker, or a control plane on a site
    # that has none.
    UPGRADED_FIRST = concat(
      [for key in sort(keys(local.net.workers)) : local.net.workers[key].name],
      [for key in sort(keys(local.net.control_planes)) : local.net.control_planes[key].name],
    )[0]

    OBJECT_STORAGE_BUCKET   = local.object_storage.database.bucket
    OBJECT_STORAGE_ENDPOINT = local.object_storage_endpoint
    STATE_DB_NAMESPACE      = local.state_db_namespace
    STATE_DB_CLUSTER        = local.state_db_cluster
    STATE_DB_NAME           = local.state_db_name
    STATE_DB_OWNER          = local.state_db_owner
    STATE_DB_NODEPORT       = tostring(local.state_db_nodeport)

    # Where releases are published: the fabricator pushes each one to
    # ghcr.io/<owner>/<repository>-<application>-release, and a site's block
    # for the application pins it. Derived from the configured repository
    # rather than written into that block, so a fork reads its own
    # releases by changing its config, not by editing a manifest. Lower case,
    # because the registry is.
    RELEASE_REPOSITORY = lower(join("/", [
      "ghcr.io",
      split("/", local.config.source_control.repo_url)[3],
      trimsuffix(split("/", local.config.source_control.repo_url)[4], ".git"),
    ]))
  })
}

output "state_db_endpoint" {
  description = "Host and port the state database is reachable on from outside the cluster."
  value       = "${local.node_ips[0]}:${local.state_db_nodeport}"
}

# The connection string is derived, not stored. Every component is already
# known before the database exists: the owner, database name and NodePort are
# declared in variables.tf, the address falls out of the site registry, and the
# password comes from 1Password. Keeping it as a separate vault item would
# invent a chicken-and-egg problem - you cannot record a connection string for
# a database that has not been created yet - for no benefit.
output "state_conn_str" {
  description = "Connection string for the OpenTofu pg backend."
  sensitive   = true
  # A format string, not a credential: the only secret in it is
  # local.site_database.password, read from 1Password at run time.
  value = format(
    "postgres://%s:%s@%s:%d/%s?sslmode=require",
    local.state_db_owner,
    urlencode(local.site_database.password),
    local.node_ips[0],
    local.state_db_nodeport,
    local.state_db_name,
  )
}
