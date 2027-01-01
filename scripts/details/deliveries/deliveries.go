// Package deliveries reads scripts/deliveries.lock: one section per delivery,
// each opened by a header naming its kind, name and version, and closed by
// # [end].
//
// Written once: the security guard that refuses a lock disagreeing with what
// it was made from read it with a parser of its own, and the repository's
// guards are the second reader.
package deliveries

import (
	"fmt"
	"regexp"
	"strings"
)

// Path is the lock, relative to the repository's top.
const Path = "scripts/deliveries.lock"

// NodePath, NodeLockPath and NodeWorkspacePath are the Node packages the
// checks run with, their lock, and what pnpm is told to take.
const (
	NodePath          = "package.json"
	NodeLockPath      = "pnpm-lock.yaml"
	NodeWorkspacePath = "pnpm-workspace.yaml"
)

// ImageDigestsVerb is what procurement writes the images a chart ships beside
// it with. Renovate runs it, and security's guard counts what it writes as
// moved.
const ImageDigestsVerb = "render-image-digests"

// OrderVerb is what procurement writes the lock with, and the digest of each
// image a Dockerfile starts from at a version of versions.env. Renovate runs
// it, and security's guard counts what it writes as moved.
const OrderVerb = "order"

// The version of the chart each cloud controller is rendered from: the one
// that knows the machines, and the one that approves their certificates.
const (
	MachinesChart     = "PROXMOX_CLOUD_CONTROLLER_CHART_VERSION"
	CertificatesChart = "TALOS_CLOUD_CONTROLLER_CHART_VERSION"
)

// Controllers is the values each cloud controller is rendered with, by the key
// of its chart's version. They hold the digest of the image it runs, which the
// order writes and security's guard counts as moved with that version.
var Controllers = map[string]string{
	"modules/infrastructure/cluster/cloud-controllers/certificates-values.yaml": CertificatesChart,
	"modules/infrastructure/cluster/cloud-controllers/machines-values.yaml":     MachinesChart,
}

// Images is each image that a manifest of ours runs at a version of
// versions.env, by the name the manifest calls it. The order writes the tag
// and the digest wherever one is named, and security's guard counts both as
// moved with that version.
var Images = map[string]string{
	"docker.io/cloudflare/cloudflared": "CLOUDFLARED_VERSION",
}

// ImageAt is a line of one that runs an image: what is before its tag, the
// tag, and its digest.
func ImageAt(image string) *regexp.Regexp {
	return regexp.MustCompile(`(?m)^(\s*(?:- )?image: ` + regexp.QuoteMeta(image) + `:)([^\s@]+)@(sha256:[0-9a-f]{64})`)
}

const (
	NodeVersion = "NODE_VERSION"
	GoVersion   = "GO_VERSION"
)

// FluxRenderPath is what Flux's install is rendered from, with the digest of
// each of its controllers. The order writes those, and security's guard counts
// them as moved with FluxVersion.
const (
	FluxRenderPath = "modules/infrastructure/cluster/flux/kustomization.yaml"
	FluxVersion    = "FLUX_VERSION"
)

// CiliumVersion is the network's version: its chart's, and that of the
// definitions its operator installs, which are a delivery of the name Cilium.
const (
	CiliumVersion = "CILIUM_VERSION"
	Cilium        = "cilium"
)

// What is rendered at a version of versions.env and committed. The order
// makes each again in the pull request that moves its version, and Renovate
// commits it.
const (
	FluxInstallPath = "infrastructure/flux-system/gotk-components.yaml"
	NetworkPath     = "modules/infrastructure/cluster/cni/cilium.yaml"
	SchemasPath     = "scripts/tasks/validate/crds"
)

// What scripts/tasks/render/cluster.sh is asked to render, by name.
const (
	RenderNetwork     = "cni"
	RenderControllers = "cloud-controllers"
	RenderFlux        = "flux"
)

// ControllerRender is what the values of a cloud controller render to.
func ControllerRender(values string) string {
	return strings.TrimSuffix(values, "-values.yaml") + ".yaml"
}

// TrustFile is Sigstore's list of the authorities whose signatures count, as
// kept here: the order writes it and every check of a signature reads it.
const TrustFile = "scripts/tasks/signature/trusted-root.json"

// TrustVersion is the version that list is ordered at.
const TrustVersion = "SIGSTORE_ROOT_VERSION"

// The versions that carry another with them, and those they carry. The order
// pins the second when the first moves, and security's guard counts each as
// moved with it.
const (
	TalosVersion     = "TALOS_VERSION"
	KubectlVersion   = "KUBECTL_VERSION"
	EtcdVersion      = "ETCD_VERSION"
	KustomizeVersion = "KUSTOMIZE_VERSION"
	// KubernetesVersion is carried by nothing: which can run is for Talos.
	KubernetesVersion = "KUBERNETES_VERSION"
)

// The Gateway API's definitions: their version, the delivery that is their
// publisher's file, and the file here that Flux applies, which the order
// writes from it.
const (
	GatewayVersion = "GATEWAY_API_VERSION"
	Gateway        = "gateway-api"
	GatewayPath    = "infrastructure/controllers/gateway-api.yaml"
)

// The kinds of object the project's file holds: definitions, and a policy on
// what may replace them.
const (
	DefinitionKind      = "CustomResourceDefinition"
	AdmissionPolicyKind = "ValidatingAdmissionPolicy"
)

// Follows is each version that moves with another, by the one it moves with.
var Follows = map[string]string{
	EtcdVersion:      TalosVersion,
	KustomizeVersion: KubectlVersion,
}

// DiskImagesPath is the hash of each Talos disk image a site's machines are
// made from, and of what upgrades one that runs. In the module that names the
// image, because a release of the platform holds the modules whole.
const DiskImagesPath = "modules/infrastructure/machine-image/disk-images.json"

// DiskImages is that file: each disk image's SHA-256, by its address, and the
// digest of each image an upgrade to the same Talos runs, by its name and tag.
type DiskImages struct {
	Comment  string            `json:"_comment"`
	SHA256   map[string]string `json:"sha256"`
	Upgrades map[string]string `json:"upgrades"`
}

// TalosctlImage is Talos's own command as an image, published with each Talos.
const TalosctlImage = "ghcr.io/siderolabs/talosctl"

// InstallerImage is what an upgrade writes on a machine: Talos's installer for
// a platform, by the schematic that says which extensions it holds.
func InstallerImage(platform, schematic string) string {
	return "factory.talos.dev/" + platform + "-installer/" + schematic
}

// CarriedPath is what each version carries, as its publisher says. The order
// writes it, and for an image a chart runs, what moves the chart.
const CarriedPath = "scripts/carried-versions.json"

// CarriedFile is that file.
type CarriedFile struct {
	Comment  string             `json:"_comment"`
	Versions map[string]Carried `json:"versions"`
	// Images is what each image a chart runs was built for, by its repository.
	Images map[string]BuiltFor `json:"images,omitempty"`
}

// BuiltFor is the versions of something else that one version of an image was
// built for, each the oldest it can do with.
type BuiltFor struct {
	At    string            `json:"at"`
	Needs map[string]string `json:"needs"`
}

// Carried is what one version was found to carry: the versions pinned to go
// with it, and the versions of something else it runs.
type Carried struct {
	At      string            `json:"at"`
	Carries map[string]string `json:"carries"`
	Runs    map[string]Range  `json:"runs,omitempty"`
}

// Range is a minor version to another, and both of them.
type Range struct {
	Oldest string `json:"oldest"`
	Newest string `json:"newest"`
}

// Section is one delivery's section of the lock: its kind (pypi, fetch), its
// name, the versions.env key and version it was made for, and its lines -
// the pinned requirements, or the URL and its hash.
type Section struct {
	Kind       string
	Name       string
	VersionKey string
	Version    string
	Lines      []string
}

// elsewhere is the kind of a section that holds no line: what was ordered at
// its version is written in another file.
const elsewhere = "elsewhere"

// Elsewhere is a section for every pin no delivery's own section names, by
// the keys Parse gives them. What an order writes for such a pin is a digest
// or a checksum in a file of its own, which does not say what version it is
// of: Node moved with the checksums of the one before, and every check passed
// (#1337). So the lock says at what version each was last ordered.
func Elsewhere(pins map[string]string, delivered map[string]bool) map[string]Section {
	out := map[string]Section{}
	for key, version := range pins {
		if !delivered[key] {
			name := strings.ToLower(strings.ReplaceAll(key, "_", "-"))
			out[elsewhere+":"+name] = Section{Kind: elsewhere, Name: name, VersionKey: key, Version: version}
		}
	}
	return out
}

var header = regexp.MustCompile(`^# \[([a-z]+): (\S+) ([A-Z0-9_]+)=(\S+)\]$`)

// Parse reads the lock's sections, keyed "kind:name". A section opened
// inside another, closed twice, never closed or written twice is refused.
func Parse(body string) (map[string]Section, error) {
	out := map[string]Section{}
	var cur *Section
	for n, line := range strings.Split(body, "\n") {
		switch {
		case header.MatchString(line):
			if cur != nil {
				return nil, fmt.Errorf("line %d opens %q before %s is closed with # [end]", n+1, line, cur.Name)
			}
			m := header.FindStringSubmatch(line)
			cur = &Section{Kind: m[1], Name: m[2], VersionKey: m[3], Version: m[4]}
		case line == "# [end]":
			if cur == nil {
				return nil, fmt.Errorf("line %d closes a section that was never opened", n+1)
			}
			key := cur.Kind + ":" + cur.Name
			if _, dup := out[key]; dup {
				return nil, fmt.Errorf("%s has two sections", key)
			}
			out[key] = *cur
			cur = nil
		case cur != nil && strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "#"):
			cur.Lines = append(cur.Lines, line)
		}
	}
	if cur != nil {
		return nil, fmt.Errorf("the section for %s is never closed with # [end]", cur.Name)
	}
	return out, nil
}
