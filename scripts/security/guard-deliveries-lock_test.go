package main

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	thelock "homelab/details/deliveries"
)

const lockSuppliers = `egress:
  - job: x.yml/y
    policy: block

tools:
  - source: bridgecrewio/checkov
    version: CHECKOV_VERSION
    pypi: checkov
  - source: hadolint/hadolint
    version: HADOLINT_VERSION
    fetch: https://github.com/hadolint/hadolint/releases/download/v{version}/hadolint-linux-x86_64
  - source: pre-commit/pre-commit
    version: PRE_COMMIT_VERSION
    pypi: pre-commit
  - source: example/undelivered
    version: UNDELIVERED_VERSION
  - source: example/Schema-Catalog
    version: SCHEMAS_VERSION
    schema: >-
      https://example.com/{version}/a/one.json
      https://example.com/{version}/b/two.json

hooks:
  - repo: https://example.com/hook
`

const lockVersions = "CHECKOV_VERSION=3.3.17\nPRE_COMMIT_VERSION=4.6.2\nHADOLINT_VERSION=2.15.1\nSCHEMAS_VERSION=abc\n"

var (
	hashA = strings.Repeat("a", 64)
	hashB = strings.Repeat("b", 64)
	hashC = strings.Repeat("c", 64)
	hashD = strings.Repeat("d", 64)
)

var goodLock = `# header
# [fetch: hadolint HADOLINT_VERSION=2.15.1]
https://github.com/hadolint/hadolint/releases/download/v2.15.1/hadolint-linux-x86_64 --hash=sha256:` + hashD + `
# [end]
# [pypi: checkov CHECKOV_VERSION=3.3.17]
checkov==3.3.17 --hash=sha256:` + hashA + `
pyyaml==6.0.3 --hash=sha256:` + hashB + `
# [end]
# [pypi: pre-commit PRE_COMMIT_VERSION=4.6.2]
pre-commit==4.6.2 --hash=sha256:` + hashC + `
# [end]
# [schema: schema-catalog SCHEMAS_VERSION=abc]
https://example.com/abc/a/one.json --hash=sha256:` + hashA + `
https://example.com/abc/b/two.json --hash=sha256:` + hashB + `
# [end]
`

// uvsOf is the two files of uv's a lock's Python sections would be written
// from.
func uvsOf(lock string) (project, packages string) {
	project = "[dependency-groups]\n"
	sections, _ := thelock.Parse(lock)
	seen := map[string]bool{}
	for _, key := range slices.Sorted(maps.Keys(sections)) {
		s := sections[key]
		if s.Kind != "pypi" && s.Kind != "library" {
			continue
		}
		project += thelock.PythonTool(s.Name, s.Version) + "\n"
		for _, l := range s.Lines {
			pinned, hashes, _ := strings.Cut(l, " ")
			name, version, _ := strings.Cut(pinned, "==")
			if !seen[name] {
				seen[name] = true
				packages += uvPackage(name, version, strings.TrimPrefix(hashes, "--hash=sha256:"))
			}
		}
	}
	return project, "version = 1\n" + packages
}

// uvPackage is one package as uv writes it in its lock.
func uvPackage(name, version, hash string) string {
	return "\n[[package]]\nname = \"" + name + "\"\nversion = \"" + version + "\"\nsource = { registry = \"https://pypi.org/simple\" }\nwheels = [\n" +
		"    { url = \"https://files.pythonhosted.org/a.whl\", hash = \"sha256:" + hash + "\", size = 1, upload-time = \"2026-01-01T00:00:00Z\" },\n]\n"
}

// uv chooses what the Python tools bring, so what is installed is what its
// lock holds, and what it was asked for is what versions.env pins.
func TestThePythonPackagesAreTheOnesUVChose(t *testing.T) {
	for name, c := range map[string]struct{ file, find, to, want string }{
		"as uv has them":                 {thelock.PythonLockPath, "", "", ""},
		"a tool asked for at another":    {thelock.PythonProjectPath, "checkov==3.3.17", "checkov==3.3.16", "checkov is pinned at 3.3.17, and scripts/python/pyproject.toml does not ask uv for that"},
		"a package uv moved":             {thelock.PythonLockPath, `version = "6.0.3"`, `version = "6.0.4"`, `checkov brings pyyaml==6.0.3, and scripts/python/uv.lock has pyyaml at "6.0.4"`},
		"a package with another file":    {thelock.PythonLockPath, hashB, hashD, `scripts/python/uv.lock has pyyaml at "6.0.3" or with other files`},
		"a package uv does not hold":     {thelock.PythonLockPath, `name = "pyyaml"`, `name = "yaml"`, `scripts/python/uv.lock has pyyaml at ""`},
		"a lock that cannot be read":     {thelock.PythonLockPath, "[[package]]", "[[parcel]]", "scripts/python/uv.lock cannot be read: it holds no package"},
		"no lock of uv's":                {thelock.PythonLockPath, "all", "", "uv.lock: no such file"},
		"nothing that says what it asks": {thelock.PythonProjectPath, "all", "", "pyproject.toml: no such file"},
	} {
		t.Run(name, func(t *testing.T) {
			root := writeLockFixture(t, lockSuppliers, lockVersions, goodLock)
			file := filepath.Join(root, c.file)
			body, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if c.find == "all" {
				err = os.Remove(file)
			} else {
				err = os.WriteFile(file, []byte(strings.ReplaceAll(string(body), c.find, c.to)), 0o644)
			}
			if err != nil {
				t.Fatal(err)
			}
			findings, err := checkDeliveriesLock(root)
			if err != nil || !strings.Contains(strings.Join(findings, "\n"), c.want) || (c.want == "") != (len(findings) == 0) {
				t.Errorf("found %q (%v), want %q", findings, err, c.want)
			}
		})
	}
}

func writeLockFixture(t *testing.T, suppliers, versions, lock string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	project, packages := uvsOf(lock)
	if err := os.MkdirAll(filepath.Join(root, filepath.Dir(thelock.PythonLockPath)), 0o755); err != nil {
		t.Fatal(err)
	}
	for p, body := range map[string]string{suppliersPath: suppliers, versionsPath: versions, lockPath: lock, thelock.PythonProjectPath: project, thelock.PythonLockPath: packages} {
		if body == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(root, p), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestALockThatMatchesItsDeclarationsPasses(t *testing.T) {
	findings, err := checkDeliveriesLock(writeLockFixture(t, lockSuppliers, lockVersions, goodLock))
	if err != nil || len(findings) != 0 {
		t.Fatalf("want a clean lock, got %v %v", findings, err)
	}
}

func TestEveryWayALockDriftsIsRefused(t *testing.T) {
	hadolintLine := "https://github.com/hadolint/hadolint/releases/download/v2.15.1/hadolint-linux-x86_64 --hash=sha256:" + hashD
	for name, tc := range map[string]struct{ suppliers, versions, lock, want string }{
		"a version bumped without ordering again": {
			lockSuppliers, strings.Replace(lockVersions, "3.3.17", "3.3.18", 1), goodLock, "the lock was made for CHECKOV_VERSION=3.3.17"},
		"a binary bumped without ordering again": {
			lockSuppliers, strings.Replace(lockVersions, "2.15.1", "2.16.0", 1), goodLock, "must be a line for each of [\"https://github.com/hadolint/hadolint/releases/download/v2.16.0/"},
		"a declared tool ordered as another kind": {
			lockSuppliers, lockVersions, strings.Replace(goodLock, "# [pypi: pre-commit ", "# [library: pre-commit ", 1), "pre-commit is declared as a pypi delivery and has no section"},
		"a line with no hash": {
			lockSuppliers, lockVersions, strings.Replace(goodLock, "pyyaml==6.0.3 --hash=sha256:"+hashB, "pyyaml==6.0.3", 1), "has a line with no SHA256"},
		"a hash that is not a SHA256": {
			lockSuppliers, lockVersions, strings.Replace(goodLock, hashB, "bb", 1), "has a line with no SHA256"},
		"a section missing the tool itself": {
			lockSuppliers, lockVersions, strings.Replace(goodLock, "checkov==3.3.17 --hash=sha256:"+hashA+"\n", "", 1), "does not pin checkov itself"},
		"a fetch from a different address": {
			lockSuppliers, lockVersions, strings.Replace(goodLock, hadolintLine, strings.Replace(hadolintLine, "github.com/hadolint", "example.com/hadolint", 1), 1), "must be a line for each of"},
		"a fetch with a second file": {
			lockSuppliers, lockVersions, strings.Replace(goodLock, hadolintLine, hadolintLine+"\n"+hadolintLine, 1), "must be a line for each of"},
		"a schema the lock does not hold": {
			lockSuppliers, lockVersions, strings.Replace(goodLock, "https://example.com/abc/b/two.json --hash=sha256:"+hashB+"\n", "", 1), "schema-catalog's section must be a line for each of"},
		"schemas locked in another order": {
			lockSuppliers, lockVersions, strings.Replace(strings.Replace(goodLock, "/a/one.json", "/x", 1), "/b/two.json", "/a/one.json", 1), "schema-catalog's section must be a line for each of"},
		"a schema bumped without ordering again": {
			lockSuppliers, strings.Replace(lockVersions, "SCHEMAS_VERSION=abc", "SCHEMAS_VERSION=def", 1), goodLock, "the lock was made for SCHEMAS_VERSION=abc"},
		"a fetch that is not https": {
			strings.Replace(lockSuppliers, "fetch: https://", "fetch: http://", 1), lockVersions, strings.Replace(goodLock, "https://github.com/hadolint", "http://github.com/hadolint", 1), "which is not an https URL"},
		"a section for an undeclared tool": {
			lockSuppliers, lockVersions, goodLock + "# [pypi: ansible-core ANSIBLE_CORE_VERSION=2.21.3]\nansible-core==2.21.3 --hash=sha256:" + hashA + "\n# [end]\n", "the lock has a section for pypi:ansible-core, which no tools: entry declares"},
		"one name declared as two kinds": {
			strings.Replace(lockSuppliers, "\nhooks:", "  - source: somebody/checkov\n    version: CHECKOV_VERSION\n    fetch: https://example.com/checkov\n\nhooks:", 1),
			lockVersions, goodLock, "checkov is declared as both"},
		"a package two tools lock apart": {
			lockSuppliers, lockVersions, strings.Replace(goodLock, "pre-commit==4.6.2 --hash=sha256:"+hashC+"\n", "pre-commit==4.6.2 --hash=sha256:"+hashC+"\npyyaml==6.0.2 --hash=sha256:"+hashD+"\n", 1),
			"pyyaml is locked differently by tools installed together (6.0.2 for pre-commit; 6.0.3 for checkov)"},
		"a package two tools lock at one version with other hashes": {
			lockSuppliers, lockVersions, strings.Replace(goodLock, "pre-commit==4.6.2 --hash=sha256:"+hashC+"\n", "pre-commit==4.6.2 --hash=sha256:"+hashC+"\npyyaml==6.0.3 --hash=sha256:"+hashD+"\n", 1),
			"pyyaml is locked differently"},
		"a section never closed": {
			lockSuppliers, lockVersions, strings.TrimSuffix(goodLock, "# [end]\n"), "never closed"},
		"a section for a tool approved and not ordered": {
			approvedNotOrdered, lockVersions, goodLock + "# [fetch: newtool NEWTOOL_VERSION=1.0.0]\nhttps://example.com/1.0.0/newtool --hash=sha256:" + hashA + "\n# [end]\n",
			"newtool has a section in the lock, and scripts/versions.env does not set NEWTOOL_VERSION, so it was ordered for a version nothing pins"},
		"no lock at all": {
			lockSuppliers, lockVersions, "", "does not exist"},
	} {
		t.Run(name, func(t *testing.T) {
			findings, err := checkDeliveriesLock(writeLockFixture(t, tc.suppliers, tc.versions, tc.lock))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(strings.Join(findings, "\n"), tc.want) {
				t.Fatalf("want a finding containing %q, got %v", tc.want, findings)
			}
		})
	}
}

// A pin with no delivery of its own has what goes with it in other files, and
// nothing there says of what version. So the lock does, and one that moved
// with nothing ordered is refused (#1337).
func TestAPinOrderedElsewhereIsHeldToTheVersionItWasOrderedAt(t *testing.T) {
	const pins = lockVersions + "ENGINE_VERSION=2\n"
	section := func(at string) string { return "# [elsewhere: engine-version ENGINE_VERSION=" + at + "]\n# [end]\n" }
	for lock, want := range map[string]string{
		goodLock + section("2"): "",
		goodLock + section("1"): `ENGINE_VERSION is pinned at 2 and was last ordered at "1"`,
		goodLock:                `ENGINE_VERSION is pinned at 2 and was last ordered at ""`,
	} {
		findings, err := checkDeliveriesLock(writeLockFixture(t, lockSuppliers, pins, lock))
		if err != nil || !strings.Contains(strings.Join(findings, "\n"), want) || (want == "") != (len(findings) == 0) {
			t.Errorf("found %q (%v), want %q", findings, err, want)
		}
	}
	if findings, err := checkDeliveriesLock(writeLockFixture(t, lockSuppliers, lockVersions, goodLock+section("2"))); err != nil || len(findings) != 1 {
		t.Errorf("a section for a pin that is gone: found %q (%v)", findings, err)
	}
}

func TestADeclarationThatCannotBeReadIsAnErrorNotAPass(t *testing.T) {
	for name, tc := range map[string]struct{ suppliers, versions string }{
		"no delivery declared":          {"tools:\n  - source: a/b\n    version: X\n", "X=1\n"},
		"a kind with no version:":       {"tools:\n  - source: a/b\n    pypi: b\n", "X=1\n"},
		"a version set to nothing":      {"tools:\n  - source: a/b\n    version: B_VERSION\n    pypi: b\n", "X=1\nB_VERSION=\n"},
		"one entry declaring two kinds": {"tools:\n  - source: a/b\n    version: X\n    pypi: b\n    fetch: https://example.com/b\n", "X=1\n"},
		"no suppliers list at all":      {"", "X=1\n"},
		"no versions file at all":       {"tools:\n  - source: a/b\n    version: X\n    pypi: b\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := checkDeliveriesLock(writeLockFixture(t, tc.suppliers, tc.versions, goodLock)); err == nil {
				t.Fatal("must be an error, or every delivery passes unchecked")
			}
		})
	}
}

// A supplier approved alone, before its version and hashes (#1104): the
// fixture's tools: list with one more entry, whose version nothing sets.
var approvedNotOrdered = strings.Replace(lockSuppliers, "\nhooks:", "  - source: example/newtool\n    version: NEWTOOL_VERSION\n    fetch: https://example.com/{version}/newtool\n\nhooks:", 1)

// A new supplier is a weakening that must come alone, so its tools: entry
// lands before the version and the hashes that order it. Refused until they
// were beside it, it could never come alone. It is said on every run instead,
// and nothing installs it: take-delivery.sh refuses what the lock does not hold.
func TestAToolApprovedAndNotOrderedIsSaidAndNotRefused(t *testing.T) {
	root := writeLockFixture(t, approvedNotOrdered, lockVersions, goodLock)
	findings, err := checkDeliveriesLock(root)
	if err != nil || len(findings) != 0 {
		t.Fatalf("a tool approved and not yet ordered was refused: %v %v", err, findings)
	}
	waiting, err := awaitingOrder(root)
	if err != nil || len(waiting) != 1 || !strings.Contains(waiting[0], "newtool (example/newtool) is approved and not ordered yet: set NEWTOOL_VERSION") {
		t.Fatalf("a tool approved and not yet ordered was not said: %v %v", err, waiting)
	}
	waiting, err = awaitingOrder(writeLockFixture(t, lockSuppliers, lockVersions, goodLock))
	if err != nil || len(waiting) != 0 {
		t.Fatalf("every tool is ordered, and some were said to wait: %v %v", err, waiting)
	}
}

// A tool can be pinned long before anybody approves it as a delivery, as
// talosctl and rclone were. Its approval comes alone like any other, so it is
// said and not refused; and it is said with the one thing left to do (#1321).
func TestAToolPinnedBeforeItIsApprovedIsSaidAndNotRefused(t *testing.T) {
	pinned := lockVersions + "NEWTOOL_VERSION=1.0.0\n"
	if findings, err := checkDeliveriesLock(writeLockFixture(t, approvedNotOrdered, pinned, goodLock)); err != nil || len(findings) != 1 ||
		!strings.Contains(findings[0], `NEWTOOL_VERSION is pinned at 1.0.0 and was last ordered at ""`) {
		t.Fatalf("a pin the lock says nothing of was not refused: %v %v", err, findings)
	}
	// As it stands before the approval: pinned, and ordered elsewhere.
	root := writeLockFixture(t, approvedNotOrdered, pinned, goodLock+"# [elsewhere: newtool-version NEWTOOL_VERSION=1.0.0]\n# [end]\n")
	findings, err := checkDeliveriesLock(root)
	if err != nil || len(findings) != 0 {
		t.Fatalf("a tool approved, pinned and not yet ordered was refused: %v %v", err, findings)
	}
	waiting, err := awaitingOrder(root)
	if err != nil || len(waiting) != 1 || !strings.Contains(waiting[0], "newtool (example/newtool) is approved, pinned at NEWTOOL_VERSION=1.0.0 and not ordered yet: run task order-deliveries") {
		t.Fatalf("a tool approved, pinned and not yet ordered was not said: %v %v", err, waiting)
	}
}

func TestPythonNamesAreNormalisedTheWayTheLockWritesThem(t *testing.T) {
	got, err := deliveriesIn("tools:\n  - source: a/b\n    version: X\n    pypi: Ruamel.YAML\n", map[string]string{"X": "1"})
	if err != nil || len(got) != 1 || got[0].Name != "ruamel-yaml" {
		t.Fatalf("got %+v %v", got, err)
	}
}

func TestTheExplanationSaysHowToOrderAgain(t *testing.T) {
	if !strings.Contains(explainDeliveriesLock([]string{"x"}), "task order-deliveries") {
		t.Fatal("the refusal must name the command that fixes it")
	}
}

// A tool whose binary is not named for its repository is checked under the
// name its lock section carries. Procurement names the fluxcd/flux2 section
// flux, from its binary: field, and security has to agree independently or
// every correct lock is refused.
func TestABinaryFieldNamesTheSectionSecurityExpects(t *testing.T) {
	suppliers := lockSuppliers + "\n" // hooks: is last; add the tool under tools:
	suppliers = strings.Replace(suppliers, "  - source: example/undelivered\n",
		"  - source: fluxcd/flux2\n    version: FLUX_VERSION\n    binary: flux\n"+
			"    fetch: https://github.com/fluxcd/flux2/releases/download/v{version}/flux_{version}_linux_amd64.tar.gz\n"+
			"  - source: example/undelivered\n", 1)
	versions := lockVersions + "FLUX_VERSION=2.7.1\n"
	flux := "# [fetch: flux FLUX_VERSION=2.7.1]\n" +
		"https://github.com/fluxcd/flux2/releases/download/v2.7.1/flux_2.7.1_linux_amd64.tar.gz --hash=sha256:" + hashA + "\n# [end]\n"

	findings, err := checkDeliveriesLock(writeLockFixture(t, suppliers, versions, goodLock+flux))
	if err != nil || len(findings) != 0 {
		t.Fatalf("a lock naming the section for its binary should pass, got %v %v", findings, err)
	}
	wrong := strings.Replace(flux, "[fetch: flux ", "[fetch: flux2 ", 1)
	findings, err = checkDeliveriesLock(writeLockFixture(t, suppliers, versions, goodLock+wrong))
	if err != nil || len(findings) == 0 {
		t.Fatalf("a section named for the repository rather than the binary should be refused, got %v %v", findings, err)
	}
}

// A library goes into the environment its tools run in, by the one pip run, so
// a package it locks apart from a tool cannot be installed beside that tool.
func TestALibraryAndAToolThatLockAPackageApartAreRefused(t *testing.T) {
	suppliers := strings.Replace(lockSuppliers, "\nhooks:", "  - source: example/a-client\n    version: LIB_VERSION\n    library: a-client\n\nhooks:", 1)
	lock := goodLock + "# [library: a-client LIB_VERSION=4.2.0]\n" +
		"a-client==4.2.0 --hash=sha256:" + hashA + "\npyyaml==6.0.2 --hash=sha256:" + hashD + "\n# [end]\n"
	findings, err := checkDeliveriesLock(writeLockFixture(t, suppliers, lockVersions+"LIB_VERSION=4.2.0\n", lock))
	if err != nil {
		t.Fatal(err)
	}
	want := "pyyaml is locked differently by tools installed together (6.0.2 for a-client; 6.0.3 for checkov)"
	if !strings.Contains(strings.Join(findings, "\n"), want) {
		t.Fatalf("want a finding containing %q, got %v", want, findings)
	}
}

// A library is held to what a PyPI tool is held to: its section must pin
// the library itself, by hash, at the declared version.
func TestALibraryIsCheckedLikeAPythonTool(t *testing.T) {
	suppliers := "tools:\n" +
		"  - source: example/a-client\n    version: LIB_VERSION\n    library: a-client\n"
	versions := "LIB_VERSION=4.2.0\n"
	lock := "# [library: a-client LIB_VERSION=4.2.0]\n" +
		"a-client==4.2.0 --hash=sha256:" + hashA + "\n# [end]\n"
	if findings, err := checkDeliveriesLock(writeLockFixture(t, suppliers, versions, lock)); err != nil || len(findings) != 0 {
		t.Fatalf("want a clean lock, got %v %v", findings, err)
	}
	for name, tc := range map[string]struct{ lock, want string }{
		"a library missing itself": {
			strings.Replace(lock, "a-client==4.2.0", "urllib3==2.5.0", 1), "does not pin a-client itself"},
		"a library taken as a tool": {
			strings.Replace(lock, "# [library: ", "# [pypi: ", 1), "a-client is declared as a library delivery and has no section"},
	} {
		t.Run(name, func(t *testing.T) {
			findings, err := checkDeliveriesLock(writeLockFixture(t, suppliers, versions, tc.lock))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(strings.Join(findings, "\n"), tc.want) {
				t.Fatalf("want a finding containing %q, got %v", tc.want, findings)
			}
		})
	}
}
