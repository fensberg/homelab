package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"homelab/details/deliveries"
	"homelab/details/envfile"
)

const suppliersFixture = `egress:
  - job: x.yml/y
    policy: block

tools:
  - source: bridgecrewio/checkov
    version: CHECKOV_VERSION
    pypi: checkov
    reason: >-
      Policy scanning.
  - source: hadolint/hadolint
    version: HADOLINT_VERSION
    fetch: https://github.com/hadolint/hadolint/releases/download/v{version}/hadolint-linux-x86_64
    reason: A binary, not a Python package.
  - source: example/undelivered
    version: UNDELIVERED_VERSION
    reason: Declares no kind, so it is not ordered.
  - source: pre-commit/pre-commit
    version: PRE_COMMIT_VERSION
    pypi: pre-commit
  - source: example/Schema-Catalog
    version: SCHEMAS_VERSION
    schema: >-
      https://example.com/{version}/a/one.json
      https://example.com/{version}/b/two.json

hooks:
  - repo: https://example.com/hook
`

const fixtureVersions = "CHECKOV_VERSION=3.3.17\nPRE_COMMIT_VERSION=4.6.2\nHADOLINT_VERSION=2.15.1\nSCHEMAS_VERSION=abc\n"

func TestDeliveriesAreReadFromTheToolsSectionOnly(t *testing.T) {
	got, err := deliveriesIn(suppliersFixture, envfile.Parse(fixtureVersions))
	if err != nil {
		t.Fatal(err)
	}
	want := []declaredDelivery{
		{"fetch", "hadolint", "hadolint/hadolint", "https://github.com/hadolint/hadolint/releases/download/v{version}/hadolint-linux-x86_64", "", "HADOLINT_VERSION", "2.15.1", false},
		{"pypi", "checkov", "bridgecrewio/checkov", "checkov", "", "CHECKOV_VERSION", "3.3.17", false},
		{"pypi", "pre-commit", "pre-commit/pre-commit", "pre-commit", "", "PRE_COMMIT_VERSION", "4.6.2", false},
		{"schema", "schema-catalog", "example/Schema-Catalog", "https://example.com/{version}/a/one.json https://example.com/{version}/b/two.json", "", "SCHEMAS_VERSION", "abc", false},
	}
	if len(got) != len(want) {
		t.Fatalf("want the four entries declaring a kind, got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("entry %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestADeliveryThatCannotBeOrderedIsRefused(t *testing.T) {
	_, err := deliveriesIn(suppliersFixture, map[string]string{"CHECKOV_VERSION": "3.3.17", "HADOLINT_VERSION": "1", "SCHEMAS_VERSION": "abc", "PRE_COMMIT_VERSION": ""})
	if err == nil || !strings.Contains(err.Error(), "PRE_COMMIT_VERSION") || !strings.Contains(err.Error(), "sets to nothing") {
		t.Fatalf("want a refusal naming the key set to nothing, got %v", err)
	}
	_, err = deliveriesIn("tools:\n  - source: a/b\n    pypi: b\n", nil)
	if err == nil || !strings.Contains(err.Error(), "no version:") {
		t.Fatalf("want a refusal for an entry with no version:, got %v", err)
	}
	_, err = deliveriesIn("tools:\n  - source: a/b\n    version: B\n    pypi: b\n    fetch: https://x/b\n", map[string]string{"B": "1"})
	if err == nil || !strings.Contains(err.Error(), "arrives one way") {
		t.Fatalf("want a refusal for an entry declaring two kinds, got %v", err)
	}
}

// A new supplier comes alone, before its version and hashes (#1104): an entry
// whose version versions.env does not set is approved and not ordered, and
// ordering leaves it out of the lock rather than refusing every other order.
func TestAToolApprovedAndNotOrderedIsLeftOutOfTheOrder(t *testing.T) {
	got, err := deliveriesIn(suppliersFixture, map[string]string{"CHECKOV_VERSION": "3.3.17", "HADOLINT_VERSION": "1", "SCHEMAS_VERSION": "abc"})
	if err != nil {
		t.Fatalf("a tool approved and not yet ordered refused the order: %v", err)
	}
	var waiting []string
	for _, d := range got {
		if d.Unordered {
			waiting = append(waiting, d.Name+" "+d.VersionKey)
		}
	}
	if len(waiting) != 1 || waiting[0] != "pre-commit PRE_COMMIT_VERSION" {
		t.Fatalf("want pre-commit alone waiting on PRE_COMMIT_VERSION, got %v", waiting)
	}
}

func TestAFetchURLIsHTTPSOnceTheVersionIsIn(t *testing.T) {
	for spec, want := range map[string]string{
		"https://example.com/v{version}/b-{version}.tar.gz": "https://example.com/v1.2/b-1.2.tar.gz",
		"https://example.com/install.sh":                    "https://example.com/install.sh",
	} {
		if got, err := fetchURL("a/b", spec, "1.2"); err != nil || got != want {
			t.Errorf("fetchURL(%q) = %q, %v; want %q", spec, got, err, want)
		}
	}
	for _, spec := range []string{"http://example.com/b", "file:///etc/passwd", "https://example.com/{VERSION}", "b-{version}", "https:///nohost"} {
		if _, err := fetchURL("a/b", spec, "1.2"); err == nil {
			t.Errorf("fetchURL(%q) must be refused", spec)
		}
	}
}

func TestFetchHashesExactlyWhatWasServed(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			_, _ = w.Write([]byte("hello"))
		case "/empty":
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	saved := http.DefaultTransport
	http.DefaultTransport = srv.Client().Transport
	defer func() { http.DefaultTransport = saved }()

	got, err := fetchHash(srv.URL + "/ok")
	if err != nil || got != "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824" {
		t.Fatalf("fetchHash = %q, %v; want the SHA256 of \"hello\"", got, err)
	}
	if _, err := fetchHash(srv.URL + "/missing"); err == nil {
		t.Error("a 404 must be refused, not hashed")
	}
	if _, err := fetchHash(srv.URL + "/empty"); err == nil {
		t.Error("an empty file must be refused: its hash locks nothing")
	}
}

func TestVersionsAreReadAsKeyValuePairs(t *testing.T) {
	got := envfile.Parse("# comment\nA_VERSION=1.2\n\nB_SHA256 = abc\nnot a pair\n")
	if got["A_VERSION"] != "1.2" || got["B_SHA256"] != "abc" || len(got) != 2 {
		t.Fatalf("got %v", got)
	}
}

func TestNamesAreNormalisedPerPEP503(t *testing.T) {
	for in, want := range map[string]string{"PyYAML": "pyyaml", "ruamel.yaml": "ruamel-yaml", "a__b--c": "a-b-c"} {
		if got := normalizeName(in); got != want {
			t.Errorf("normalizeName(%q) = %q, want %q", in, got, want)
		}
	}
}

// resolver answers for uv: a line for each tool and each package it brings.
// It notes what it was asked for, all at once.
func resolver(asked *[]string, brings map[string][]string) sectionsFunc {
	return func(tools []declaredDelivery) (out []lockSection, err error) {
		var all []string
		for _, d := range tools {
			all = append(all, d.Name+"=="+d.Version)
			s := lockSection{Kind: d.Kind, Name: d.Name, VersionKey: d.VersionKey, Version: d.Version}
			for _, line := range append([]string{d.Name + "==" + d.Version}, brings[d.Name]...) {
				s.Lines = append(s.Lines, line+" --hash=sha256:h")
			}
			out = append(out, s)
		}
		*asked = append(*asked, strings.Join(all, " "))
		return out, nil
	}
}

// The whole path, with uv and every download replaced.
func TestTheLockIsRenderedFromTheDeclarations(t *testing.T) {
	root := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(root, "scripts"), 0o755))
	must(os.WriteFile(filepath.Join(root, suppliersPath), []byte(suppliersFixture), 0o644))
	must(os.WriteFile(filepath.Join(root, versionsPath), []byte(fixtureVersions+"\nENGINE_VERSION=7\n"), 0o644))

	var asked []string
	resolve := resolver(&asked, map[string][]string{"checkov": {"cfgv==3.4.0"}, "pre-commit": {"cfgv==3.4.0"}})
	var fetched []string
	fetch := func(u string) (string, error) { fetched = append(fetched, u); return "f-hash", nil }

	got, err := renderDeliveriesLock(root, resolve, fetch)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(asked, []string{"checkov==3.3.17 pre-commit==4.6.2"}) {
		t.Fatalf("resolution was asked %v", asked)
	}
	for _, want := range []string{
		"# [pypi: checkov CHECKOV_VERSION=3.3.17]\ncheckov==3.3.17 --hash=sha256:h\ncfgv==3.4.0 --hash=sha256:h\n# [end]\n",
		"# [pypi: pre-commit PRE_COMMIT_VERSION=4.6.2]\npre-commit==4.6.2 --hash=sha256:h\ncfgv==3.4.0 --hash=sha256:h\n# [end]\n",
		"# [fetch: hadolint HADOLINT_VERSION=2.15.1]\nhttps://github.com/hadolint/hadolint/releases/download/v2.15.1/hadolint-linux-x86_64 --hash=sha256:f-hash\n# [end]\n",
		"# [schema: schema-catalog SCHEMAS_VERSION=abc]\nhttps://example.com/abc/a/one.json --hash=sha256:f-hash\nhttps://example.com/abc/b/two.json --hash=sha256:f-hash\n# [end]\n",
		"GENERATED - do not edit",
		"# [elsewhere: engine-version ENGINE_VERSION=7]\n# [end]\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("lock is missing:\n%s\n\ngot:\n%s", want, got)
		}
	}

	if len(fetched) != 3 {
		t.Fatalf("want one fetch for hadolint and one per schema, got %v", fetched)
	}

	// Ordered again, a file whose version and address are the lock's is kept as
	// it is there and not downloaded. One whose version moved is downloaded.
	held := func(file, hash string) string { return "https://" + file + " --hash=sha256:" + hash + "\n" }
	const one, two = "example.com/abc/a/one.json", "example.com/abc/b/two.json"
	hash := strings.Repeat("a", 64)
	must(os.WriteFile(filepath.Join(root, lockPath), []byte("# [fetch: hadolint HADOLINT_VERSION=2.0.0]\n"+
		held("github.com/hadolint/hadolint/releases/download/v2.15.1/hadolint-linux-x86_64", hash)+"# [end]\n"+
		"# [schema: schema-catalog SCHEMAS_VERSION=abc]\n"+held(one, hash)+held(two, "cut-short")+"# [end]\n"), 0o644))
	fetched = nil
	again, err := renderDeliveriesLock(root, resolve, fetch)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(again, held(one, hash)+held(two, "f-hash")) || len(fetched) != 2 || !strings.Contains(fetched[0], "hadolint") {
		t.Errorf("downloaded %v, want hadolint, which moved, and the one file with no whole hash:\n%s", fetched, again)
	}
	must(os.WriteFile(filepath.Join(root, lockPath), []byte("# [fetch: a A_VERSION=1]\n"), 0o644))
	if _, err := renderDeliveriesLock(root, resolve, fetch); err == nil {
		t.Error("a lock that cannot be read was taken as holding nothing")
	}
	must(os.Remove(filepath.Join(root, lockPath)))

	// Every way the inputs can make a lock untrustworthy is a refusal.
	broken := func([]declaredDelivery) ([]lockSection, error) { return nil, errors.New("uv broke") }
	if _, err := renderDeliveriesLock(root, broken, fetch); err == nil || !strings.Contains(err.Error(), "uv broke") {
		t.Errorf("a failed resolution must be refused, got %v", err)
	}
	if _, err := renderDeliveriesLock(root, resolve, func(string) (string, error) { return "", errors.New("gone") }); err == nil {
		t.Error("a failed fetch must be refused")
	}
	must(os.WriteFile(filepath.Join(root, suppliersPath), []byte("tools:\n  - source: a/b\n    version: X\n"), 0o644))
	if _, err := renderDeliveriesLock(root, resolve, fetch); err == nil || !strings.Contains(err.Error(), "nothing to order") {
		t.Errorf("no declared delivery must be refused, got %v", err)
	}
}

// A tool whose binary is not named for its repository says so, and the lock
// section - which is what take-delivery.sh is asked for - carries that name.
// fluxcd/flux2 ships a binary called flux; named flux2, its archive holds no
// such file and every install is refused.
func TestABinaryNamedUnlikeItsRepositoryIsDeliveredByThatName(t *testing.T) {
	suppliers := "tools:\n  - source: fluxcd/flux2\n    version: " + deliveries.FluxVersion + "\n    binary: flux\n" +
		"    fetch: https://github.com/fluxcd/flux2/releases/download/v{version}/flux_{version}_linux_amd64.tar.gz\n"
	got, err := deliveriesIn(suppliers, map[string]string{deliveries.FluxVersion: "2.7.1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "flux" {
		t.Fatalf("want one delivery named flux, got %+v", got)
	}
}

// A library is resolved in the one resolution with the tools that import it,
// and its section keeps its own kind, which is what tells take-delivery.sh to
// give it nothing on PATH.
func TestALibraryIsResolvedWithTheToolsThatImportIt(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	suppliers := "tools:\n" +
		"  - source: ansible/ansible\n    version: ANSIBLE_CORE_VERSION\n    pypi: ansible-core\n" +
		"  - source: kubernetes-client/python\n    version: LIB_VERSION\n    library: kubernetes\n"
	for p, body := range map[string]string{suppliersPath: suppliers, versionsPath: "ANSIBLE_CORE_VERSION=2.21.3\nLIB_VERSION=4.2.0\n"} {
		if err := os.WriteFile(filepath.Join(root, p), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var asked []string
	resolve := resolver(&asked, map[string][]string{"kubernetes": {"cfgv==3.4.0"}})
	fetch := func(string) (string, error) { return "f-hash", nil }
	got, err := renderDeliveriesLock(root, resolve, fetch)
	if err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || !strings.Contains(asked[0], "kubernetes==4.2.0") || !strings.Contains(asked[0], "ansible-core==2.21.3") {
		t.Errorf("the library was not resolved in one resolution with the tool: %v", asked)
	}
	for _, want := range []string{
		"# [library: kubernetes LIB_VERSION=4.2.0]\nkubernetes==4.2.0 --hash=sha256:h\ncfgv==3.4.0 --hash=sha256:h\n# [end]\n",
		"# [pypi: ansible-core ANSIBLE_CORE_VERSION=2.21.3]\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("lock is missing:\n%s\n\ngot:\n%s", want, got)
		}
	}
}

// A tool approved before versions.env pins it is approved, not ordered: the
// lock gets no section for it, and nothing is fetched on its behalf.
func TestAToolApprovedAndNotOrderedGetsNoSection(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	unpinned := strings.Replace(fixtureVersions, "HADOLINT_VERSION=2.15.1\n", "", 1)
	for path, body := range map[string]string{suppliersPath: suppliersFixture, versionsPath: unpinned} {
		if err := os.WriteFile(filepath.Join(root, path), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var asked []string
	resolve := resolver(&asked, nil)
	var fetched []string
	fetch := func(u string) (string, error) { fetched = append(fetched, u); return "f-hash", nil }

	got, err := renderDeliveriesLock(root, resolve, fetch)
	if err != nil {
		t.Fatalf("a tool approved and not yet ordered refused the order: %v", err)
	}
	if strings.Contains(got, "hadolint") {
		t.Errorf("the lock has a section for a tool nothing pins:\n%s", got)
	}
	for _, u := range fetched {
		if strings.Contains(u, "hadolint") {
			t.Errorf("fetched %s for a tool nothing pins", u)
		}
	}
	if !strings.Contains(got, "# [pypi: checkov CHECKOV_VERSION=3.3.17]") {
		t.Errorf("the pinned tools were not ordered:\n%s", got)
	}
}
