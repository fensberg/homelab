// Package harness is the shared floor under the integration, api and e2e
// tiers: finding the repository, refusing to run without the inputs a tier
// needs, and reading the same rendered config the start button reads.
//
// # How a tier is selected
//
// Build tags, not environment variables. `go test ./...` compiles none of
// these files, so there is no way to reach real infrastructure by forgetting
// a flag - the code is not in the binary at all. Running a tier is explicit:
//
//	go test -tags=api         ./api/...
//	go test -tags=integration ./integration/...
//	go test -tags=e2e         ./e2e/...
//
// The env guards below are the second gate, and they exist for legibility
// rather than safety: a tier invoked without credentials should say which
// input is missing, not fail somewhere inside an HTTP client.
//
// # Where the inputs come from
//
// From config/management.rendered.json - the same file the Render phase
// writes and the Sterilize phase wipes. Integration tests therefore need no
// secret plumbing of their own: the render phase, run with -keep-on-failure so
// it leaves the file behind, is the setup step, and `task clean-secrets` is
// the teardown. Nothing here ever reads 1Password
// directly, and nothing here leaves a secret on disk that ignite would not
// have left there anyway.
package harness

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"homelab/contractor/config"
	"homelab/details/hypervisorapi"
	"homelab/details/onepassword"
	"homelab/details/repopath"
)

// Site is which key in the config's sites map the tier under test is aimed
// at: HOMELAB_TEST_SITE, or the only site the config declares - the same
// rule as the contractor's -site, from the same function.
//
// It panics rather than guessing. With two sites declared and none named,
// a tier aimed at "whichever came first" would report on one site under a
// name that says nothing about which, and the other would go untested
// without anything saying so.
func Site() string {
	root, err := repopath.Root()
	if err != nil {
		panic(err)
	}
	site, err := config.ResolveSite(os.Getenv("HOMELAB_TEST_SITE"), filepath.Join(root, "config", "management.tpl.json"))
	if err != nil {
		panic("HOMELAB_TEST_SITE: " + err.Error())
	}
	return site
}

// RequireEnv fails the test immediately, naming every missing variable at
// once rather than one per re-run.
func RequireEnv(t *testing.T, names ...string) {
	t.Helper()
	var missing []string
	for _, n := range names {
		if os.Getenv(n) == "" {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("this tier needs %v set, and %v are missing", names, missing)
	}
}

// --- the rendered config ----------------------------------------------------

// The config types are the program's own, aliased rather than copied.
//
// This used to be a separate declaration, defended in a comment as an
// independent reader: "a test that parsed the file with the same code as the
// program under test would agree with that program about a misreading". It
// caught no misreading. When the object-storage block changed shape, the
// program's reader was updated and this copy was not; Go's decoder filled the
// missing fields with empty strings, and the nightly handed object storage an
// empty bucket name and empty credentials while its message blamed the vault.
//
// The copy was never a choice so much as a consequence: the program kept its
// config under internal/, which Go forbids another module to import. It now
// lives in homelab/contractor/config, and these tiers read the rendered config
// with the same reader the program uses - one building block, so a change to
// it reaches every consumer at once.
type (
	Config  = config.Config
	Site_   = config.Site
	Tunnel_ = config.Tunnel
	// Certificates_ is what a site gets its certificates with.
	Certificates_ = config.Certificates
)

// RenderedConfigPath is where the Render phase writes, overridable for a test
// run pointed at a second estate.
func RenderedConfigPath(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("HOMELAB_TEST_CONFIG"); p != "" {
		return p
	}
	return filepath.Join(repopath.RootOrFail(t), "config", "management.rendered.json")
}

// LoadConfig reads the rendered config, failing with the command that would
// produce it rather than a bare "no such file".
func LoadConfig(t *testing.T) *Config {
	t.Helper()
	path := RenderedConfigPath(t)
	// Stat, not read: this only decides which message a missing file gets.
	// Reading it is LoadRendered's job, so there is one reader.
	if _, err := os.Stat(path); err != nil {
		t.Fatalf(`no rendered config at %s.

These tiers read the same file the start button reads, so rendering it is the
setup step. The render task wipes what it wrote on its way out, so it is run
directly and told to keep it:

    task build:contractor
    GH_TOKEN=$(gh auth token) ./toolshed/contractor build-site -site %s -phase render -keep-on-failure

and wiping it again is the teardown:

    task clean-secrets SITE=%s

underlying error: %v`, path, Site(), Site(), err)
	}
	cfg, err := config.LoadRendered(path)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// SiteNetwork is the site under test with its addressing resolved - by the
// program's own ResolveSiteNetwork, so an address a test dials is the address
// the program built.
func SiteNetwork(t *testing.T) *config.SiteNetwork {
	t.Helper()
	net, err := config.ResolveSiteNetwork(LoadConfig(t), Site())
	if err != nil {
		t.Fatal(err)
	}
	return net
}

// Machines is every node this site builds, whatever its role.
//
// It was ControlPlaneCount + WorkerCount, kept here as a second copy of the
// answer config.SiteNetwork.AllMachineIPs already gave - and the copy had
// already fallen behind: it left out untrusted-zone machines, so the first
// zone declared would have failed a healthy cluster exactly as the Health
// phase did in #261 and this tier did in #262. The test beside it was named
// "counts every class" and checked two of the three.
func Machines(t *testing.T) int {
	t.Helper()
	return len(SiteNetwork(t).AllMachineIPs())
}

// StateBackups is where the Backup phase writes one root's age-encrypted state
// dumps, and the rclone environment that reaches them - both resolved exactly as the
// program resolves them: the state bucket from config.Buckets, its own
// credential rather than any other, and the folder and remote from the same
// declarations the Backup and Restore phases use.
//
// Every one of those used to be restated in the integration tier. When the
// state dumps moved to a bucket of their own, the restatement was left behind,
// and the check that exists to prove backups are healthy reported them broken.
func StateBackups(t *testing.T, root string) config.StateBackups {
	t.Helper()
	loc, err := config.StateBackupLocation(LoadConfig(t), Site(), root)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// Alerting is where the estate speaks when something goes wrong. Fleet-level,
// for the same reason the site is kept separate: a second site would report into
// the same place rather than somewhere new.
func Alerting(t *testing.T) config.Alerting {
	t.Helper()
	return LoadConfig(t).Alerting
}

// Tunnel is the fleet-level tunnel block: the vendor and the token that
// manages it. The member list is personal data and no test needs it.
func Tunnel(t *testing.T) Tunnel_ {
	t.Helper()
	return LoadConfig(t).Tunnel
}

// Certificates is the fleet-level certificates block: the vendor of the
// domain's records and the credential the estate granted for them.
func Certificates(t *testing.T) Certificates_ {
	t.Helper()
	return LoadConfig(t).Certificates
}

func SiteConfig(t *testing.T) Site_ {
	t.Helper()
	cfg := LoadConfig(t)
	site, ok := cfg.Sites[Site()]
	if !ok {
		t.Fatalf("the rendered config has no site %q; HOMELAB_TEST_SITE selects it", Site())
	}
	return site
}

// FirstHypervisor returns the node the phases themselves reach for when they
// need "any node in the cluster" - sorted by key, so it is the same one every
// run and the same one variables.tf picks.
func FirstHypervisor(t *testing.T) (hostname, ip string) {
	t.Helper()
	n := FirstHypervisorNode(t)
	return n.Hostname, n.IP
}

// FirstHypervisorNode is the same node with everything its config declares,
// its datastores included.
func FirstHypervisorNode(t *testing.T) config.Node {
	t.Helper()
	site := SiteConfig(t)
	keys := make([]string, 0, len(site.Hypervisor.Nodes))
	for k := range site.Hypervisor.Nodes {
		keys = append(keys, k)
	}
	if len(keys) == 0 {
		t.Fatalf("site %q declares no hypervisor nodes", Site())
	}
	slices.Sort(keys)
	return site.Hypervisor.Nodes[keys[0]]
}

// ControlPlaneIP is the address of control-plane node i, as the program
// derived it. It used to restate the formula - 10.<octet>.10.<100+i> - which
// is one more copy for the next addressing change to miss.
func ControlPlaneIP(t *testing.T, i int) string {
	t.Helper()
	ips := SiteNetwork(t).NodeIPs
	if i < 0 || i >= len(ips) {
		t.Fatalf("control-plane index %d is outside this site's %d node(s)", i, len(ips))
	}
	return ips[i]
}

// HypervisorClient reaches the hypervisor's API as the contractor does:
// verified against the authority the site's vault holds for it, and expecting
// the first node's own certificate.
//
// The tiers that talk to the hypervisor used to switch verification off, on
// the ground that the contractor did. It no longer does, and a test that kept
// doing so would send the API token to whatever answered at the address.
func HypervisorClient(t *testing.T, timeout time.Duration) *http.Client {
	t.Helper()
	node := FirstHypervisorNode(t)
	authority, err := onepassword.Read(hypervisorapi.AuthorityRef(Site()))
	if err != nil {
		t.Fatalf("the vault does not hold the hypervisor's authority (%s), so its API cannot be verified. "+
			"The hypervisor phase stores it: task configure-hypervisor SITE=%s\n%v", hypervisorapi.AuthorityRef(Site()), Site(), err)
	}
	client, err := hypervisorapi.Client(authority, node.Hostname, timeout)
	if err != nil {
		t.Fatalf("the hypervisor's authority in the vault cannot be used: %v", err)
	}
	return client
}
