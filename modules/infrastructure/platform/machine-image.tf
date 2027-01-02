# What the site's machines should be running, put where the play that has them
# upgraded reads it (management/roll/upgrade.yml).
#
# The site runs the platform release its line pins, so what its machines
# should run is that release's, not whatever main's modules say today. This
# is the release saying it, in the cluster: the play compares it with what
# each machine reports running, and switches Tuppr on when one differs.
# OpenTofu declares; Tuppr moves the machines; nothing here changes one.

module "machine_image" {
  source = "../machine-image"
}

resource "kubernetes_config_map" "machine_image" {
  metadata {
    name      = "machine-image"
    namespace = "kube-system"
  }

  data = {
    talos_version      = module.machine_image.talos_version
    kubernetes_version = module.machine_image.kubernetes_version
    installer_image    = module.machine_image.installer_image
  }
}
