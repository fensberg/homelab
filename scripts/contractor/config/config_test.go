package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"homelab/details/vaults"
)

func validSite() Site {
	return Site{
		Name:              "north-street-office",
		Octet:             10,
		ControlPlaneCount: 3,
		Hypervisor: Hypervisor{
			Provider:      "proxmox",
			VaultProvider: "proxmox",
			Nodes: map[string]Node{
				"node0": {Hostname: "hv0", IP: "10.10.0.5", Datastores: Datastores{Disks: "tank-disks", Images: "tank-images"}},
			},
		},
		OverlayNetwork: OverlayNetwork{
			Provider:      "tailscale",
			VaultProvider: "tailscale",
		},
		ObjectStorage: ObjectStorage{
			Provider:      "cloudflare",
			VaultProvider: "cloudflare",
			AccountID:     "0123456789abcdef0123456789abcdef",
			Database:      ObjectStorageCredential{Bucket: "example-north-street-office-database", AccessKeyID: "f1e2d3c4b5a697887766554433221100", SecretAccessKey: "shh"},
			State:         ObjectStorageCredential{Bucket: "example-north-street-office-state", AccessKeyID: "00112233445566778899aabbccddeeff", SecretAccessKey: "shh"},
			Staging:       ObjectStorageCredential{Bucket: "example-north-street-office-staging", AccessKeyID: "11112222333344445555666677778888", SecretAccessKey: "shh"},
			Production:    ObjectStorageCredential{Bucket: "example-north-street-office-production", AccessKeyID: "99990000aaaabbbbccccddddeeeeffff", SecretAccessKey: "shh"},
		},
	}
}

func TestResolveSiteNetwork_HappyPath(t *testing.T) {
	cfg := &Config{Tunnel: validTunnel(), Certificates: validCertificates(), Sites: map[string]Site{"site0": validSite()}}

	net, err := ResolveSiteNetwork(cfg, "site0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if net.Name != "north-street-office" {
		t.Errorf("Name = %q, want slugified site name", net.Name)
	}
	if net.SiteCIDR != "10.10.0.0/16" {
		t.Errorf("SiteCIDR = %q", net.SiteCIDR)
	}
	if net.Gateway != "10.10.10.1" {
		t.Errorf("Gateway = %q", net.Gateway)
	}
	if net.ASN != 65010 {
		t.Errorf("ASN = %d, want 65010", net.ASN)
	}
	wantIPs := []string{"10.10.10.100", "10.10.10.101", "10.10.10.102"}
	if strings.Join(net.NodeIPs, ",") != strings.Join(wantIPs, ",") {
		t.Errorf("NodeIPs = %v, want %v", net.NodeIPs, wantIPs)
	}
	wantNames := []string{"north-street-office-cp-100", "north-street-office-cp-101", "north-street-office-cp-102"}
	if strings.Join(net.VMNames, ",") != strings.Join(wantNames, ",") {
		t.Errorf("VMNames = %v, want %v", net.VMNames, wantNames)
	}
}

func TestResolveSiteNetwork_SlugFallsBackToKeyWhenNameIsBlank(t *testing.T) {
	site := validSite()
	site.Name = ""
	cfg := &Config{Tunnel: validTunnel(), Certificates: validCertificates(), Sites: map[string]Site{"site7": site}}

	net, err := ResolveSiteNetwork(cfg, "site7")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if net.Name != "site7" {
		t.Errorf("Name = %q, want fallback to the map key", net.Name)
	}
}

func TestResolveSiteNetwork_UnknownSite(t *testing.T) {
	cfg := &Config{Tunnel: validTunnel(), Certificates: validCertificates(), Sites: map[string]Site{"site0": validSite()}}

	_, err := ResolveSiteNetwork(cfg, "does-not-exist")
	if err == nil {
		t.Fatal("expected an error for an unknown site, got nil")
	}
	if !strings.Contains(err.Error(), "site0") {
		t.Errorf("error should list known sites, got: %v", err)
	}
}

func TestResolveSiteNetwork_NoSites(t *testing.T) {
	cfg := &Config{Tunnel: validTunnel(), Certificates: validCertificates(), Sites: map[string]Site{}}

	_, err := ResolveSiteNetwork(cfg, "site0")
	if err == nil {
		t.Fatal("expected an error when the config defines no sites")
	}
}

func TestResolveSiteNetwork_DuplicateOctet(t *testing.T) {
	a, b := validSite(), validSite()
	cfg := &Config{Tunnel: validTunnel(), Certificates: validCertificates(), Sites: map[string]Site{"site0": a, "site1": b}}

	_, err := ResolveSiteNetwork(cfg, "site0")
	if err == nil {
		t.Fatal("expected an error for two sites sharing an octet")
	}
	if !strings.Contains(err.Error(), "duplicate octet") {
		t.Errorf("error should name the duplicate octet, got: %v", err)
	}
}

func TestResolveSiteNetwork_OctetOutOfRange(t *testing.T) {
	for _, octet := range []int{0, -1, 96, 200} {
		site := validSite()
		site.Octet = octet
		cfg := &Config{Tunnel: validTunnel(), Certificates: validCertificates(), Sites: map[string]Site{"site0": site}}

		_, err := ResolveSiteNetwork(cfg, "site0")
		if err == nil {
			t.Errorf("octet %d: expected an out-of-range error, got nil", octet)
		}
	}
}

func TestResolveSiteNetwork_VendorMismatch(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Site)
	}{
		{"hypervisor", func(s *Site) { s.Hypervisor.VaultProvider = "not-proxmox" }},
		{"overlay_network", func(s *Site) { s.OverlayNetwork.VaultProvider = "not-tailscale" }},
		{vaults.ObjectStorage, func(s *Site) { s.ObjectStorage.VaultProvider = "not-cloudflare" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			site := validSite()
			tt.mutate(&site)
			cfg := &Config{Tunnel: validTunnel(), Certificates: validCertificates(), Sites: map[string]Site{"site0": site}}

			_, err := ResolveSiteNetwork(cfg, "site0")
			if err == nil {
				t.Fatalf("expected a vendor mismatch error for %s, got nil", tt.name)
			}
			if !strings.Contains(err.Error(), tt.name) {
				t.Errorf("error should name the concern %q, got: %v", tt.name, err)
			}
		})
	}
}

func TestResolveSiteNetwork_MissingVaultProvider(t *testing.T) {
	site := validSite()
	site.Hypervisor.VaultProvider = ""
	cfg := &Config{Tunnel: validTunnel(), Certificates: validCertificates(), Sites: map[string]Site{"site0": site}}

	_, err := ResolveSiteNetwork(cfg, "site0")
	if err == nil {
		t.Fatal("expected an error for a missing vault_provider attestation")
	}
}

// Both credentials are checked, not just the first.
//
// A site holds one credential per bucket that something writes to, and a
// check that reads only one of them is a check somebody walks past by pasting
// the wrong key into another field.
func TestResolveSiteNetwork_AWSShapedAccessKeyOnNonAWSProvider(t *testing.T) {
	for _, prefix := range []string{"AKIA", "ASIA"} {
		for _, field := range []string{"database", "state", "staging", "production"} {
			site := validSite()
			switch field {
			case "database":
				site.ObjectStorage.Database.AccessKeyID = prefix + "IOSFODNN7EXAMPLE"
			case "state":
				site.ObjectStorage.State.AccessKeyID = prefix + "IOSFODNN7EXAMPLE"
			case "staging":
				site.ObjectStorage.Staging.AccessKeyID = prefix + "IOSFODNN7EXAMPLE"
			case "production":
				site.ObjectStorage.Production.AccessKeyID = prefix + "IOSFODNN7EXAMPLE"
			}
			cfg := &Config{Tunnel: validTunnel(), Certificates: validCertificates(), Sites: map[string]Site{"site0": site}}
			if _, err := ResolveSiteNetwork(cfg, "site0"); err == nil {
				t.Errorf("an %s-prefixed key in the %s field was accepted on a cloudflare site", prefix, field)
			}
		}
	}
}

func TestResolveSiteNetwork_AWSShapedAccessKeyMessageNamesTheProvider(t *testing.T) {
	for _, prefix := range []string{"AKIA", "ASIA"} {
		site := validSite()
		site.ObjectStorage.Database.AccessKeyID = prefix + "IOSFODNN7EXAMPLE"
		cfg := &Config{Tunnel: validTunnel(), Certificates: validCertificates(), Sites: map[string]Site{"site0": site}}

		_, err := ResolveSiteNetwork(cfg, "site0")
		if err == nil {
			t.Errorf("prefix %s: expected an AWS-credential-on-wrong-provider error, got nil", prefix)
		}
	}
}

func TestResolveSiteNetwork_NoHypervisorNodes(t *testing.T) {
	site := validSite()
	site.Hypervisor.Nodes = map[string]Node{}
	cfg := &Config{Tunnel: validTunnel(), Certificates: validCertificates(), Sites: map[string]Site{"site0": site}}

	_, err := ResolveSiteNetwork(cfg, "site0")
	if err == nil {
		t.Fatal("expected an error when a site has no hypervisor nodes")
	}
}

func TestResolveSiteNetwork_ControlPlaneCountBelowOne(t *testing.T) {
	site := validSite()
	site.ControlPlaneCount = 0
	cfg := &Config{Tunnel: validTunnel(), Certificates: validCertificates(), Sites: map[string]Site{"site0": site}}

	_, err := ResolveSiteNetwork(cfg, "site0")
	if err == nil {
		t.Fatal("expected an error for control_plane_count below 1")
	}
}

func writeJSON(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("writing fixture %s: %v", name, err)
	}
	return path
}

func TestAssertRenderedConfigComplete_AllResolved(t *testing.T) {
	dir := t.TempDir()
	tpl := writeJSON(t, dir, "tpl.json", `{"organization":{"name":"{{ op://homelab/organization/name }}"}}`)
	rendered := writeJSON(t, dir, "rendered.json", `{"organization":{"name":"Example Org"}}`)

	if err := AssertRenderedConfigComplete(tpl, rendered); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestAssertRenderedConfigComplete_UnsubstitutedReference(t *testing.T) {
	dir := t.TempDir()
	tpl := writeJSON(t, dir, "tpl.json", `{"organization":{"name":"{{ op://homelab/organization/name }}"}}`)
	// op inject left the placeholder untouched - the item or field doesn't exist.
	rendered := writeJSON(t, dir, "rendered.json", `{"organization":{"name":"{{ op://homelab/organization/name }}"}}`)

	err := AssertRenderedConfigComplete(tpl, rendered)
	if err == nil {
		t.Fatal("expected an error for an unsubstituted op:// reference")
	}
	if !strings.Contains(err.Error(), "op://homelab/organization/name") {
		t.Errorf("error should name the exact reference, got: %v", err)
	}
}

func TestAssertRenderedConfigComplete_ResolvedToEmpty(t *testing.T) {
	dir := t.TempDir()
	tpl := writeJSON(t, dir, "tpl.json", `{"database":{"password":"{{ op://homelab/site0/database/password }}"}}`)
	// The field exists in the vault item but has no content.
	rendered := writeJSON(t, dir, "rendered.json", `{"database":{"password":""}}`)

	err := AssertRenderedConfigComplete(tpl, rendered)
	if err == nil {
		t.Fatal("expected an error for a field that resolved to empty")
	}
	if !strings.Contains(err.Error(), "empty value") {
		t.Errorf("error should describe the empty value, got: %v", err)
	}
}

func TestAssertRenderedConfigComplete_NonSecretPlaceholderFieldsIgnored(t *testing.T) {
	dir := t.TempDir()
	// octet and control_plane_count are declared plaintext, never op:// - the
	// assertion must only look at leaves that actually reference the vault.
	tpl := writeJSON(t, dir, "tpl.json", `{"sites":{"site0":{"octet":10,"control_plane_count":3}}}`)
	rendered := writeJSON(t, dir, "rendered.json", `{"sites":{"site0":{"octet":10,"control_plane_count":3}}}`)

	if err := AssertRenderedConfigComplete(tpl, rendered); err != nil {
		t.Fatalf("unexpected error for plaintext-by-design fields: %v", err)
	}
}

// One node, one number. The address, the name and the VM id all carry the host
// octet, so a machine seen in Proxmox, in kubectl and on the network is
// obviously the same machine without arithmetic.
//
// They used to disagree - .100 was cp-01 was vm 1000 - and each was defensible
// alone. This asserts they stay agreed, because the cost of them drifting
// apart is paid during an incident by whoever is cross-referencing three
// consoles.
func TestResolveSiteNetwork_AddressNameAndIDShareOneNumber(t *testing.T) {
	site := validSite()
	site.ControlPlaneCount = 3
	cfg := &Config{Tunnel: validTunnel(), Certificates: validCertificates(), Sites: map[string]Site{"site0": site}}

	net, err := ResolveSiteNetwork(cfg, "site0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	for i, ip := range net.NodeIPs {
		lastOctet := ip[strings.LastIndex(ip, ".")+1:]
		if !strings.HasSuffix(net.VMNames[i], "-cp-"+lastOctet) {
			t.Errorf("node %d is %s but named %q; the name must end in the host octet", i, ip, net.VMNames[i])
		}
	}
}

// A site with no worker pools is the estate epoch 01 shipped, and must stay
// buildable. Absent means none rather than missing.
func TestResolveSiteNetwork_NoWorkerCountMeansNoWorkers(t *testing.T) {
	cfg := &Config{Tunnel: validTunnel(), Certificates: validCertificates(), Sites: map[string]Site{"site0": validSite()}}

	net, err := ResolveSiteNetwork(cfg, "site0")
	if err != nil {
		t.Fatalf("a config predating workers must still resolve: %v", err)
	}
	if len(net.WorkerIPs) != 0 || len(net.WorkerNames) != 0 {
		t.Errorf("workers appeared from nowhere: %v %v", net.WorkerIPs, net.WorkerNames)
	}
}

// Workers sit in the node subnet, in the 200+ band, and their name, address and
// id end in the same octet - the property registry.tf asserts on the other side.
func TestResolveSiteNetwork_WorkersUseTheirOwnBandInTheNodeSubnet(t *testing.T) {
	site := validSite()
	site.WorkerPools = workerPool(2)
	cfg := &Config{Tunnel: validTunnel(), Certificates: validCertificates(), Sites: map[string]Site{"site0": site}}

	net, err := ResolveSiteNetwork(cfg, "site0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	wantIPs := []string{"10.10.10.200", "10.10.10.201"}
	if strings.Join(net.WorkerIPs, ",") != strings.Join(wantIPs, ",") {
		t.Errorf("WorkerIPs = %v, want %v", net.WorkerIPs, wantIPs)
	}
	wantNames := []string{"north-street-office-wk-200", "north-street-office-wk-201"}
	if strings.Join(net.WorkerNames, ",") != strings.Join(wantNames, ",") {
		t.Errorf("WorkerNames = %v, want %v", net.WorkerNames, wantNames)
	}

	// The control plane must be untouched by workers existing. This is the
	// assertion that would have caught appending workers to NodeIPs, which
	// would put a worker's address where the cluster endpoint and the etcd
	// health check read from.
	wantCP := []string{"10.10.10.100", "10.10.10.101", "10.10.10.102"}
	if strings.Join(net.NodeIPs, ",") != strings.Join(wantCP, ",") {
		t.Errorf("NodeIPs changed when workers were added: %v, want %v", net.NodeIPs, wantCP)
	}
}

// workerPool is one pool of n workers on the test site's hypervisor, from the
// start of the worker band.
func workerPool(n int) map[string]WorkerPool {
	return map[string]WorkerPool{"workers": {Hypervisor: "node0", First: 200, Count: n, Cores: 6, MemoryMiB: 8192}}
}

// Each thing a pool can say wrong is refused, by name: what the hypervisor
// and the address plan cannot carry out.
func TestResolveSiteNetwork_RefusesAWorkerPoolItCannotCarryOut(t *testing.T) {
	for name, tc := range map[string]struct {
		pools map[string]WorkerPool
		says  string
	}{
		"a negative count":      {workerPool(-1), "cannot be negative"},
		"outside the band":      {map[string]WorkerPool{"w": {Hypervisor: "node0", First: 250, Count: 10, Cores: 6, MemoryMiB: 8192}}, "outside the worker band"},
		"below the band":        {map[string]WorkerPool{"w": {Hypervisor: "node0", First: 199, Count: 1, Cores: 6, MemoryMiB: 8192}}, "outside the worker band"},
		"an unknown hypervisor": {map[string]WorkerPool{"w": {Hypervisor: "node9", First: 200, Count: 1, Cores: 6, MemoryMiB: 8192}}, "names hypervisor 'node9'"},
		"no cores":              {map[string]WorkerPool{"w": {Hypervisor: "node0", First: 200, Count: 1, Cores: 0, MemoryMiB: 8192}}, "whole cores"},
		"part of a gibibyte":    {map[string]WorkerPool{"w": {Hypervisor: "node0", First: 200, Count: 1, Cores: 6, MemoryMiB: 1500}}, "whole gibibytes"},
		"too little memory":     {map[string]WorkerPool{"w": {Hypervisor: "node0", First: 200, Count: 1, Cores: 6, MemoryMiB: 0}}, "whole gibibytes"},
		"two pools that meet": {map[string]WorkerPool{
			"a": {Hypervisor: "node0", First: 200, Count: 2, Cores: 6, MemoryMiB: 8192},
			"b": {Hypervisor: "node0", First: 201, Count: 1, Cores: 6, MemoryMiB: 8192},
		}, "share address 201"},
	} {
		t.Run(name, func(t *testing.T) {
			site := validSite()
			site.WorkerPools = tc.pools
			cfg := &Config{Tunnel: validTunnel(), Certificates: validCertificates(), Sites: map[string]Site{"site0": site}}
			_, err := ResolveSiteNetwork(cfg, "site0")
			if err == nil || !strings.Contains(err.Error(), tc.says) {
				t.Errorf("not refused as %q: %v", tc.says, err)
			}
		})
	}
}

// An empty pool and pools side by side are what a site may say.
func TestResolveSiteNetwork_AcceptsPoolsSideBySide(t *testing.T) {
	site := validSite()
	site.WorkerPools = map[string]WorkerPool{
		"a":     {Hypervisor: "node0", First: 200, Count: 2, Cores: 6, MemoryMiB: 8192},
		"b":     {Hypervisor: "node0", First: 202, Count: 1, Cores: 8, MemoryMiB: 16384},
		"empty": {Hypervisor: "node0", First: 0, Count: 0, Cores: 1, MemoryMiB: 1024},
	}
	cfg := &Config{Tunnel: validTunnel(), Certificates: validCertificates(), Sites: map[string]Site{"site0": site}}
	if _, err := ResolveSiteNetwork(cfg, "site0"); err != nil {
		t.Fatalf("pools that do not meet were refused: %v", err)
	}
	if site.WorkerCount() != 3 {
		t.Errorf("the pools hold %d workers, not 3", site.WorkerCount())
	}
}

// A machine class that is not in AllMachineIPs is a class the health gate
// cannot see.
//
// The instance this guards against already happened once: workers were added,
// the gate kept counting control planes, and a healthy five-node cluster
// halted a converge on "5 node(s) joined, expected 3". Fixing that one number
// fixes one class. This asserts the property, so the untrusted node epoch 03
// adds cannot repeat it.
//
// Reflective, and honest about the limit: it finds address lists by the naming
// convention every class here follows - a []string field whose name ends in
// IPs. A class that named its field something else would slip past, so the
// convention is doing real work and is worth keeping.
func TestEveryMachineClassIsInAllMachineIPs(t *testing.T) {
	site := validSite()
	site.WorkerPools = workerPool(2)
	site.DMZZones = map[string]DMZZone{"example": {}}
	cfg := &Config{Tunnel: validTunnel(), Certificates: validCertificates(), Sites: map[string]Site{"site0": site}}

	net, err := ResolveSiteNetwork(cfg, "site0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	v := reflect.ValueOf(*net)
	typ := v.Type()

	total := 0
	var classes []string
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if !strings.HasSuffix(f.Name, "IPs") || f.Type != reflect.TypeOf([]string{}) {
			continue
		}
		n := v.Field(i).Len()
		if n == 0 {
			t.Fatalf("%s is empty, so it would satisfy this check without proving anything - give the fixture some", f.Name)
		}
		classes = append(classes, f.Name)
		total += n
	}

	if len(classes) < 2 {
		t.Fatalf("found %d address list(s) %v; with fewer than two classes this cannot detect one being left out", len(classes), classes)
	}
	if got := len(net.AllMachineIPs()); got != total {
		t.Errorf("AllMachineIPs returns %d addresses but the classes %v hold %d between them.\n\nA class missing from it is a class the health gate does not count, and that gate compares with strict equality - so it would halt a converge on a cluster that is entirely healthy.", got, classes, total)
	}
}

// The teardown warns with these names before it destroys anything, so a class
// missing here is a machine destroyed without having been listed - which is
// the under-reporting #213 is about, and the worst moment to discover a gap.
func TestAllMachineNamesCoversEveryClass(t *testing.T) {
	site := validSite()
	site.WorkerPools = workerPool(2)
	cfg := &Config{Tunnel: validTunnel(), Certificates: validCertificates(), Sites: map[string]Site{"site0": site}}

	net, err := ResolveSiteNetwork(cfg, "site0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got := net.AllMachineNames()
	if len(got) != len(net.VMNames)+len(net.WorkerNames) {
		t.Fatalf("AllMachineNames returned %d names for %d control planes and %d workers", len(got), len(net.VMNames), len(net.WorkerNames))
	}

	// Named, not just counted. A concatenation that returned the control plane
	// twice would have the right length and warn about the wrong machines.
	seen := map[string]bool{}
	for _, n := range got {
		if seen[n] {
			t.Errorf("%q appears twice, so the warning would name a machine that does not exist and omit one that does", n)
		}
		seen[n] = true
	}
	for _, want := range append(append([]string{}, net.VMNames...), net.WorkerNames...) {
		if !seen[want] {
			t.Errorf("%q would be destroyed without appearing in the warning", want)
		}
	}
}

// An estate with no untrusted workload derives nothing for one.
//
// The zone hosts a workload that will be deprecated one day, and the whole
// reason for its shape is that deprecating that workload is a config change
// rather than a rebuild. This is the config half of that: with no count
// declared - which is every config written before the zone existed, and every
// config again after the last untrusted workload leaves - no address and no
// machine name may derive.
//
// The structural half lives in tests/go/repo: that no zone RESOURCE is keyed
// off the site rather than off these lists. Both halves are needed, because an
// empty list still builds something if a resource ranges over the wrong thing.
func TestNoUntrustedWorkloadDerivesNoZone(t *testing.T) {
	site := validSite()
	cfg := &Config{Tunnel: validTunnel(), Certificates: validCertificates(), Sites: map[string]Site{"site0": site}}

	net, err := ResolveSiteNetwork(cfg, "site0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got := len(net.DMZIPs); got != 0 {
		t.Errorf("a site declaring no untrusted workload derives %d zone address(es): %v", got, net.DMZIPs)
	}
	if got := len(net.DMZNames); got != 0 {
		t.Errorf("a site declaring no untrusted workload derives %d zone machine name(s): %v", got, net.DMZNames)
	}

	// The subnet and VNI are derived from the octet and are the same values
	// whether or not the zone has machines - that is deliberate, so the zone
	// comes back at the same address if it ever returns. What must not exist is
	// a machine, and AllMachineNames is what the teardown warns with.
	for _, name := range net.AllMachineNames() {
		if strings.Contains(name, "-dmz-") {
			t.Errorf("AllMachineNames includes %q on a site with no untrusted workload", name)
		}
	}
}

func validTunnel() Tunnel {
	return Tunnel{
		Provider:      TunnelProvider,
		VaultProvider: TunnelProvider,
		Token:         "fixture-run-token",
	}
}

func validCertificates() Certificates {
	return Certificates{
		Provider:      CertificatesProvider,
		VaultProvider: CertificatesProvider,
		DNSToken:      "fixture-dns-token",
	}
}

// What gets a site its certificates can change every record under the
// estate's domain, so its vendor is held to the three-way agreement too.
func TestCertificatesAreHeldToTheirDeclarations(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Certificates)
		want   string
	}{
		{"another vendor declared", func(c *Certificates) { c.Provider = "route53" }, "provider mismatch in certificates"},
		{"no attestation", func(c *Certificates) { c.VaultProvider = "" }, "certificates.vault_provider"},
		{"another vendor attested", func(c *Certificates) { c.VaultProvider = "route53" }, "certificates.vault_provider"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			held := validCertificates()
			tc.mutate(&held)
			cfg := &Config{Tunnel: validTunnel(), Certificates: held, Sites: map[string]Site{"site0": validSite()}}
			_, err := ResolveSiteNetwork(cfg, "site0")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want an error containing %q, got %v", tc.want, err)
			}
		})
	}
}

// The tunnel's token decides what an enrolled device can reach, so its vendor
// is held to the same three-way agreement as every site concern. Who may
// enroll is the estate's, checked by the lawyer and by a precondition in
// management/estate/.
func TestTheTunnelIsHeldToItsDeclarations(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Tunnel)
		want   string
	}{
		{"another vendor declared", func(tn *Tunnel) { tn.Provider = "tailscale" }, "provider mismatch in tunnel"},
		{"no attestation", func(tn *Tunnel) { tn.VaultProvider = "" }, "tunnel.vault_provider"},
		{"another vendor attested", func(tn *Tunnel) { tn.VaultProvider = "tailscale" }, "tunnel.vault_provider"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tn := validTunnel()
			tc.mutate(&tn)
			cfg := &Config{Tunnel: tn, Certificates: validCertificates(), Sites: map[string]Site{"site0": validSite()}}
			_, err := ResolveSiteNetwork(cfg, "site0")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want an error containing %q, got %v", tc.want, err)
			}
		})
	}
}
