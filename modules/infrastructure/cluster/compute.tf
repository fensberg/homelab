# =============================================================================
# Compute: the Talos control-plane virtual machines.
# Vendor: Proxmox VE (bpg/proxmox provider).
# =============================================================================

# What a zone's machine is given. Read by the machine
# (proxmox_virtual_environment_vm.dmz) and by what rebuilds it
# (terraform_data.dmz_configuration): a size is part of what it is configured
# with.
locals {
  dmz_machine = {
    # Eight. Four were sized for a game server, which leans on one fast
    # thread; compiling and testing Go, several at once, used every core it
    # was given. Processors are not strict on the hypervisor the way memory
    # is: past what it has, a machine slows and nothing is killed.
    cores = 8

    # No floating, so no balloon device, for the same reason the workers have
    # none: the kubelet computes Allocatable at boot and never revisits it, so
    # a node deflated afterwards keeps scheduling against memory that is gone.
    # That makes this a hard allocation and the estate's scarcest resource.
    #
    # Eight, from what was read. It was fourteen from 2026-10-22, chosen from
    # what the host could give before anything had run here. Fifteen days of
    # a pull request's jobs, read on 2026-12-04 under their full load, used
    # 4.25 GiB of it at the busiest and under 0.5 for 95% of the time. Read
    # again for whatever runs here next.
    memory = 8192

    disk = 64
  }
}

# One copy per hypervisor that will host a VM. A Proxmox node can only import a
# disk image into its own datastore, so this scales with the node list rather
# than assuming a single box.
#
# A pre-installed disk image, not an installer ISO. The ISO-then-install
# approach - boot from ISO into maintenance mode, apply a config that
# includes machine.install, let that apply trigger the install - is what
# every earlier version of this file used, and Talos's own install process
# reliably corrupted the node's network config the moment it ran (see the
# epoch record's "Blocked" section for the full diagnosis). A disk image
# sidesteps the failure mode entirely: Talos is already installed the moment
# the VM boots, so there is no install-time transition left to corrupt
# anything. talos.tf's config_patches carry no `machine.install` section any
# more - there is nothing left for it to do.
#
# Talos's `qcow2`, which is not compressed, so the hypervisor's API imports it
# as a disk. The `.raw.xz` used until 2026-12-28 could only be imported over
# SSH, by an account as good as root (#741).
#
# Held to a hash we recorded when the version was ordered: the hypervisor
# refuses an image with another one. Talos publishes none without a licence.
#
# Into a storage of the site's own (config/facts/storage-names.json), because
# the right to delete an image is the right to delete everything in its
# storage.
resource "proxmox_download_file" "talos_disk_image" {
  for_each = toset(local.all_vm_hypervisors)

  content_type       = "import"
  datastore_id       = local.image_storage
  node_name          = local.hostnames[each.value]
  url                = module.machine_image.disk_image.url
  checksum           = module.machine_image.disk_image.sha256
  checksum_algorithm = "sha256"

  # The version, the schematic and the hash are in the name.
  #
  # This resource is identified by its datastore path. When the path said only
  # the version, re-minting a schematic produced no plan diff at all, so the
  # new image was never fetched (#97). And the new image is made before the
  # old one goes, so the two need names of their own whatever it is that
  # changed. Prefixes, because a person reads them at a prompt.
  file_name = "talos-${local.talos_version}-${substr(local.schematic_id, 0, 8)}-${substr(module.machine_image.disk_image.sha256, 0, 8)}.qcow2"

  # The size its publisher says is not compared on every plan: what the image
  # is, its hash says.
  overwrite = false
  # An image of this name that the state does not know was left by a run that
  # died. It is downloaded again, and not trusted.
  overwrite_unmanaged = true

  lifecycle {
    create_before_destroy = true
  }
}

# The same Talos release without the overlay extension, for the untrusted zone.
#
# A separate resource rather than a second entry in the one above, because the
# two are pulled for different reasons and onto different sets of hypervisors:
# every hypervisor hosting a cluster node needs the first, and only a
# hypervisor hosting an untrusted machine needs this.
#
# The two images are named apart at the front: the wrong one would put the
# overlay under the machine whose entire purpose is not to have it.
resource "proxmox_download_file" "dmz_disk_image" {
  for_each = toset(local.dmz_hypervisors)

  content_type       = "import"
  datastore_id       = local.image_storage
  node_name          = local.hostnames[each.value]
  url                = module.machine_image.dmz_disk_image.url
  checksum           = module.machine_image.dmz_disk_image.sha256
  checksum_algorithm = "sha256"

  # Everything below for the reasons the image above gives.
  file_name           = "dmz-${local.talos_version}-${substr(local.dmz_schematic_id, 0, 8)}-${substr(module.machine_image.dmz_disk_image.sha256, 0, 8)}.qcow2"
  overwrite           = false
  overwrite_unmanaged = true

  lifecycle {
    create_before_destroy = true
  }
}

# The untrusted zone's own template, and it has to be its own.
#
# A template is built from one image, and the whole point of this zone is that
# its machines run an image without the overlay extension. Cloning the template
# below would put the overlay-carrying image under the machine whose entire
# purpose is not to have it.
#
# Built only on hypervisors that host an untrusted machine, so an estate with no
# untrusted workload has neither the image nor a template for it.
resource "proxmox_virtual_environment_vm" "dmz_template" {
  for_each = toset(local.dmz_hypervisors)

  name      = "${local.site_name}-dmz-template-${local.talos_version_in_a_name}"
  node_name = local.hostnames[each.value]
  pool_id   = proxmox_virtual_environment_pool.templates.pool_id
  tags      = sort([local.talos_version, "schematic-${substr(local.dmz_schematic_id, 0, 8)}", "untrusted"])

  template = true
  started  = false

  boot_order = ["virtio0"]

  cpu {
    cores = 2
    type  = "x86-64-v2-AES"
  }

  memory {
    dedicated = 2048
  }

  network_device {
    bridge = local.net.vnet
    model  = "virtio"
  }

  disk {
    datastore_id = local.datastores[each.value].disks
    file_format  = "raw"
    interface    = "virtio0"
    import_from  = proxmox_download_file.dmz_disk_image[each.key].id
    size         = 8
  }

  operating_system { type = "l26" }

  agent {
    enabled = false
  }

  stop_on_destroy = true

  smbios {
    serial       = "${local.site_name}-dmz-template"
    manufacturer = "Sidero Labs"
    product      = "Talos Linux"
  }

  lifecycle {
    create_before_destroy = true
    replace_triggered_by  = [proxmox_download_file.dmz_disk_image[each.key]]
  }
}

# One template per hypervisor for the Talos the site runs, and the one before
# it only until the new one stands (#741).
#
# Made by the hypervisor's API from the image above, and cloned for every
# machine. Its name and tags say which Talos and which schematic it is. The
# hypervisor picks its number, so two can stand at once: the new one is made
# first, and a site whose new template fails to build still has the old one.
#
# In its pool from the moment it is made, and not added afterwards: a token
# limited to the site's pools can only make a machine inside one (#923).
#
# A machine that stands ignores which template it came from (below), so a new
# template changes no machine. One that is made or replaced takes this one.
resource "proxmox_virtual_environment_vm" "talos_template" {
  for_each = toset(local.all_vm_hypervisors)

  name      = "${local.site_name}-talos-template-${local.talos_version_in_a_name}"
  node_name = local.hostnames[each.value]
  pool_id   = proxmox_virtual_environment_pool.templates.pool_id
  tags      = sort([local.talos_version, "schematic-${substr(local.schematic_id, 0, 8)}", "cluster"])

  template = true
  started  = false

  boot_order = ["virtio0"]

  cpu {
    cores = 4
    type  = "x86-64-v2-AES"
  }

  memory {
    dedicated = 4096
  }

  network_device {
    bridge = local.net.vnet
    model  = "virtio"
  }

  disk {
    datastore_id = local.datastores[each.value].disks
    file_format  = "raw"
    interface    = "virtio0"
    import_from  = proxmox_download_file.talos_disk_image[each.value].id
    size         = 8
  }

  operating_system { type = "l26" }

  agent {
    enabled = false
  }

  # Stop, do not ask.
  #
  # The provider's default is a graceful ACPI shutdown with
  # timeout_shutdown_vm at 1800 seconds, and its own documentation says that
  # when the QEMU agent is disabled "the VM may not be able to shutdown
  # properly, and may need to be forced off", recommending this setting. The
  # agent is disabled here deliberately - Talos will not report ready without
  # the extension in the Factory schematic - so this estate is precisely the
  # configuration that recommendation is written for.
  #
  # Found by a real teardown: five VMs sat in "still destroying" while the
  # provider waited politely for machines that were never going to answer.
  # Thirty minutes each is the documented worst case.
  #
  # The verb decides the manners. A converge is surgical and would want a
  # clean shutdown; a demolish is demolition, and the machines it is stopping
  # are ones it is about to delete. There is nothing on them to lose - that is
  # what makes the whole operation acceptable in the first place.
  stop_on_destroy = true

  smbios {
    serial       = "${local.site_name}-talos-template"
    manufacturer = "Sidero Labs"
    product      = "Talos Linux"
  }

  lifecycle {
    create_before_destroy = true
    # The provider reads import_from when it makes the disk and ignores a
    # change to it, so without this a new image would leave the template on
    # the old bytes. each.key and not each.value: OpenTofu permits no other
    # here.
    replace_triggered_by = [proxmox_download_file.talos_disk_image[each.key]]
  }
}

resource "proxmox_virtual_environment_vm" "talos_cp" {
  # Keyed by host octet, so a node's identity is the machine rather than its
  # position - see the control_plane local in variables.tf.
  for_each  = local.control_plane
  name      = each.value.name
  node_name = local.hostnames[each.value.hypervisor]
  pool_id   = proxmox_virtual_environment_pool.control_plane.pool_id
  vm_id     = each.value.vm_id

  boot_order = ["virtio0"]

  clone {
    vm_id = proxmox_virtual_environment_vm.talos_template[each.value.hypervisor].vm_id
    full  = true
  }

  cpu {
    cores = 4
    type  = "x86-64-v2-AES"
  }

  memory {
    dedicated = 4096
  }

  network_device {
    bridge = local.net.vnet
    model  = "virtio"
  }

  disk {
    datastore_id = local.datastores[each.value.hypervisor].disks
    file_format  = "raw"
    interface    = "virtio0"
    # Grown from the image's native size to the size a real control-plane
    # node needs. Talos grows its state/ephemeral partitions to fill
    # whatever the disk actually offers, so this alone is enough. Every
    # other non-default attribute (datastore_id, file_format) has to be
    # re-specified here too, or the schema defaults silently override the
    # cloned source's values - bpg/proxmox's own documented behavior for
    # modifying a disk inherited from a clone.
    size = 64
  }

  # The storage provisioner's data path, kept off the OS disk on purpose:
  # Talos grows disk 0 to fill with its own state and ephemeral partitions,
  # so a provisioner sharing it has no predictable capacity. talos.tf mounts
  # this one at /var/mnt/storage, which is where OpenEBS hands out volumes.
  disk {
    datastore_id = local.datastores[each.value.hypervisor].disks
    file_format  = "raw"
    interface    = "virtio1"
    size         = 32
  }

  operating_system { type = "l26" }

  agent {
    enabled = false
  }

  smbios {
    serial       = each.value.name
    manufacturer = "Sidero Labs"
    product      = "Talos Linux"
  }

  initialization {
    datastore_id = local.datastores[each.value.hypervisor].disks

    dns {
      servers = local.dns_resolvers
    }

    ip_config {
      ipv4 {
        address = "${each.value.ip}/24"
        gateway = local.node_gateway
      }
    }
  }

  # Which template it was cloned from matters when it is made, and never
  # again: a new Talos reaches a machine that stands by the roll. Without
  # this, every new template would rebuild every machine.
  lifecycle {
    ignore_changes = [clone]
  }
}

# The worker pool.
#
# Deliberately a near-copy of talos_cp rather than a shared module: the two
# differ in memory, in which machine configuration they receive, and in whether
# they hold quorum, and the epoch that turns these into modules is the one this
# is being written for. Sharing them now would mean parameterising a resource
# that is about to move wholesale.
#
# Sized from a measurement rather than a guess. The three control planes use
# about 1.2 GiB of 3.8 GiB each and the largest memory request the scheduler
# could accept anywhere was ~1.9 GiB, which is what killed an integration run
# (#236). 8 GiB leaves roughly 7.2 GiB allocatable after Talos's overhead - the
# number that actually broke, improved about fourfold. See
# docs/epochs/02-abstraction.md.
#
# Uniform on purpose. A pool whose members differ is a pool that cannot be
# drained onto itself: the moment one worker is larger than the others, some
# workload only fits there and the drain that epoch 05 exists to make ordinary
# has nowhere to put it. Sameness costs a little memory and buys fungibility,
# which is the property that makes a pool a pool.
#
# Two, not three. The count was briefly three because the state database is
# three CloudNativePG instances on node-pinned volumes and wanted one per
# machine - and then the database stayed on the control planes, which removed
# that reason without removing the third worker. Recorded because the second
# reason survives and is worth stating on its own: two is the floor for
# tainting the control planes later, since everything that reconciles the
# estate has to land somewhere when a worker is lost.
#
# What a third would be for: a database that does move, or a maxRunners high
# enough that two workers cannot hold the concurrent heavy jobs. Neither is
# true, and the 8 GiB it would take is better left in the budget for the
# untrusted node epoch 03 needs.
resource "proxmox_virtual_environment_vm" "talos_worker" {
  for_each  = local.workers
  name      = each.value.name
  node_name = local.hostnames[each.value.hypervisor]
  pool_id   = proxmox_virtual_environment_pool.workers.pool_id
  vm_id     = each.value.vm_id

  boot_order = ["virtio0"]

  clone {
    vm_id = proxmox_virtual_environment_vm.talos_template[each.value.hypervisor].vm_id
    full  = true
  }

  cpu {
    # Its pool's size: the site's config says it (worker_pools).
    cores = each.value.cores
    type  = "x86-64-v2-AES"
  }

  memory {
    # No `floating`, so no balloon device, so this is a hard allocation.
    #
    # Ballooning a Kubernetes node is a trap worth naming here rather than in a
    # record nobody reads while editing this file: the kubelet computes
    # Allocatable from what it sees at boot and never revisits it, so a node
    # deflated afterwards keeps scheduling against memory that no longer
    # exists. Overcommit belongs inside Kubernetes, where requests and limits
    # describe it and the kubelet can act on it.
    #
    # Its pool's size, from the site's config (worker_pools). How much a
    # worker is given was 10 GiB when the game server's 8Gi request had to
    # fit on one, then 8 when two each were lent to the untrusted worker
    # (2026-10-22); the config says what it is now, and why is in its
    # epoch's record.
    dedicated = each.value.memory_mib
  }

  network_device {
    bridge = local.net.vnet
    model  = "virtio"
  }

  disk {
    datastore_id = local.datastores[each.value.hypervisor].disks
    file_format  = "raw"
    interface    = "virtio0"
    size         = 64
  }

  # The provisioner's data path, same as the control plane's. This is also
  # where a persistent CI tool cache would live - the reason epoch 01 wanted a
  # worker before moving the pull request lanes here at all.
  disk {
    datastore_id = local.datastores[each.value.hypervisor].disks
    file_format  = "raw"
    interface    = "virtio1"
    size         = 32
  }

  operating_system { type = "l26" }

  agent {
    enabled = false
  }

  smbios {
    serial       = each.value.name
    manufacturer = "Sidero Labs"
    product      = "Talos Linux"
  }

  initialization {
    datastore_id = local.datastores[each.value.hypervisor].disks

    dns {
      servers = local.dns_resolvers
    }

    ip_config {
      ipv4 {
        address = "${each.value.ip}/24"
        gateway = local.node_gateway
      }
    }
  }

  # A new size reaches a worker when the worker is replaced, never by
  # restarting it where it stands: the way a cloud's launch template and
  # Cluster API's machine templates work. Changing a pool's size changes no
  # running machine, and workers_behind_their_pool names each one still at
  # its old size until the roll replaces it, one at a time (epoch 05, "Worker
  # pools"). Without this, a pool's new size restarted every worker in it at
  # once, which is what took the site down on 2026-10-22 (#799).
  #
  # And its template, for the reason the control planes ignore theirs.
  lifecycle {
    ignore_changes = [clone, cpu, memory]
  }
}

# The untrusted zone's machines.
#
# On its zone's vnet rather than the node one - that is the L2 separation the
# zone is for, and it is why this cannot simply be another worker with a taint.
resource "proxmox_virtual_environment_vm" "dmz" {
  for_each = local.dmz

  # After the workers, so that when this machine grows on memory they are
  # lending it, they have given it back first. Applied in the other order,
  # the hypervisor would for a while hold more than it has.
  depends_on = [proxmox_virtual_environment_vm.talos_worker]

  name      = each.value.name
  node_name = local.hostnames[each.value.hypervisor]
  pool_id   = proxmox_virtual_environment_pool.untrusted.pool_id
  vm_id     = each.value.vm_id

  boot_order = ["virtio0"]

  clone {
    vm_id = proxmox_virtual_environment_vm.dmz_template[each.value.hypervisor].vm_id
    full  = true
  }

  cpu {
    cores = local.dmz_machine.cores
    type  = "x86-64-v2-AES"
  }

  memory {
    dedicated = local.dmz_machine.memory
  }

  network_device {
    bridge = local.dmz_zones[each.value.zone].vnet
    model  = "virtio"
  }

  disk {
    datastore_id = local.datastores[each.value.hypervisor].disks
    file_format  = "raw"
    interface    = "virtio0"
    size         = local.dmz_machine.disk
  }

  # The provisioner's data path, off the OS disk for the same reason as every
  # other node: Talos grows disk 0 to fill with its own partitions, so a
  # provisioner sharing it has no predictable capacity.
  #
  # This is where the workload's state lives, and it does NOT survive a
  # rebuild - see #330. Anything that must outlive one belongs in object
  # storage, not here.
  disk {
    datastore_id = local.datastores[each.value.hypervisor].disks
    file_format  = "raw"
    interface    = "virtio1"
    size         = 32
  }

  operating_system { type = "l26" }

  agent {
    enabled = false
  }

  stop_on_destroy = true

  smbios {
    serial       = each.value.name
    manufacturer = "Sidero Labs"
    product      = "Talos Linux"
  }

  # The machine's address before it has a configuration, which is how the
  # configuration reaches it. Every other machine had this and a zone's did
  # not: the first one built came up with no address on a network that
  # hands none out, and the converge waited for an API nothing could reach.
  # On the zone's own subnet, through the zone's own gateway.
  initialization {
    datastore_id = local.datastores[each.value.hypervisor].disks

    dns {
      servers = local.dns_resolvers
    }

    ip_config {
      ipv4 {
        address = "${each.value.ip}/24"
        gateway = local.dmz_zones[each.value.zone].gateway
      }
    }
  }
  # A zone's machine is never changed where it stands: any change to what it
  # is configured with, its size included, builds another. It runs what
  # nobody here wrote, so a new configuration starts on a machine that has
  # run nothing.
  #
  # A new template alone is not such a change, as for the control planes. The
  # machine built next is cloned from it.
  lifecycle {
    ignore_changes       = [clone]
    replace_triggered_by = [terraform_data.dmz_configuration[each.key]]
  }
}

# What a zone's machine is configured with, as one value that changes when
# any of it does: what Talos is given, and what the hypervisor gives it.
resource "terraform_data" "dmz_configuration" {
  for_each = local.dmz
  input = sha256(jsonencode({
    talos   = data.talos_machine_configuration.dmz[each.key].machine_configuration
    machine = local.dmz_machine
  }))
}
