# Every machine config patch that a control plane and a worker both need.
#
# Extracted rather than written twice. These five documents carry most of the
# knowledge in this file - that the modern multi-document types are the ones
# that actually take effect, that HostnameConfig needs auto="off" rather than
# false, that UserVolumeConfig is rejected without a size bound - and a second
# copy is a second place for that to be relearned. The only thing a control
# plane adds is the cluster-level patch below; everything about being on the
# network, on the overlay and having a data disk is identical.
locals {
  # Safe to merge because the host-octet bands do not overlap: control planes
  # are 100+ and workers 200+, and registry.tf refuses a collision rather than
  # letting one silently win here.
  all_machines = merge(local.control_plane, local.workers)

  # Every machine the site has, a zone's among them, with the two things
  # that differ for a zone's: the gateway of the subnet it is on, and that
  # it is kept off the overlay.
  #
  # A zone's machine was configured from a list of its own, written beside
  # this one, and the two parted: it was given no hostname, no place for
  # volumes and none of the labels that say where it is, because each was
  # added to the other list after the zone's was written. It is one list
  # now, so that what a machine needs to be a machine is given to every
  # kind there is and to the next kind too.
  every_machine = merge(
    { for k, v in local.all_machines : k => { name = v.name, ip = v.ip, hypervisor = v.hypervisor, gateway = local.node_gateway, on_overlay = true } },
    { for k, v in local.dmz : k => { name = v.name, ip = v.ip, hypervisor = v.hypervisor, gateway = local.dmz_zones[v.zone].gateway, on_overlay = false } },
  )

  # An untrusted zone's machine differs from every other in two ways, and
  # they are the point.
  #
  # No overlay patch. The extension is absent from the image, so configuring it
  # would fail anyway - but the reason it is absent is that the tailnet policy
  # is still the default allow-all, and a node on the mesh reaches the
  # hypervisor, the workstation and every other site. This is the layer that
  # answers what the machine itself can reach.
  #
  # Its own gateway, because it is in its own subnet rather than a band of the
  # node one.
  # The keys a zone's machine is known by, written once for every language
  # that names them.
  untrusted_zone = jsondecode(file("${path.module}/../../../config/facts/untrusted-zone.json"))

  # Every listener a control plane opens off the node, written once for the
  # machines and for the tier that dials them.
  control_plane_listeners = jsondecode(file("${path.module}/../../../config/facts/control-plane-listeners.json")).opened

  # How a zone's machine is kept for its zone: the taint that keeps other
  # work off it, and the label the work meant for it selects. Said once,
  # under one key, so the two cannot name different zones.
  dmz_dedication = {
    for k, v in local.dmz : k => {
      # Put on when the machine first joins. The zone's own stays.
      taint = join(",", [
        "${local.untrusted_zone.key}=${v.zone}:NoSchedule",
      ])
      labels = { (local.untrusted_zone.key) = v.zone }
    }
  }

  # What a zone's machine is given on top of what every machine is: the
  # taint and the label, and nothing else. Everything else about it is
  # machine_patches below, the one list every machine is configured from.
  dmz_dedication_patches = {
    for k, v in local.dmz : k => [
      # The taint, and why it is a kubelet argument rather than machine.nodeTaints.
      #
      # A worker cannot taint itself. NodeRestriction refuses a kubelet
      # modifying taints on its own Node object - "is not allowed to modify
      # taints" - and it is on by default in Talos and cannot be turned off.
      # machine.nodeTaints would therefore apply cleanly, report nothing, and
      # leave the node schedulable, which is the exact shape of failure this
      # zone cannot have: the taint is what makes the dedication enforced
      # rather than conventional.
      #
      # --register-with-taints is applied when the kubelet CREATES the Node
      # object, which NodeRestriction permits - the restriction is on updating
      # one afterwards.
      #
      # Talos v1.14 moved the node's taints to KubeNodeConfig, and that does
      # not change this: its own documentation says a worker may not modify
      # its taints under NodeRestriction, the same refusal as before. So it
      # stays a kubelet argument, in KubeletConfig, where 1.14 moved the
      # kubelet's settings; v1.14 refuses `machine.kubelet` beside it.
      yamlencode({
        apiVersion = "v1alpha1"
        kind       = "KubeletConfig"
        extraArgs = {
          "register-with-taints" = local.dmz_dedication[k].taint
        }
      }),

      # And a label saying the same thing, because the taint only keeps work
      # off. Work meant for the zone tolerates the taint, and a toleration
      # lets a pod onto this machine without sending it there: with nothing
      # to select on it could as well land on a machine the estate trusts,
      # which is the one place untrusted work must not run. The label is
      # what such work selects, so it is held here and nowhere else.
      #
      # A label a machine gives itself is safe to select on in this
      # direction. A machine that lied and claimed the zone would attract
      # only work that was already meant for an untrusted machine.
      yamlencode({
        apiVersion = "v1alpha1"
        kind       = "KubeNodeConfig"
        labels     = local.dmz_dedication[k].labels
      }),
    ]
  }

  # How each kind of machine sheds load, declared rather than left at the
  # kubelet's defaults (docs/epochs/05-node-lifecycle.md, criterion 16).
  #
  # `system` is what a machine holds back from pods for itself: its operating
  # system's services, the container runtime and the kubelet. Read off the
  # site, 2026-10-15, as each machine's memory in use outside pods over the
  # week before, at its 99th percentile, and rounded up to the next 64 MiB
  # for its kind: control planes 957-1048 MiB, workers 934-1049 MiB, the
  # untrusted worker 885 MiB. The defaults it replaces were 512 MiB for a
  # control plane and 384 MiB for any other, about half of what was in use,
  # so pods were promised memory the machines were already using. The
  # reading is the machine's in use less its pods' working set, which count
  # file cache a little differently; it is near, not exact.
  #
  # Below `soft` free, the kubelet puts off work that is over its
  # reservation, which on a site run full is batch work, after `grace`;
  # below `hard`, at once. Kubernetes' own floor of 100 MiB is kept.
  held_back = {
    control_plane = { system = "1088Mi", soft = "256Mi", grace = "30s", hard = "100Mi" }
    worker        = { system = "1088Mi", soft = "256Mi", grace = "30s", hard = "100Mi" }
    untrusted     = { system = "896Mi", soft = "256Mi", grace = "30s", hard = "100Mi" }
  }
  kind_of_machine = merge(
    { for k in keys(local.control_plane) : k => "control_plane" },
    { for k in keys(local.workers) : k => "worker" },
    { for k in keys(local.dmz) : k => "untrusted" },
  )

  # The image the estate's own runners start from, and who has to have signed
  # it: the workflow that builds it, on main (epoch 18).
  runner_image = jsondecode(file("${path.module}/../../../config/facts/runner-image.json"))

  machine_patches = {
    for k, v in local.every_machine : k => concat([
      # The kubelet's settings, in the document Talos v1.14 keeps them in.
      # v1.14 refuses a configuration that also sets `machine.kubelet`, and
      # its generator already writes this document, so this is merged into
      # it.
      yamlencode({
        apiVersion = "v1alpha1"
        kind       = "KubeletConfig"
        config = {
          systemReserved          = { memory = local.held_back[local.kind_of_machine[k]].system }
          evictionHard            = { "memory.available" = local.held_back[local.kind_of_machine[k]].hard }
          evictionSoft            = { "memory.available" = local.held_back[local.kind_of_machine[k]].soft }
          evictionSoftGracePeriod = { "memory.available" = local.held_back[local.kind_of_machine[k]].grace }
          # The kubelet asks the cluster to sign its serving certificate
          # rather than signing its own, so whatever connects to it can
          # check who answers. The kubelet certificate approver
          # (cloud-controllers.tf) approves each request.
          serverTLSBootstrap = true
        }
      }),
      # A cloud controller says where the machine is (cloud-controllers.tf).
      # Every kubelet starts with an external cloud provider, so its Node
      # waits, tainted, until the machines' controller has set its provider
      # ID, its region (the site) and its zone (the hypervisor it is on, as
      # the hypervisor itself says). The storage driver reads both labels.
      # They were written here by hand, from the machine's place in the
      # config, until the site0 rebuild (#1073).
      yamlencode({
        cluster = {
          externalCloudProvider = {
            enabled = true
          }
        }
      }),
      yamlencode({
        apiVersion = "v1alpha1"
        kind       = "LinkConfig"
        name       = "eth0"
        addresses  = [{ address = "${v.ip}/24" }]
        # destination omitted: a default route is created for the gateway's
        # address family when none is specified (RouteConfig's own doc
        # comment, same source file as LinkConfig).
        routes = [{ gateway = v.gateway }]
      }),
      yamlencode({
        apiVersion  = "v1alpha1"
        kind        = "ResolverConfig"
        nameservers = [for server in local.dns_resolvers : { address = server }]
      }),
      # The installer of the image the machine was built from. Nothing is
      # installed by this. It is read by what upgrades the machine: Tuppr
      # works its installer out from here, and writes the new one back (#1520).
      # Left to Talos's generator it is the one for bare metal, without our
      # extensions, and a worker that was given that came back as another kind
      # of machine (#1508). The disk is named too, because naming the image
      # alone takes away the one the generator names.
      yamlencode({
        apiVersion = "v1alpha1"
        kind       = "UnattendedInstallConfig"
        installer = {
          image = local.kind_of_machine[k] == "untrusted" ? module.machine_image.dmz_installer_image : module.machine_image.installer_image
        }
        provisioning = { diskSelector = { match = "system_disk" } }
      }),
      # KubePrism, declared rather than assumed.
      #
      # Talos enables this by default, which is exactly why it is written down.
      # With kube-proxy disabled, every Cilium agent reaches the API server
      # through it: there is no ClusterIP to use, because nothing implements
      # ClusterIP until Cilium is the thing implementing it.
      #
      # The alternative address is the cluster endpoint, and this estate
      # hardcodes that to one control plane (#316). Pointing every agent there
      # would promote a known API single point of failure into a pod-network
      # one - lose that machine and no node has working networking. KubePrism
      # is a local TCP load balancer across all control-plane endpoints, health
      # filtered, so it declines to inherit that.
      #
      # The port is repeated in modules/infrastructure/cluster/cni/cilium-values.yaml as k8sServicePort.
      # Both halves have to move together.
      #
      # In Talos v1.14 the document is the switch: KubePrism runs while a
      # KubePrismConfig is present, and is turned off by deleting it.
      yamlencode({
        apiVersion = "v1alpha1"
        kind       = "KubePrismConfig"
        port       = 7445
      }),
      # A runner image main did not sign is not pulled (epoch 18).
      #
      # This one image and no other. Talos needs Sigstore's list of trusted
      # signers to check a signature, and fetches it at every boot, so an
      # image the site needs to come back up must never be under a rule here:
      # an outage at Sigstore would keep the site down. An image no rule
      # matches is pulled unchecked, which is Talos's default, so a rule that
      # names the wrong image checks nothing and says nothing.
      # policy/conftest/rules/plan_runner_image_signed holds the name to the
      # one the runners start from. How deploys go on while Sigstore is down
      # is in docs/state-and-secret-rotation.md.
      yamlencode({
        apiVersion = "v1alpha1"
        kind       = "ImageVerificationConfig"
        rules = [{
          image = local.runner_image.image
          keyless = {
            issuer  = local.runner_image.issuer
            subject = local.runner_image.signer
          }
        }]
      }),
      # Join the node to the overlay.
      #
      # This is how the cluster reaches the hypervisor at all. The node subnet
      # lives in an EVPN VRF, and a VRF cannot deliver to a local address in
      # another VRF - the hypervisor's management address is the host itself, and
      # delivery is decided by which VRF the listening socket is bound to, so no
      # amount of routing makes it reachable from a pod. As a tailnet peer the
      # node reaches it directly, and the tailnet ACL rather than a subnet decides
      # what it may touch.
      #
      # The extension comes from the schematic; this only configures it. Both
      # halves have to move together, which is why the schematic id and this
      # patch are in the same change.
      ], v.on_overlay ? [yamlencode({
        apiVersion = "v1alpha1"
        kind       = "ExtensionServiceConfig"
        name       = "tailscale"
        environment = [
          "TS_AUTHKEY=${tailscale_tailnet_key.nodes.key}",
          # Tagged, not user-owned: a tagged device does not expire, so a node
          # does not silently drop off the tailnet 90 days after it was built.
          "TS_EXTRA_ARGS=--advertise-tags=${local.overlay_node_tag}",
          # Nodes consume routes; they never advertise any. The hypervisor is
          # the subnet router for this site and giving a node that job as well
          # would put two advertisers on one prefix.
          "TS_ROUTES=",
        ]
      })] : [], [
      # The generator already emits a HostnameConfig document itself, with
      # `auto: stable` set, and config_patches merge field-by-field rather
      # than replacing the whole document - so adding `hostname` alone left
      # both fields set. Per the actual validation in
      # pkg/machinery/config/types/network/hostname.go (siderolabs/talos,
      # this pinned tag), the two are not really mutually exclusive: the
      # check only fires when auto is anything other than exactly "off".
      # `auto = false` (an earlier attempt) isn't a valid enum member at all -
      # the only accepted values are "stable" and "off".
      yamlencode({
        apiVersion = "v1alpha1"
        kind       = "HostnameConfig"
        auto       = "off"
        hostname   = v.name
      }),
      # the storage provisioner's own data path (see compute.tf's second disk on each node).
      # !system_disk is Talos's documented selector for "whichever disk this
      # node did not boot from" - confirmed from pkg/machinery/cel/celenv
      # (this pinned tag) rather than matching on a specific size or device
      # path, which would break the moment a disk is resized or reordered.
      # UserVolumeConfig always mounts at /var/mnt/<name>, so this lands at
      # /var/mnt/storage with no separate mount path to configure.
      yamlencode({
        apiVersion = "v1alpha1"
        kind       = "UserVolumeConfig"
        name       = "storage"
        provisioning = {
          diskSelector = {
            match = "!system_disk"
          }
          # Talos's apiserver rejects a UserVolumeConfig with neither bound
          # set ("min size or max size is required") - the provider's own
          # example omits both, so this was only caught by a real apply, not
          # by anything client-side. minSize is set low on purpose: it only
          # needs to comfortably undershoot the dedicated 32Gi disk in
          # compute.tf, not describe it exactly. grow claims the rest of the
          # disk rather than stopping at the minimum.
          minSize = "1GiB"
          grow    = true
        }
        filesystem = {
          type = "xfs"
        }
      })
      ], [
      # Each image the machine names already, as it is (var.running). In the
      # middle of an upgrade they differ from machine to machine, and from one
      # part of a control plane to the next.
      for kind, image in try(var.running.images[k], {}) : yamlencode({
        apiVersion = "v1alpha1"
        kind       = kind
        image      = image
      })
    ], try(local.dmz_dedication_patches[k], []))
  }
}

resource "talos_machine_secrets" "this" {
  talos_version = local.talos_version
}

data "talos_machine_configuration" "controlplane" {
  for_each           = local.control_plane
  cluster_name       = local.cluster_name
  machine_type       = "controlplane"
  cluster_endpoint   = "https://${local.node_ips[0]}:6443"
  machine_secrets    = talos_machine_secrets.this.machine_secrets
  kubernetes_version = local.configured_kubernetes
  # The version the machines run, said rather than left to the provider. Left
  # out, the provider generates for the Talos it was built on, so the root's
  # provider moving ahead of a site's release changed every machine's
  # configuration and replaced the zone's machine (#1101).
  #
  # The version they run, and not the one the release is for: it decides the
  # form of the documents, and a machine refuses one newer than itself.
  talos_version = local.configured_talos

  # Every network-related concern here uses the modern multi-document config
  # types (HostnameConfig / LinkConfig / ResolverConfig), not the monolithic
  # `machine.network.*` fields. Confirmed directly from source
  # (pkg/machinery/config/types/v1alpha1/v1alpha1_types.go, this pinned tag):
  # "NetworkConfig represents the machine's networking config values. //
  # Deprecated: all fields in NetworkConfig are deprecated, use corresponding
  # multi-doc config types instead." An earlier version of this file used the
  # deprecated fields for addressing and nameservers - they produced no error
  # anywhere in the pipeline, generation or apply, but the address never
  # actually took effect on the node.
  #
  # No install settings of ours, on purpose. compute.tf builds these VMs
  # from a pre-installed Talos disk image rather than an installer ISO -
  # Talos's own install process reliably corrupted the node's network config
  # the moment it ran (full diagnosis in the epoch record's "Blocked"
  # section). There is nothing left for install to do here: a machine that is
  # installed already does not install again. Its installer is named all the
  # same (machine_patches), for what upgrades it later.
  #
  # The configuration is the one Talos v1.14 writes, named by
  # talos_version: each concern in a document of its own, and a v1alpha1
  # field beside the document that replaced it is refused when the machine
  # validates it. So every patch here is in the documents' form.
  config_patches = concat(local.control_plane_patches, local.machine_patches[each.key])

  # Held on what was generated and not on what was asked for, and before any
  # machine is sent it: a patch written here later could name an image too, and
  # the last one wins.
  lifecycle {
    postcondition {
      condition = alltrue([
        for kind, image in try(var.running.images[each.key], {}) : contains([
          for document in split("\n---\n", self.machine_configuration) :
          try(yamldecode(document).image, "") if try(yamldecode(document).kind, "") == kind
        ], image)
      ])
      error_message = "the configuration for machine ${each.key} names another version than the machine runs, so sending it would move the machine. Only Tuppr moves a machine (#1520)"
    }
  }
}

locals {
  # What a control plane is given on top of what every machine is
  # (machine_patches).
  control_plane_patches = concat([
    # Kept true deliberately, even now that workers exist.
    #
    # Tainting the control planes in the same change that adds workers would
    # have CloudNativePG try to reschedule the state database onto them, and
    # its OpenEBS Local PV Hostpath volumes are pinned to the nodes whose
    # directories hold them - the data would not follow. See
    # docs/epochs/02-abstraction.md, "Do not taint the control planes in the
    # change that adds workers". CI is pointed at the workers with a
    # nodeSelector instead, which moves the work without moving anything that
    # has state underneath it.
    #
    # In Talos v1.14 a control plane's taint and labels are its
    # KubeNodeConfig, which the generator writes with the control-plane
    # taint in it. A patch merges into a map and cannot take a key out, so
    # the generated document is deleted and written again with the same
    # labels and no taint: what `allowSchedulingOnControlPlanes` did before.
    yamlencode({
      apiVersion = "v1alpha1"
      kind       = "KubeNodeConfig"
      "$patch"   = "delete"
    }),
    yamlencode({
      apiVersion = "v1alpha1"
      kind       = "KubeNodeConfig"
      nodeIP     = {}
      labels = {
        "node-role.kubernetes.io/control-plane"                   = ""
        "node.kubernetes.io/exclude-from-external-load-balancers" = ""
      }
    }),

    # Talos ships Flannel and kube-proxy; this estate runs neither.
    #
    # Both settings are one decision rather than two. Flannel implements no
    # NetworkPolicy controller at all - a policy is accepted, stored, and never
    # evaluated - which is the whole reason for the move, and Cilium is
    # rendered with kubeProxyReplacement so leaving kube-proxy running would
    # put two things on every node programming service routing.
    #
    # The cost is that no node reaches Ready until something installs a CNI.
    # cilium.tf does that between bootstrap and the health gate; see
    # docs/epochs/03-workload.md for why it cannot arrive through Flux.
    #
    # Cluster-level, so it is set once on the control plane's config. A worker
    # repeating it would be a second declaration of one fact. In Talos v1.14
    # Flannel is its own document, which the generator writes and which is
    # deleted to turn it off, and kube-proxy's document says whether it runs.
    yamlencode({
      apiVersion = "v1alpha1"
      kind       = "KubeFlannelCNIConfig"
      "$patch"   = "delete"
    }),
    yamlencode({
      apiVersion = "v1alpha1"
      kind       = "KubeProxyConfig"
      enabled    = false
    }),

    # The control plane's own components, made scrapeable.
    #
    # Talos binds the scheduler and the controller-manager to 127.0.0.1, and
    # leaves etcd's metrics listener off entirely, so Prometheus could watch
    # every workload in the cluster and nothing that schedules them: no
    # leader-election state, no work-queue depth, no etcd health at all
    # (docs/epochs/04-observability.md).
    #
    # WHAT EACH ONE EXPOSES, BECAUSE THEY ARE NOT THE SAME.
    #
    # The scheduler and the controller-manager serve metrics over TLS and
    # delegate authentication and authorization to the API server, so binding
    # them to the node exposes an endpoint that still refuses anyone without a
    # token bearing `get` on /metrics. Prometheus's service account has it;
    # nothing else on the network does.
    #
    # etcd's metrics listener has NO authentication - that is what makes it a
    # separate listener from the client port. It serves /metrics and /health
    # only: no keys, no values, no way to write. So what binding it costs is
    # that anything able to reach port 2381 on a control-plane node learns
    # cluster health and sizes. The client port, which does hold the estate's
    # data, is untouched and still refuses everything without a certificate.
    # Narrowing 2381 to the cluster's own ranges needs Talos ingress firewall
    # rules, which is a larger change and is filed rather than bundled (#468).
    #
    # Which components, and where each listens, is the fact
    # config/facts/control-plane-listeners.json, which the integration tier
    # dials from too. etcd's is the advertised metrics listener: Talos
    # defaults it to http://127.0.0.1:2381, which nothing off the node can
    # reach.
    #
    # etcd's arguments are still in the v1alpha1 document; the scheduler's
    # and the controller-manager's moved to documents of their own in Talos
    # v1.14, named for each component here.
    ], [for l in local.control_plane_listeners : l.component == "etcd" ? yamlencode({
      cluster = { etcd = { extraArgs = { (l.argument) = l.value } } }
      }) : yamlencode({
      apiVersion = "v1alpha1"
      kind       = local.control_plane_component_kind[l.component]
      extraArgs  = { (l.argument) = l.value }
    })], [

    local.cluster_network_patch,

    # The API server checks a kubelet's certificate against the cluster's own
    # authority, which signs it (serverTLSBootstrap, above). Kubernetes
    # checks nothing by default, so `kubectl logs`, `exec` and
    # `port-forward` would talk to whatever answered on a machine's address.
    # The path is where Talos keeps that authority for the API server
    # (pkg/machinery/constants, KubernetesAPIServerSecretsDir, v1.13.9).
    yamlencode({
      apiVersion = "v1alpha1"
      kind       = "KubeAPIServerConfig"
      extraArgs = {
        "kubelet-certificate-authority" = "/system/secrets/kubernetes/kube-apiserver/ca.crt"
      }
    }),

    # Who Talos gives a key to its API. Two programs: the kubelet certificate
    # approver reads it, from the system's namespace, and Tuppr upgrades the
    # machines, which takes everything there is, from its own (#1520). Served
    # by the control planes, so set on theirs.
    #
    # Talos keeps the roles and the namespaces as two lists and does not join
    # them, so by this alone either namespace may be given either role. Which
    # program gets which is the rule undeclared-talos-keys
    # (infrastructure/controllers), and Tuppr's is made only for the length of
    # an upgrade.
    #
    # The document is the switch in Talos v1.14: access is on while it is
    # present.
    yamlencode({
      apiVersion                  = "v1alpha1"
      kind                        = "KubeTalosAPIAccessConfig"
      allowedRoles                = ["os:reader", "os:admin"]
      allowedKubernetesNamespaces = ["kube-system", "tuppr"]
    }),

    # Flux, created once (#963). Talos applies a cluster's inline manifests
    # after bootstrap: namespaces, then custom resource definitions, then the
    # rest, setting aside a kind not yet defined and trying it again. It skips
    # any object that already exists and never updates or deletes one, so this
    # is a create-once install with nothing of ours doing it. Flux's own path
    # holds the same objects, so from its first reconcile Flux manages them.
    #
    # On this data source, whose output the provider marks sensitive, so a
    # Flux upgrade shows in a plan as one changed configuration per control
    # plane rather than as the manifest. Read in Talos v1.13.9's
    # manifest_apply.go, and unchanged in v1.14.7's; epoch 06 records the
    # design. In v1.13.9 a change to `.cluster` applied with no reboot
    # (CanApplyImmediate). The manifests are their own document from v1.14,
    # and whether a change to it does the same is not yet read: it matters
    # to a Flux upgrade on a running site, not to a build.
    yamlencode({
      apiVersion = "v1alpha1"
      kind       = "KubeInlineManifestConfig"
      name       = "flux-components"
      manifest   = file(local.flux_components)
    }),
    yamlencode({
      apiVersion = "v1alpha1"
      kind       = "KubeInlineManifestConfig"
      name       = "flux-sync"
      manifest   = file(replace(local.flux_site_syncs, "*", var.site))
    }),
  ])
}

locals {
  # Flux's components: the one rendered file Flux reconciles too, without its
  # namespace (`task render-flux-digests`). OpenTofu's platform root creates
  # the namespace and the secrets in it, so Talos must not create it too; it
  # retries the rest until the namespace exists.
  flux_components = "${path.module}/../../../infrastructure/flux-system/gotk-components.yaml"

  # Each site's sync, which points its Flux at the site's own directory.
  # Written as every site's, so the release holds them all
  # (homelab/details/platform); the site's own is picked by name, and a site
  # whose directory has none fails here, at plan, rather than at a build.
  flux_site_syncs = "${path.module}/../../../clusters/*/flux-system/gotk-sync.yaml"
}

# The cluster's network, in every machine's config - control plane, worker and
# untrusted alike.
#
# It was on the control planes' alone, as a fact about the cluster. But each
# machine's kubelet reads it too: the address pods are told to ask for DNS is
# the tenth of the machine's own serviceSubnets. With the patch missing, the
# workers took Talos's default range and sent every pod to 10.96.0.10, while
# cluster DNS answered at the site's own 10.196.40.10 - harmless while the
# declared ranges equalled the defaults, and total the moment each site got its
# own (#578). Flux on a worker could resolve nothing, and the build stopped.
locals {
  cluster_network_patch = yamlencode({
    apiVersion = "v1alpha1"
    kind       = "KubeNetworkConfig"
    # The site's own ranges, from the address plan - see variables.tf for
    # why they are the estate's largest address commitment (#240).
    podSubnets     = [local.pod_cidr]
    serviceSubnets = [local.service_cidr]
  })

  # The document each control-plane component other than etcd takes its
  # arguments in, from Talos v1.14, by the component's name in
  # config/facts/control-plane-listeners.json.
  control_plane_component_kind = {
    scheduler         = "KubeSchedulerConfig"
    controllerManager = "KubeControllerManagerConfig"
  }
}

resource "talos_machine_configuration_apply" "control_plane" {
  for_each             = local.control_plane
  depends_on           = [proxmox_virtual_environment_vm.talos_cp]
  client_configuration = talos_machine_secrets.this.client_configuration

  machine_configuration_input = data.talos_machine_configuration.controlplane[each.key].machine_configuration
  node                        = each.value.ip
}

data "talos_machine_configuration" "worker" {
  for_each           = local.workers
  cluster_name       = local.cluster_name
  machine_type       = "worker"
  cluster_endpoint   = "https://${local.node_ips[0]}:6443"
  machine_secrets    = talos_machine_secrets.this.machine_secrets
  kubernetes_version = local.configured_kubernetes
  talos_version      = local.configured_talos

  # The cluster's network, as every machine's kubelet needs it (#578), and
  # none of the control planes' own patches, which only a control plane reads.
  config_patches = concat([local.cluster_network_patch], local.machine_patches[each.key])

  # As the control planes are held.
  lifecycle {
    postcondition {
      condition = alltrue([
        for kind, image in try(var.running.images[each.key], {}) : contains([
          for document in split("\n---\n", self.machine_configuration) :
          try(yamldecode(document).image, "") if try(yamldecode(document).kind, "") == kind
        ], image)
      ])
      error_message = "the configuration for machine ${each.key} names another version than the machine runs, so sending it would move the machine. Only Tuppr moves a machine (#1520)"
    }
  }
}

resource "talos_machine_configuration_apply" "worker" {
  for_each             = local.workers
  depends_on           = [proxmox_virtual_environment_vm.talos_worker]
  client_configuration = talos_machine_secrets.this.client_configuration

  machine_configuration_input = data.talos_machine_configuration.worker[each.key].machine_configuration
  node                        = each.value.ip
}

# The untrusted zone's machines.
#
# Workers, because that is what they are: a tainted machine that runs one
# workload is still a cluster member, and making it anything else would mean a
# second operating system and a second provisioning path for one node.
#
# What makes it untrusted is not its machine_type. It is the image without the
# overlay extension, the subnet of its own, and the taint below - the three
# layers docs/epochs/03-workload.md audits an escape against.
data "talos_machine_configuration" "dmz" {
  for_each           = local.dmz
  cluster_name       = local.cluster_name
  machine_type       = "worker"
  cluster_endpoint   = "https://${local.node_ips[0]}:6443"
  machine_secrets    = talos_machine_secrets.this.machine_secrets
  kubernetes_version = local.configured_kubernetes
  talos_version      = local.configured_talos

  # The one list every machine is configured from, which for a zone's
  # machine leaves the overlay out and adds its taint and its label. The
  # cluster's network as every machine's kubelet needs it (#578).
  config_patches = concat([local.cluster_network_patch], local.machine_patches[each.key])

  # As the control planes are held.
  lifecycle {
    postcondition {
      condition = alltrue([
        for kind, image in try(var.running.images[each.key], {}) : contains([
          for document in split("\n---\n", self.machine_configuration) :
          try(yamldecode(document).image, "") if try(yamldecode(document).kind, "") == kind
        ], image)
      ])
      error_message = "the configuration for machine ${each.key} names another version than the machine runs, so sending it would move the machine. Only Tuppr moves a machine (#1520)"
    }
  }
}

resource "talos_machine_configuration_apply" "dmz" {
  for_each             = local.dmz
  depends_on           = [proxmox_virtual_environment_vm.dmz]
  client_configuration = talos_machine_secrets.this.client_configuration

  machine_configuration_input = data.talos_machine_configuration.dmz[each.key].machine_configuration
  node                        = each.value.ip
  # A machine that was built again is a machine with no configuration,
  # whether or not the configuration changed.
  lifecycle {
    replace_triggered_by = [terraform_data.dmz_machine[each.key]]
  }
}

# Which building of a zone's machine this is, by the network address the
# hypervisor gave it: each new machine is given a new one. Kept in the state,
# because the converge builds the machine in one apply and configures it in a
# later one, and that one sees no change to a machine already built. It
# planned the configuration as already sent, and the machine waited for one
# and never joined.
resource "terraform_data" "dmz_machine" {
  for_each = local.dmz
  input    = proxmox_virtual_environment_vm.dmz[each.key].network_device[0].mac_address
}

resource "talos_machine_bootstrap" "this" {
  depends_on           = [talos_machine_configuration_apply.control_plane]
  client_configuration = talos_machine_secrets.this.client_configuration
  node                 = local.node_ips[0]
}

resource "talos_cluster_kubeconfig" "this" {
  depends_on           = [talos_machine_bootstrap.this]
  client_configuration = talos_machine_secrets.this.client_configuration
  node                 = local.node_ips[0]
}

# The credential the operator actually holds, so it carries the estate rather
# than requiring the operator to.
#
# `endpoints` is every control plane, not the first one. An endpoint is what
# talosctl connects *to*, and it proxies to whichever node is being targeted -
# so naming one machine made the whole credential useless at exactly the moment
# that machine was the one being diagnosed. Three means it survives losing any
# one of them, which is the case a diagnostic exists for.
#
# `nodes` is what talosctl operates *on*, and setting it is the whole of #235:
# the provider leaves it empty, so every node-targeted command refused on first
# use with "nodes are not set for the command" and had to be re-run with an
# explicit -n. Node addresses are exactly what this repository keeps in the
# vault so the config shows the estate's shape without revealing it, so making
# the operator supply one puts back the piece the design took out.
#
# Control planes rather than every machine, deliberately. The commands this
# credential exists for are the quorum ones - `talosctl etcd status`,
# `talosctl health` - and those are meaningless on a worker: a default that
# included workers would answer three times and error twice, every time. A
# worker is still reachable with an explicit -n, which is the rarer case and
# the one where naming a specific machine is the point.
data "talos_client_configuration" "this" {
  cluster_name         = local.cluster_name
  client_configuration = talos_machine_secrets.this.client_configuration
  endpoints            = local.node_ips
  nodes                = local.node_ips
}

# talos_machine_bootstrap returning doesn't mean the Kubernetes API is
# actually reachable yet - etcd forming and kube-apiserver becoming ready
# both happen asynchronously after bootstrap. Every kubernetes_* resource in
# this configuration depends on this instead of talos_cluster_kubeconfig
# directly, so they wait for a real, checked "the API answers" rather than
# racing it and hitting connection refused.
# The gate that stops Flux, the database and the runner being applied before
# the cluster can carry them. Nothing reads a value from it: its whole job is
# the four depends_on edges pointing at it from database.tf, gitops.tf and
# runner.tf.
#
# The dependency on the VMs is what makes it usable rather than obstructive.
#
# control_plane_nodes is local.node_ips - the nodes the *config* asks for -
# and that is fully known at plan time. Without a dependency on the machines
# themselves, raising control_plane_count made this read against addresses
# with no machine behind them, wait, and time out after ten minutes producing
# no plan at all. The same scoping made a destroy ask whether a three-node
# cluster was a healthy five-node one, which can never be true, and spend the
# same ten minutes finding out.
#
# OpenTofu defers a data source read to apply time when something it depends
# on has pending changes. Depending on the VMs therefore means:
#
#   scale change   VMs pending -> read deferred -> the plan completes and
#                  shows the machines being added
#   steady state   nothing pending -> read happens -> passes as before
#   ignition       VMs pending -> deferred to apply -> the gate still fires
#                  before Flux, which is the only moment it matters
#   destroy        VMs pending deletion -> deferred -> no ten-minute wait
#
# The gate is preserved in every case that needs one, because deferring to
# apply is precisely when it should run. It was never the plan's job to
# answer whether a cluster is healthy.
data "talos_cluster_health" "this" {
  # The one read a plan with -refresh=false still makes, once nothing
  # upstream of it is pending. The as-built record is planned with no
  # network at all, and this would sit waiting on an address that is not
  # there (#554). Every use of it is a depends_on, which an empty count
  # satisfies.
  count = var.offline ? 0 : 1

  depends_on = [
    talos_cluster_kubeconfig.this,
    proxmox_virtual_environment_vm.talos_cp,
    # Without this the health read can start before a worker has been handed
    # its configuration, and the gate would report a cluster healthy while a
    # machine it is meant to cover is still in maintenance mode.
    talos_machine_configuration_apply.worker,
    # Same reason as the workers: without this the gate can read health before
    # an untrusted machine has been handed its configuration, and report a
    # cluster healthy while a machine it is meant to cover sits in maintenance.
    talos_machine_configuration_apply.dmz,
    # Without a CNI no node ever reaches Ready, so this gate would wait its
    # full ten-minute timeout and then blame the cluster for a dependency that
    # was simply missing. This edge is the whole ordering: bootstrap, install
    # the CNI, nodes go Ready, gate passes.
    terraform_data.cilium,
    # And the cloud controllers: until one has initialised a machine, its
    # Node keeps a taint CoreDNS does not tolerate, and the gate waits for
    # CoreDNS.
    terraform_data.cloud_controllers,
  ]
  client_configuration = talos_machine_secrets.this.client_configuration
  control_plane_nodes  = local.node_ips
  # The zone's machines are workers and are counted as such. Leaving them out
  # would have the gate compare a number it built from part of the estate.
  worker_nodes = concat(local.worker_ips, local.dmz_ips)
  endpoints    = local.node_ips

  timeouts = {
    read = "10m"
  }
}
