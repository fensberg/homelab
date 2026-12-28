// Package config loads the homelab management config and derives the
// per-site network values that OpenTofu, Ansible and this program all need
// to agree on.
package config

import (
	"encoding/json"
	"fmt"
	"homelab/details/capacity"
	"maps"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"

	"homelab/details/facts"
	"homelab/details/vaults"
)

// The bounds and the vendor map below are this program's half of a contract
// it shares with modules/infrastructure/cluster/registry.tf, which implements the same
// rules in HCL so that `tofu plan` fails on a bad config even when the start
// button is bypassed. Two implementations of one rule can drift, so they are
// named here rather than written inline, and
// config/contract_test.go asserts these values still match the ones in the
// OpenTofu source. Change one and the test names the other.
const (
	// OctetMin and OctetMax bound a site's declared octet, which keeps every
	// site's /16 below the pod ranges the address plan allocates from
	// 10.101.0.0/16 up and the service block at 10.196.0.0/14.
	OctetMin = 1
	OctetMax = 95

	// The bands, subnets and VM ids a site's machines are derived from are the
	// address plan's (modules/infrastructure/address-plan), and this program
	// asks it rather than restating them; see askAddressPlan.

	// How many untrusted zones a site may declare. The address plan gives
	// each a /24 from 10.<octet>.30 upwards; ten keeps them inside 30-39 and
	// clear of anything else the site uses. A validation, so it lives at the
	// edge with registry.tf's matching check.
	MaxDMZZones = 10
)

// RequiredProvidersByConcern is the one vendor this code implements per
// concern. source_control is absent on purpose: Flux's GitRepository source
// speaks plain git over HTTPS and works against GitHub, GitLab or Gitea
// alike, so asserting a vendor the code does not depend on would be noise
// rather than a guard.
var RequiredProvidersByConcern = map[string]string{
	"hypervisor":         "proxmox",
	"overlay_network":    "tailscale",
	vaults.ObjectStorage: "cloudflare",
}

type Config struct {
	Organization  Organization    `json:"organization"`
	SourceControl SourceControl   `json:"source_control"`
	StateBackup   StateBackup     `json:"state_backup"`
	Alerting      Alerting        `json:"alerting"`
	Tunnel        Tunnel          `json:"tunnel"`
	Certificates  Certificates    `json:"certificates"`
	Sites         map[string]Site `json:"sites"`
}

type Organization struct {
	Name string `json:"name"`
	// The estate's domain. Every private name is <thing>.<site>.<domain>.
	Domain string `json:"domain"`
	// Short names for one site's service: "proxmox" = "site0" makes
	// proxmox.<domain> the same address as proxmox.site0.<domain>.
	Aliases map[string]string `json:"aliases"`
}

// SourceControl carries no credential. Flux clones this public repository
// anonymously over https, so the token that used to sit here authenticated a
// request that succeeds without it - while being written to OpenTofu state
// for the privilege. See modules/infrastructure/platform/gitops.tf.
type SourceControl struct {
	RepoURL    string     `json:"repo_url"`
	ForemanBot ForemanBot `json:"foreman_bot"`
}

// Alerting is where the estate speaks when something it monitors goes wrong.
//
// Fleet-level rather than per-site: one person reads the
// alerts, and a second site would report into the same place rather than
// somewhere new.
//
// The vendor is named in the config so a reviewer can see it in git, and the
// value carries the credential - which for an incoming webhook is the whole of
// the credential, since the URL is what authenticates the post. What it can do
// if it leaks is post messages into one channel, which is noisy and reversible
// rather than dangerous; that is the reasoning the invariant about preferring
// worthless over unreachable asks for.
//
// No vault_provider attestation, unlike the hypervisor and object storage.
// That check exists to stop one vendor's CREDENTIALS reaching another vendor's
// API, and it earns its place where the credential is powerful. Here, swapping
// the destination means editing Alertmanager's receiver block - a reviewed
// change in git - and the worst case of a mismatched URL is that messages go
// to the wrong chat.
type Alerting struct {
	// Which vendor's receiver Alertmanager is configured with. Named by
	// function everywhere else; this one has to name the vendor because the
	// receiver block is vendor-shaped.
	Provider string `json:"provider"`
	// The incoming webhook, from the vault. Never printed - `patrol` and
	// `plan` draw the same line, and a URL that is itself a credential is
	// exactly the kind of value a job summary must not carry.
	WebhookURL string `json:"webhook_url"`
}

// ControlPlaneLabel is the label Kubernetes puts on a machine that is a
// control plane, as the standard details name it.
const ControlPlaneLabel = capacity.ControlPlaneLabel

// Heartbeat is where a site rings, every few minutes, to say its alerting is
// alive: a party outside every site that notices when the ringing stops and
// says so, because a site that has stopped cannot.
//
// The site's own and not the fleet's: each site rings at an address of its
// own with a secret of its own, which the estate generates and grants, so one
// site cannot ring for another that has gone quiet.
//
// No vault_provider attestation, for the reason Alerting has none. That check
// stops one vendor's credentials reaching another vendor's API, where they
// fail far from their cause. A ring sent to the wrong place fails at its
// cause and loudly: nobody hears the site, and that is said in the channel.
type Heartbeat struct {
	// Whose service hears the ring. Named so a reviewer sees it in git.
	Provider string `json:"provider"`
	// Where the site rings. Its own address there, from the vault.
	URL string `json:"url"`
	// What it rings with, sent as a bearer token. Never printed.
	Secret string `json:"secret"`
}

// Tunnel is how enrolled devices reach services inside the estate from off the
// LAN, without a port forward on the router.
//
// Fleet-level, like Alerting: one list of people is allowed in, and the
// Cloudflare account it lives in is the same one object storage uses.
//
// The estate creates the tunnel and grants this site its run token alone: the
// token serves this one tunnel and can change nothing, so a site holding it
// cannot touch another site's tunnel or the account's Zero Trust settings. It
// still carries the three-way vendor attestation, because a token from the
// wrong vendor fails far from its cause.
type Tunnel struct {
	// The vendor, in git. Must be "cloudflare".
	Provider string `json:"provider"`
	// The vendor, as attested by the grant carrying the token.
	VaultProvider string `json:"vault_provider"`
	// The run token cloudflared serves the tunnel from, granted by the estate.
	Token string `json:"token"`
}

// TunnelProvider is the one tunnel vendor this code implements.
const TunnelProvider = "cloudflare"

// Certificates is what a site gets a certificate with, for each name a
// person types to reach something in it.
//
// The issuer wants proof that a name is the estate's, and the proof is a
// record under the estate's domain. The estate grants a site a credential
// that can change that domain's records, and the site's cluster proves its
// own names with it. It carries the three-way vendor attestation for the
// reason the tunnel's token does, and more: it reaches every record under
// the domain, since the vendor scopes one no narrower.
type Certificates struct {
	// The vendor the domain's records are kept at, in git. Must be "cloudflare".
	Provider string `json:"provider"`
	// The vendor, as attested by the grant carrying the credential.
	VaultProvider string `json:"vault_provider"`
	// The credential for the domain's records, granted by the estate.
	DNSToken string `json:"dns_token"`
}

// CertificatesProvider is the one vendor of a domain's records this code
// implements.
const CertificatesProvider = "cloudflare"

type Site struct {
	Name              string `json:"name"`
	Octet             int    `json:"octet"`
	ControlPlaneCount int    `json:"control_plane_count"`
	// The site's workers, as pools: each a count, a size and the hypervisor
	// it runs on, as a cloud's node pools and Cluster API's MachineDeployments
	// are. Absent means none, which is what every config described before
	// workers existed.
	WorkerPools map[string]WorkerPool `json:"worker_pools"`
	// The zone whose clock the site keeps, by its name in the zone database.
	// Whatever is done to the site at an hour of its day - the machine roll's
	// window, and for the first site the expediter's release - is that hour
	// here. Declared once, so an estate that keeps another clock changes one
	// line.
	Timezone string `json:"timezone"`
	// The untrusted zones, keyed by the workload each exists for.
	//
	// A map rather than a count, because two untrusted workloads sharing one
	// zone share a kernel - and what shares its kernel is precisely why this
	// estate gives an untrusted workload a machine of its own. That argument
	// does not stop at the estate boundary; it applies between two untrusted
	// workloads just as well.
	//
	// Isolating them with NetworkPolicy inside one zone would be a convention,
	// and the day somebody adds a third workload and forgets the policy they are
	// sharing with nothing saying so. A zone each is structural.
	//
	// Absent means none, which is the right default and the shape every config
	// had before this existed.
	DMZZones map[string]DMZZone `json:"dmz_zones"`
	// Where the site rings to say it is still there, and what it rings
	// with. Absent for a site the estate has granted neither.
	Heartbeat      Heartbeat      `json:"heartbeat"`
	Hypervisor     Hypervisor     `json:"hypervisor"`
	OverlayNetwork OverlayNetwork `json:"overlay_network"`
	ObjectStorage  ObjectStorage  `json:"object_storage"`
	Database       Database       `json:"database"`
	// The applications the site was given, each with the values its secrets
	// are made from. Not written in the template: composed from the site's
	// directory in the Flux tree and what each application declares
	// (ComposeTemplate), so the config names no application.
	Applications map[string]SiteApplication `json:"applications"`
}

// SiteApplication is one application as one site runs it.
type SiteApplication struct {
	// Which environment's settings the site runs it with, which is also
	// which of the site's buckets holds its data.
	Environment string `json:"environment"`
	// The fields of the application's item in the site's vault that its
	// declared secrets read.
	Vault map[string]string `json:"vault"`
}

// DMZZone is one untrusted workload's own network and machines.
type DMZZone struct {
	// Machines in this zone. Absent means one: a zone with no machine is a
	// subnet and a VXLAN identifier nothing sits on, and a workload that has
	// been declared wants somewhere to run.
	NodeCount int `json:"node_count"`
}

type Hypervisor struct {
	Provider      string          `json:"provider"`
	VaultProvider string          `json:"vault_provider"`
	TokenID       string          `json:"token_id"`
	TokenSecret   string          `json:"token_secret"`
	Nodes         map[string]Node `json:"nodes"`

	// Authority is the certificate the hypervisor's API certificate is signed
	// by, as the vault keeps it. Not in the config: the hypervisor phase puts
	// it in the vault, which on a new site is after the config is first
	// rendered, so it is read where it is needed and set here.
	Authority string `json:"-"`
}

type Node struct {
	// Key is the node's key in the config (node0): what OpenTofu keys the
	// node's resources by, so what an address names. Set when a site's
	// network is resolved, not read from the config's values.
	Key        string     `json:"-"`
	Hostname   string     `json:"hostname"`
	IP         string     `json:"ip"`
	Datastores Datastores `json:"datastores"`
}

// Datastores are the Proxmox storages a hypervisor keeps the estate's things
// on. They are facts about the host - a second one on LVM rather than ZFS
// names its storage otherwise - so they are declared per node rather than
// written into the code.
type Datastores struct {
	// Disks holds the machines' disks and their templates.
	Disks string `json:"disks"`
	// Images holds the downloaded Talos images, and must accept content of
	// type iso. The hypervisor playbook has it accept import as well.
	Images string `json:"images"`
}

type OverlayNetwork struct {
	Provider      string `json:"provider"`
	VaultProvider string `json:"vault_provider"`
	Domain        string `json:"domain"`
	ClientID      string `json:"client_id"`
	ClientSecret  string `json:"client_secret"`
}

// ObjectStorage is a site's buckets and the key for each, as the estate
// grants them. The estate creates the buckets and names them, so the names
// arrive here rather than being worked out; and each key reaches its own
// bucket alone, so no credential a site holds can create, delete or read a
// bucket that is not its own.
type ObjectStorage struct {
	Provider      string `json:"provider"`
	VaultProvider string `json:"vault_provider"`
	// The account the buckets are in: the S3 endpoint is derived from it.
	AccountID string `json:"account_id"`

	// One credential per bucket, keyed by the bucket it may reach.
	//
	// There used to be a single pair here and a `bucket` name beside it. Both
	// are gone, and the reasons are different.
	//
	// The single credential was scoped to every bucket in the account, so the
	// key that sits permanently in a cluster Secret for the database's WAL
	// archive could also delete the state dumps that exist to survive that
	// cluster being lost. An R2 token scopes per bucket and cannot separate
	// write from delete (#94), so one credential meant one blast radius across
	// everything - the exact thing the four-bucket split was for.
	//
	// Each carries its bucket's name beside its key pair, because the estate
	// names the buckets and grants the two together.
	Database   ObjectStorageCredential `json:"database"`
	State      ObjectStorageCredential `json:"state"`
	Staging    ObjectStorageCredential `json:"staging"`
	Production ObjectStorageCredential `json:"production"`
}

// ObjectStorageCredential is one bucket and the S3-compatible key pair that
// reaches it.
//
// Named for the two values R2 actually issues. `access_key` on its own was
// rejected during the vault reorganisation because it could describe either
// half of the pair, and the half it described was the secret.
type ObjectStorageCredential struct {
	Bucket          string `json:"bucket"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
}

// credentials is every declared credential, keyed by the bucket it reaches.
//
// The one place the struct's fields are listed against bucket keys. CredentialFor
// and every check over "all the credentials" read this, so a bucket added to
// the struct is added here once and every check sees it - rather than each
// check keeping its own list, which is how the AWS-shape check came to read one
// credential when there were two.
func (o ObjectStorage) credentials() map[string]ObjectStorageCredential {
	return map[string]ObjectStorageCredential{
		"database":   o.Database,
		"state":      o.State,
		"staging":    o.Staging,
		"production": o.Production,
	}
}

// CredentialFor returns the credential declared for a bucket.
//
// Returns an error rather than a zero value for a bucket with no credential
// declared, because the two are very different and a zero credential fails
// much later, inside rclone, as "credentials are empty" naming no bucket.
func (o ObjectStorage) CredentialFor(bucketKey string) (ObjectStorageCredential, error) {
	cred, ok := o.credentials()[bucketKey]
	if !ok {
		return ObjectStorageCredential{}, fmt.Errorf("no object-storage credential is declared for the %q bucket", bucketKey)
	}
	return cred, nil
}

// Database is the site's own state database. Per-site, because each site
// runs its own cluster and its own Postgres: sharing this password would mean
// compromising one site reaches every other.
type Database struct {
	Password string `json:"password"`
}

// StateBackup sits at the top level rather than inside a site because there is
// one break-glass key for the whole estate, not one per site. Rotating it
// strands every backup encrypted to the previous recipient, so it is generated
// once by a human and shared - and sharing a public key costs nothing, which
// is exactly why this one field can live where the per-site credentials cannot.
//
// Only the public half appears here. The private identity is deliberately
// absent from the config contract, and policy/semgrep/breakglass-opentofu.yml
// enforces that it never appears in OpenTofu either.
type StateBackup struct {
	Recipient string `json:"recipient"`
}

// LoadRendered reads and parses the rendered config. Callers should have run
// the Render phase first; a missing file is the caller's mistake to report,
// not this function's.
func LoadRendered(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("rendered config not found at %s. Run the Render phase first: %w", path, err)
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("rendered config at %s is not valid JSON: %w", path, err)
	}
	return &cfg, nil
}

// ResolvedZone is one untrusted zone with its addressing worked out.
type ResolvedZone struct {
	Name    string // the workload this zone exists for
	CIDR    string
	Gateway string
	VNet    string // Proxmox vnet id, which the API caps at 8 characters
	VNI     int
	IPs     []string
	Names   []string
}

// SiteNetwork is everything derived from a site's declared octet: its
// addressing, EVPN identifiers, and the VM/hostnames that follow from it.
type SiteNetwork struct {
	Name     string // slug, used for VM/hostnames
	Key      string // the key in sites{}, e.g. "site0"
	Octet    int
	Label    string
	SiteCIDR string
	NodeCIDR string
	Gateway  string
	ASN      int
	VRFVNI   int
	VNetVNI  int
	VNet     string // the Proxmox vnet the nodes sit on
	NodeIPs  []string
	VMNames  []string
	// The control planes' VM ids, and where the state database answers - both
	// the address plan's.
	ControlPlaneVMIDs []int
	StateDatabase     Endpoint
	// Workers are kept in their own lists rather than appended to NodeIPs.
	// NodeIPs is what the etcd health check and the cluster endpoint are built
	// from, and a worker is neither an etcd member nor a candidate endpoint -
	// folding them together would put a worker's address in the two places it
	// can only be wrong.
	WorkerIPs   []string
	WorkerNames []string

	// The untrusted zones, one per workload, ordered by name so the addressing
	// a zone gets is the addressing it keeps.
	//
	// Each has its own subnet rather than a band of the node one: a band would
	// put the machine taking inbound traffic from strangers on the same L2 as
	// every control plane. Each has its own vnet rather than sharing one: two
	// untrusted workloads on one L2 segment are two workloads that can reach
	// each other, and the reason either gets a machine of its own is what shares
	// its kernel.
	DMZZones []ResolvedZone

	// Every zone's machines, flattened. AllMachineIPs and AllMachineNames are
	// built from these, and the health gate and the teardown warning are built
	// from those.
	DMZIPs   []string
	DMZNames []string
	// DMZKeys is each zone machine's key in the address plan, by its name:
	// the key the cluster module's resources for it are under.
	DMZKeys     map[string]string
	Hypervisors []Node

	// Machines is every machine the site is to have, with what it is given
	// and the hypervisor it is on, and Reserved every machine id that is the
	// site's. Together they are what a
	// hypervisor's memory is budgeted from: what the site asks of it, and
	// which of the machines already on it are the site's own.
	Machines []PlannedMachine
	Reserved []int
}

// PlannedMachine is one machine the site is to have: what it is for, the
// hypervisor it is on by that hypervisor's key in the config, and the memory
// it is given.
type PlannedMachine struct {
	Role        MachineRole
	VMID        int
	Hypervisor  string
	MemoryBytes int64
}

// MachineRole is what a machine is for, which is what decides its size.
type MachineRole string

const (
	ControlPlane MachineRole = "control plane"
	Worker       MachineRole = "worker"
	Untrusted    MachineRole = "untrusted"
)

// gibibyte is what the sizes below are counted in.
const gibibyte = int64(1) << 30

// MemoryOf is the memory a machine of each role is given, for the roles
// whose size is not yet their config's to say. The cluster module gives it
// (modules/infrastructure/cluster, compute.tf) and this says the same, held
// to it by tests/go/repo. A worker's is its pool's, read from the address
// plan as the cluster module reads it.
var MemoryOf = map[MachineRole]int64{
	ControlPlane: 4 * gibibyte,
	Untrusted:    8 * gibibyte,
}

// memoryOf is what a planned machine of a role is given.
func memoryOf(role MachineRole, m machine) int64 {
	if role == Worker {
		return m.MemoryMiB << 20
	}
	return MemoryOf[role]
}

// ControlPlanePool is the hypervisor's pool of a site's control planes, as
// the cluster module names it. The cloud controller's token reads the
// machines in it, with the workers' and the untrusted machines'.
func (n *SiteNetwork) ControlPlanePool() string {
	return n.Name + facts.StorageNamesControlPlanePoolSuffix
}

// WorkerPool is the hypervisor's pool of a site's workers, as the cluster
// module names it. The storage driver's token is confined to it, so the
// hypervisor's playbook and the test of that confinement both need the name.
func (n *SiteNetwork) WorkerPool() string { return n.Name + facts.StorageNamesWorkerPoolSuffix }

// UntrustedPool is the hypervisor's pool of a site's machines in its
// untrusted zones, as the cluster module names it. The cloud
// controller's token reads it with the site's other pools.
func (n *SiteNetwork) UntrustedPool() string { return n.Name + facts.StorageNamesUntrustedPoolSuffix }

// TemplatePool is the hypervisor's pool of the templates a site's machines are
// cloned from, as the cluster module names it. The converge's token makes and
// removes them there.
func (n *SiteNetwork) TemplatePool() string { return n.Name + facts.StorageNamesTemplatePoolSuffix }

// VolumeStorage is the hypervisor storage that holds the volumes a site's
// storage driver makes, and nothing else: named for the site's key, which is
// already in git, and apart from the datastore every machine's own disks
// are on - because the right to make and delete volumes in a storage is the
// right to delete any volume in it.
func VolumeStorage(site string) string { return site + facts.StorageNamesVolumeStorageSuffix }

// ImageStorage is the hypervisor storage that holds the images a site's
// machines are made from, and nothing else, for the same reason: the right to
// delete an image is the right to delete, and to read, all its storage holds.
func ImageStorage(site string) string { return site + facts.StorageNamesImageStorageSuffix }

var slugInvalid = regexp.MustCompile(`[^A-Za-z0-9]+`)

// canonicalName is a name from the vault stored as the names made from it
// carry it.
var canonicalName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Slug is the transform alone, with no fallback: lowercase, every run of
// non-alphanumerics collapsed to a hyphen, trimmed.
//
// For the forkability check's organization name. A site's slug is the
// address plan's (modules/infrastructure/address-plan), which falls back to
// the site's key when the name is empty.
func Slug(s string) string {
	return strings.ToLower(strings.Trim(slugInvalid.ReplaceAllString(s, "-"), "-"))
}

// ResolveSiteNetwork re-derives and re-validates a site's network every time
// it is called, from whatever is currently on disk, rather than caching -
// phases run as separate steps and the config does not change mid-run.
//
// Validation here mirrors registry.tf on purpose: two sites colliding on an
// octet, or a vault item attesting the wrong vendor, should fail here in
// milliseconds rather than after a provider round trip.
// AllMachineIPs is every machine this site builds, whatever its role.
//
// It exists because the health gate counted control planes and compared the
// total with strict equality, so adding workers made a healthy five-node
// cluster fail a gate that expected three. That was not a wrong number, it was
// a second place that had to be told machine classes exist - and the fix for
// that is one list rather than a second number kept in step.
//
// So anything asking "how many machines should there be" or "which addresses
// do we wait on" reads this. A future class - the untrusted node epoch 03
// needs - is added here and every caller is correct by construction.
func (n *SiteNetwork) AllMachineIPs() []string {
	out := make([]string, 0, len(n.NodeIPs)+len(n.WorkerIPs)+len(n.DMZIPs))
	out = append(out, n.NodeIPs...)
	out = append(out, n.WorkerIPs...)
	// The untrusted machine is off the overlay and in its own subnet, but it is
	// still a member of this cluster and still a machine this estate built.
	// Leaving it out of the count the health gate compares with strict equality
	// would halt a converge on a cluster that is entirely healthy.
	return append(out, n.DMZIPs...)
}

// AllMachineNames is the same set, named rather than addressed. The teardown
// warns with these, and under-reporting what is about to be destroyed is the
// failure #213 is about.
func (n *SiteNetwork) AllMachineNames() []string {
	out := make([]string, 0, len(n.VMNames)+len(n.WorkerNames)+len(n.DMZNames))
	out = append(out, n.VMNames...)
	out = append(out, n.WorkerNames...)
	// Named here for the same reason as #213: the teardown warns with this
	// list, and a machine missing from it is a machine somebody is not told
	// they are about to destroy.
	return append(out, n.DMZNames...)
}

func ResolveSiteNetwork(cfg *Config, name string) (*SiteNetwork, error) {
	if len(cfg.Sites) == 0 {
		return nil, fmt.Errorf("the config defines no sites")
	}
	site, ok := cfg.Sites[name]
	if !ok {
		known := make([]string, 0, len(cfg.Sites))
		for k := range cfg.Sites {
			known = append(known, k)
		}
		sort.Strings(known)
		return nil, fmt.Errorf("unknown site '%s'. The config defines: %s", name, strings.Join(known, ", "))
	}

	// Octets are declared, not derived, so uniqueness has to be checked
	// rather than assumed - across every site, not just the selected one.
	seen := map[int][]string{}
	for key, s := range cfg.Sites {
		seen[s.Octet] = append(seen[s.Octet], key)
	}
	var dupes []string
	for octet, keys := range seen {
		if len(keys) > 1 {
			dupes = append(dupes, fmt.Sprintf("%d (%s)", octet, strings.Join(keys, ", ")))
		}
	}
	if len(dupes) > 0 {
		sort.Strings(dupes)
		return nil, fmt.Errorf("duplicate octet(s) in sites: %s. Each site owns 10.<octet>.0.0/16; two sites sharing one collide on the overlay network", strings.Join(dupes, ", "))
	}

	// And the same question about the slug, which is a separate one because it
	// comes from a free-form vault field rather than from a map key.
	//
	// It was harmless while the slug only named VMs: two sites are two Proxmox
	// clusters, so two machines called `north-street-office-cp-100` never met. It stopped
	// being harmless when the slug started naming R2 buckets, because every
	// site in an estate shares ONE object storage account - so two sites with
	// the same slug do not collide noisily, they silently write into each
	// other's state dumps and each other's workload data.
	//
	// Asserted on the slug rather than on the raw name, because "North Street Office" and
	// "north-street-office " are different names and the same bucket.
	// A name from the vault is stored in the form the names made from it
	// carry, the same rule registry.tf holds it to: the vault's masking hides
	// a value only as it is stored (#970). Refused, never rewritten, and
	// said by field so the value is not printed.
	for _, n := range []string{cfg.Organization.Name, site.Name} {
		if n != "" && !canonicalName.MatchString(n) {
			return nil, fmt.Errorf("the name of the organization or of site %q is not stored in the form the names made from it carry. Both are vault values, printed in every machine's, cluster's and bucket's name, and the vault's masking hides a value only as it is stored: store it in lower-case letters, digits and hyphens", name)
		}
	}
	if site.Octet < OctetMin || site.Octet > OctetMax {
		return nil, fmt.Errorf("octet %d out of range for site '%s'. Use %d-%d; above that, a site's network runs into the estate's pod and service ranges", site.Octet, name, OctetMin, OctetMax)
	}

	// Declare the vendor three times and make them agree: this code
	// implements one vendor per concern, the config declares one in
	// `provider` where it is reviewable in git, and the 1Password item
	// attests one in `vault_provider`, travelling with the credentials
	// themselves. registry.tf checks all three; so does this, so that a
	// value reaching a provider through the Go path is held to the same
	// standard as one reaching it through tofu.
	declared := map[string]string{
		"hypervisor":         site.Hypervisor.Provider,
		"overlay_network":    site.OverlayNetwork.Provider,
		vaults.ObjectStorage: site.ObjectStorage.Provider,
	}
	attested := map[string]string{
		"hypervisor":         site.Hypervisor.VaultProvider,
		"overlay_network":    site.OverlayNetwork.VaultProvider,
		vaults.ObjectStorage: site.ObjectStorage.VaultProvider,
	}
	// The tunnel is held to the same three-way agreement: its token edits
	// the site's tunnel and what an enrolled device can reach through it.
	// Who may enroll is the estate's, and the lawyer's to check.
	if cfg.Tunnel.Provider != TunnelProvider {
		return nil, fmt.Errorf("provider mismatch in tunnel - the config declares '%s' but this code implements '%s'. Change the code before changing the declaration", cfg.Tunnel.Provider, TunnelProvider)
	}
	if strings.TrimSpace(cfg.Tunnel.VaultProvider) != TunnelProvider {
		return nil, fmt.Errorf("tunnel.vault_provider is '%s', not '%s'. The 1Password item must attest which vendor its credentials belong to", cfg.Tunnel.VaultProvider, TunnelProvider)
	}

	// And what gets the site its certificates, which reaches every record
	// under the estate's domain.
	if cfg.Certificates.Provider != CertificatesProvider {
		return nil, fmt.Errorf("provider mismatch in certificates - the config declares '%s' but this code implements '%s'. Change the code before changing the declaration", cfg.Certificates.Provider, CertificatesProvider)
	}
	if strings.TrimSpace(cfg.Certificates.VaultProvider) != CertificatesProvider {
		return nil, fmt.Errorf("certificates.vault_provider is '%s', not '%s'. The 1Password item must attest which vendor its credentials belong to", cfg.Certificates.VaultProvider, CertificatesProvider)
	}

	// Sorted so a config with several concerns wrong always reports the
	// same one first, rather than whichever the map happened to yield.
	for _, concern := range slices.Sorted(maps.Keys(RequiredProvidersByConcern)) {
		want := RequiredProvidersByConcern[concern]
		if declared[concern] != want {
			return nil, fmt.Errorf("provider mismatch in sites.%s.%s - the config declares '%s' but this code implements '%s'. Change the code before changing the declaration", name, concern, declared[concern], want)
		}
		if strings.TrimSpace(attested[concern]) == "" {
			return nil, fmt.Errorf("sites.%s.%s has no vault_provider. The 1Password item must attest which vendor its credentials belong to", name, concern)
		}
		if attested[concern] != want {
			return nil, fmt.Errorf("vendor mismatch in sites.%s.%s - the config declares '%s' but the vault item attests '%s'. Either the wrong item is referenced, or its credentials were replaced without updating its provider field", name, concern, declared[concern], attested[concern])
		}
	}

	// A declaration only catches someone who updates the declaration. AKIA
	// and ASIA prefixes are AWS long-term and temporary credentials; R2
	// issues 32 hex characters, so this is positive identification, not a
	// heuristic.
	//
	// EVERY credential, not the first one. A site carries one per bucket that
	// is written to, and the set grows as writers do. A check that reads one of
	// them is a check somebody walks past by pasting the wrong key into another
	// field. The vault fields sit next
	// to each other with near-identical names, which is exactly where a paste
	// goes astray.
	creds := site.ObjectStorage.credentials()
	keys := make([]string, 0, len(creds))
	for k := range creds {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		id := creds[k].AccessKeyID
		if strings.HasPrefix(id, "AKIA") || strings.HasPrefix(id, "ASIA") {
			return nil, fmt.Errorf("sites.%s.object_storage.%s.access_key_id is an AWS credential (AKIA/ASIA prefix) but this site declares %s", name, k, site.ObjectStorage.Provider)
		}
	}

	// No key in two fields. Each credential is scoped to one bucket, and the
	// scoping is the whole of what the split buys: the key living permanently
	// in a cluster Secret must not reach the state dumps, and a workload's key
	// must not reach the estate's recovery material. One token pasted into two
	// fields restores exactly what the split removed, and nothing else would
	// look wrong - the fields sit side by side with near-identical names.
	//
	// Checked on the access key id: it is what identifies the token, and a
	// mismatched pair fails at the vendor anyway.
	keyOwner := map[string]string{}
	for _, k := range keys {
		id := strings.TrimSpace(creds[k].AccessKeyID)
		if id == "" {
			continue
		}
		if other, dup := keyOwner[id]; dup {
			return nil, fmt.Errorf("sites.%s.object_storage.%s and .%s carry the same access_key_id. Each is meant to be a token scoped to its own bucket - one key in two fields lets the holder of either reach both buckets", name, other, k)
		}
		keyOwner[id] = k
	}

	nodeKeys := make([]string, 0, len(site.Hypervisor.Nodes))
	for k := range site.Hypervisor.Nodes {
		nodeKeys = append(nodeKeys, k)
	}
	sort.Strings(nodeKeys)
	nodes := make([]Node, 0, len(nodeKeys))
	for _, k := range nodeKeys {
		node := site.Hypervisor.Nodes[k]
		node.Key = k
		nodes = append(nodes, node)
	}
	if len(nodes) == 0 {
		return nil, fmt.Errorf("site '%s' has no hypervisor nodes", name)
	}
	for _, k := range nodeKeys {
		d := site.Hypervisor.Nodes[k].Datastores
		if strings.TrimSpace(d.Disks) == "" || strings.TrimSpace(d.Images) == "" {
			return nil, fmt.Errorf("sites.%s.hypervisor.nodes.%s does not name its datastores. Declare datastores.disks (where machine disks go) and datastores.images (where Talos images are downloaded)", name, k)
		}
	}
	if site.ControlPlaneCount < 1 {
		return nil, fmt.Errorf("site '%s' has control_plane_count %d; it must be at least 1", name, site.ControlPlaneCount)
	}
	if err := checkWorkerPools(name, site); err != nil {
		return nil, err
	}
	for zone, z := range site.DMZZones {
		if zone == "" {
			return nil, fmt.Errorf("site '%s' has an untrusted zone with no name; the name is what its subnet, its machines and its taint are derived from", name)
		}
		if z.NodeCount < 0 {
			return nil, fmt.Errorf("site '%s' zone '%s' has node_count %d; it cannot be negative", name, zone, z.NodeCount)
		}
	}

	if len(site.DMZZones) > MaxDMZZones {
		return nil, fmt.Errorf("site '%s' declares %d untrusted zones; the ceiling is %d, which is what keeps their subnets inside the band reserved for them", name, len(site.DMZZones), MaxDMZZones)
	}

	// Everything below is the address plan's, asked rather than recomputed:
	// the module is the one implementation of the scheme (askAddressPlan).
	estate, err := askAddressPlan(cfg.Sites)
	if err != nil {
		return nil, err
	}
	planned, ok := estate[name]
	if !ok {
		return nil, fmt.Errorf("the address plan has no site %q", name)
	}
	plan := &planned

	// Two sites whose names sanitise to one slug would share VM names and
	// bucket names. The slug is the address plan's, so this asks it too.
	slugs := map[string][]string{}
	for key, p := range estate {
		slugs[p.Slug] = append(slugs[p.Slug], key)
	}
	var slugDupes []string
	for slug, keys := range slugs {
		if len(keys) > 1 {
			sort.Strings(keys)
			slugDupes = append(slugDupes, fmt.Sprintf("%q (%s)", slug, strings.Join(keys, ", ")))
		}
	}
	if len(slugDupes) > 0 {
		sort.Strings(slugDupes)
		return nil, fmt.Errorf("duplicate site slug(s): %s. The slug names a site's VMs and its object-storage buckets, and every site in an estate shares one storage account - so two sites sharing a slug write into each other's state dumps. Give each site a distinct name in the vault", strings.Join(slugDupes, ", "))
	}

	label := site.Name
	if strings.TrimSpace(label) == "" {
		label = plan.Slug
	}

	cps := inHostOrder(plan.ControlPlanes)
	workers := inHostOrder(plan.Workers)
	var nodeIPs, vmNames, workerIPs, workerNames []string
	var cpVMIDs []int
	for _, m := range cps {
		nodeIPs = append(nodeIPs, m.IP)
		vmNames = append(vmNames, m.Name)
		cpVMIDs = append(cpVMIDs, m.VMID)
	}
	for _, m := range workers {
		workerIPs = append(workerIPs, m.IP)
		workerNames = append(workerNames, m.Name)
	}

	zoneNames := make([]string, 0, len(plan.DMZZones))
	for z := range plan.DMZZones {
		zoneNames = append(zoneNames, z)
	}
	sort.Strings(zoneNames)
	var zones []ResolvedZone
	var dmzIPs, dmzNames []string
	dmzKeys := map[string]string{}
	for _, zn := range zoneNames {
		z := plan.DMZZones[zn]
		rz := ResolvedZone{Name: zn, CIDR: z.CIDR, Gateway: z.Gateway, VNet: z.VNet, VNI: z.VNI}
		members := map[string]machine{}
		for k, m := range plan.DMZ {
			if m.Zone == zn {
				members[k] = m
				dmzKeys[m.Name] = k
			}
		}
		for _, m := range inHostOrder(members) {
			rz.IPs = append(rz.IPs, m.IP)
			rz.Names = append(rz.Names, m.Name)
		}
		dmzIPs = append(dmzIPs, rz.IPs...)
		dmzNames = append(dmzNames, rz.Names...)
		zones = append(zones, rz)
	}

	var machines []PlannedMachine
	var reserved []int
	for role, of := range map[MachineRole]map[string]machine{ControlPlane: plan.ControlPlanes, Worker: plan.Workers, Untrusted: plan.DMZ} {
		for _, m := range inHostOrder(of) {
			machines = append(machines, PlannedMachine{Role: role, VMID: m.VMID, Hypervisor: m.Hypervisor, MemoryBytes: memoryOf(role, m)})
			reserved = append(reserved, m.VMID)
		}
	}
	sort.Slice(machines, func(i, j int) bool { return machines[i].VMID < machines[j].VMID })
	sort.Ints(reserved)

	return &SiteNetwork{
		Machines:          machines,
		Reserved:          reserved,
		Name:              plan.Slug,
		Key:               name,
		Octet:             site.Octet,
		Label:             label,
		SiteCIDR:          plan.SiteCIDR,
		NodeCIDR:          plan.NodeCIDR,
		Gateway:           plan.NodeGateway,
		ASN:               plan.ASN,
		VRFVNI:            plan.VRFVNI,
		VNetVNI:           plan.VNetVNI,
		VNet:              plan.VNet,
		NodeIPs:           nodeIPs,
		VMNames:           vmNames,
		ControlPlaneVMIDs: cpVMIDs,
		StateDatabase:     plan.StateDatabase,
		WorkerIPs:         workerIPs,
		WorkerNames:       workerNames,
		DMZZones:          zones,
		DMZIPs:            dmzIPs,
		DMZNames:          dmzNames,
		DMZKeys:           dmzKeys,
		Hypervisors:       nodes,
	}, nil
}

// inHostOrder lists machines by their host octet, which is the order every
// caller relied on: the first control plane is the cluster endpoint and the
// state database's host.
func inHostOrder(ms map[string]machine) []machine {
	out := make([]machine, 0, len(ms))
	for _, m := range ms {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].HostOctet < out[j].HostOctet })
	return out
}

var opRefPattern = regexp.MustCompile(`op://[^\s}]+`)

// AssertRenderedConfigComplete proves that op inject actually substituted
// every op:// reference in the template. A blank 1Password field resolves
// to an empty string, which op inject reports as success; the empty value
// then travels all the way into a provider, where it surfaces as something
// like "credentials are empty" with no indication of which field is at
// fault. Comparing the template against the rendered output names the exact
// reference instead.
func AssertRenderedConfigComplete(templatePath, renderedPath string) error {
	tplLeaves, err := flattenFile(templatePath)
	if err != nil {
		return err
	}
	renderedLeaves, err := flattenFile(renderedPath)
	if err != nil {
		return err
	}

	var unresolved, empty []string
	for path, tplVal := range tplLeaves {
		s, ok := tplVal.(string)
		if !ok || !strings.Contains(s, "op://") {
			continue
		}
		ref := opRefPattern.FindString(s)
		actual, present := renderedLeaves[path]
		actualStr, _ := actual.(string)

		switch {
		case present && strings.Contains(actualStr, "op://"):
			unresolved = append(unresolved, fmt.Sprintf("  %s  <-  %s", path, ref))
		case !present || strings.TrimSpace(actualStr) == "":
			empty = append(empty, fmt.Sprintf("  %s  <-  %s", path, ref))
		}
	}

	if len(unresolved) > 0 {
		return fmt.Errorf("op inject did not substitute %d reference(s):\n\n%s\n\nThe item or field does not exist, or the path is misspelled. Check with:\n    op read \"<the reference above>\"",
			len(unresolved), strings.Join(unresolved, "\n"))
	}
	if len(empty) > 0 {
		return fmt.Errorf("%d vault field(s) resolved to an empty value:\n\n%s\n\nThe field exists but has no content. Fill it in, or remove the entry from config/management.tpl.json if this deployment does not need it.",
			len(empty), strings.Join(empty, "\n"))
	}
	return nil
}

func flattenFile(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	var tree any
	if err := json.Unmarshal(data, &tree); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	out := map[string]any{}
	flattenLeaves(tree, "", out)
	return out, nil
}

func flattenLeaves(node any, path string, out map[string]any) {
	switch v := node.(type) {
	case map[string]any:
		for k, child := range v {
			childPath := k
			if path != "" {
				childPath = path + "." + k
			}
			flattenLeaves(child, childPath, out)
		}
	case []any:
		for i, child := range v {
			flattenLeaves(child, fmt.Sprintf("%s[%d]", path, i), out)
		}
	default:
		out[path] = v
	}
}

// WorkerPool is one pool of a site's workers.
type WorkerPool struct {
	// The hypervisor its machines are on, by its key under hypervisor.nodes.
	Hypervisor string `json:"hypervisor"`
	// Where its addresses start, in the worker band. A machine's address is
	// its identity here, so a pool says where it sits; this goes when
	// addresses come from IPAM (epoch 05).
	First int `json:"first"`
	Count int `json:"count"`
	// Spelt as Cluster API's Proxmox provider spells it (numCores).
	Cores int `json:"num_cores"`
	// In mebibytes, as Cluster API's Proxmox provider says it, and whole
	// gibibytes.
	MemoryMiB int `json:"memory_mib"`
}

// WorkerCount is how many workers the site's pools hold between them.
func (s Site) WorkerCount() int {
	n := 0
	for _, p := range s.WorkerPools {
		n += p.Count
	}
	return n
}

// The worker band: a worker's address octet, VM id and name all come from
// where it sits in it.
const (
	workerBandFirst = 200
	workerBandLast  = 254
)

// checkWorkerPools holds a site's worker pools to what the address plan and
// the hypervisor can carry out. The cluster root's registry.tf holds the
// same, and tests/fixtures/manifest.json holds the two to one verdict.
func checkWorkerPools(site string, s Site) error {
	names := make([]string, 0, len(s.WorkerPools))
	for n := range s.WorkerPools {
		names = append(names, n)
	}
	sort.Strings(names)
	taken := map[int]string{}
	for _, n := range names {
		p := s.WorkerPools[n]
		if p.Count < 0 {
			return fmt.Errorf("site '%s' worker pool '%s' has count %d; it cannot be negative", site, n, p.Count)
		}
		if p.Count > 0 && (p.First < workerBandFirst || p.First+p.Count-1 > workerBandLast) {
			return fmt.Errorf("site '%s' worker pool '%s' runs from %d to %d, outside the worker band %d to %d", site, n, p.First, p.First+p.Count-1, workerBandFirst, workerBandLast)
		}
		if _, ok := s.Hypervisor.Nodes[p.Hypervisor]; !ok {
			return fmt.Errorf("site '%s' worker pool '%s' names hypervisor '%s', which is not under hypervisor.nodes", site, n, p.Hypervisor)
		}
		if p.Cores < 1 || p.MemoryMiB < 1024 || p.MemoryMiB%1024 != 0 {
			return fmt.Errorf("site '%s' worker pool '%s' must have whole cores (num_cores), at least one, and memory_mib in whole gibibytes, at least 1024", site, n)
		}
		for o := p.First; o < p.First+p.Count; o++ {
			if other, ok := taken[o]; ok {
				return fmt.Errorf("site '%s' worker pools '%s' and '%s' share address %d", site, other, n, o)
			}
			taken[o] = n
		}
	}
	return nil
}
