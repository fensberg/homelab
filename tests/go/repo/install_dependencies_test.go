package repo

import (
	"homelab/details/deliveries"
	"homelab/tests/parsed"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The script that sets up every machine touching this estate, run for real.
//
// WHY. It was on tests/coverage-blocklist.yml as #292: every machine that
// reaches this estate is configured by it, and no test had ever executed a line
// of it. It has already shipped a false claim that cost an evening - it said
// registering a signing key with GitHub was optional, while the branch ruleset
// requires a VERIFIED signature, so the operator's editor pushed into a refusal
// with no readable reason.
//
// HOW, given that installing system packages is not testable. The script is
// almost entirely `if has X; then skip; else install; fi`, so with every tool
// stubbed as ALREADY PRESENT nothing installs anything and what remains is
// exactly the part that decides things: the git configuration it writes, the
// hook wiring, and the signing branch. That is the half #292 says is testable
// in isolation.
//
// covers: shell:scripts/install-dependencies.sh

// Every command the script looks for, stubbed present so no install branch is
// taken. Listed rather than discovered: a tool this forgets is one whose
// install branch runs for real, which is a slow test and a modified machine.
var setupTools = []string{
	"unzip", "go", "node", "npm", "npx", "pnpm", "corepack", "tofu", "op",
	"kubectl", "talosctl", "flux", "helm", "age", "age-keygen", "rclone",
	"task", "ansible", "ansible-playbook", "ansible-galaxy", "python3",
	"pre-commit", "checkov", "zizmor", "codespell", "hadolint", "shellcheck",
}

// setupFixture is a throwaway repository the script can configure without
// touching this one.
//
// That separation is not tidiness: the script runs `git config commit.gpgsign
// true` against `$(dirname $0)/..`, so a test running it in place would rewrite
// the developer's own checkout.
type setupFixture struct {
	repo      *parsed.Tree
	bin, home string
	env       []string
}

// noAccount is gh on a machine signed in to no GitHub account: every
// question it is asked fails.
const noAccount = "#!/usr/bin/env bash\nexit 1\n"

func newSetupFixture(t *testing.T, ghBehaviour string) *setupFixture {
	t.Helper()
	dir := t.TempDir()
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("resolving %s: %v", dir, err)
	}
	dir = resolved

	bin := filepath.Join(dir, "bin")
	home := filepath.Join(dir, "home")
	for _, d := range []string{bin, home, filepath.Join(home, ".ssh")} {
		if mkErr := os.MkdirAll(d, 0o755); mkErr != nil {
			t.Fatalf("creating %s: %v", d, mkErr)
		}
	}

	// The script and the one file it sources, copied so `dirname $0/..` is the
	// throwaway repository rather than this one.
	repo := repository(t).CopyOf(t, installDependencies, versionPins)
	repo.Write(t, "githooks/.keep", "")
	// take-delivery.sh downloads and installs for real, and the script calls it
	// for every locked tool on every run (#416). Stubbed to record what it was
	// asked for, so the delivery half is observable without a network.
	repo.WriteExecutable(t, "scripts/take-delivery.sh", "#!/usr/bin/env bash\necho \"$*\" >>\"$(dirname \"$0\")/deliveries-taken\"\n")
	repo.Write(t, "management/hypervisor/requirements.yml", "collections: []\n")

	// A stub that answers any version query and otherwise succeeds quietly.
	stub := "#!/usr/bin/env bash\ncase \"$1\" in\n  --version|-version|version) echo \"stub 0.0.0\" ;;\nesac\nexit 0\n"
	for _, tool := range setupTools {
		parsed.WriteProgram(t, filepath.Join(bin, tool), stub)
	}

	// rclone, Go and Node are checked by VERSION rather than by presence, so a
	// generic stub makes the script decide to replace them - and that needs
	// sudo or a network, neither available nor wanted here.
	//
	// The versions come from the same versions.env the script sources, so this
	// cannot drift away from the pin it is impersonating.
	//
	// The pin key is named rather than derived from the tool name. rclone's is
	// RCLONE_DEB_VERSION, because RCLONE_VERSION is a name rclone itself reads
	// as `--version` (#487, and policy/conftest/rules/rclone_namespace/rclone_namespace.rego guards the namespace), so
	// upper-casing the tool name would ask for a key that is deliberately not
	// there.
	pins := versionsPinned(t)
	for tool, stub := range map[string]struct{ key, format string }{
		"rclone": {"RCLONE_DEB_VERSION", "rclone v%s\n- os/version: stub\n"},
		"go":     {"GO_VERSION", "go%s\n"},
		"node":   {deliveries.NodeVersion, "v%s\n"},
	} {
		key, format := stub.key, stub.format
		version, ok := pins[key]
		if !ok {
			t.Fatalf("scripts/versions.env has no %s, so this fixture cannot "+
				"impersonate the pinned %s and the script would try to install one", key, tool)
		}
		body := "#!/usr/bin/env bash\nprintf '" + strings.ReplaceAll(format, "%s", version) + "'\nexit 0\n"
		parsed.WriteProgram(t, filepath.Join(bin, tool), body)
	}
	// gh is always stubbed, like every other tool the script looks for. Left
	// out, the script found whatever gh the machine had: a real one, signed
	// in to nothing, on GitHub's runners, and none at all in a pull-request
	// pool's pod, where it went on to install one with sudo and failed. A
	// test that does not say how gh behaves gets that first machine's: a gh
	// that is present and signed in to no account.
	if ghBehaviour == "" {
		ghBehaviour = noAccount
	}
	parsed.WriteProgram(t, filepath.Join(bin, "gh"), ghBehaviour)

	env := []string{
		"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HOME=" + home,
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_SYSTEM=/dev/null",
	}

	return &setupFixture{repo: repo, bin: bin, home: home, env: env}
}

func (f *setupFixture) run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	stdout, stderr, err := f.repo.Invoke(parsed.Run{Env: f.env, Bare: true}, "bash", append([]string{parsed.Here(filepath.Join("scripts", "install-dependencies.sh"))}, args...)...)
	return string(stdout) + string(stderr), err
}

func (f *setupFixture) gitConfig(t *testing.T, key string) string {
	t.Helper()
	out, _, err := f.repo.Invoke(parsed.Run{Env: f.env, Bare: true}, "git", "config", "--get", key)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// A machine with every tool present installs nothing and still configures the
// repository.
//
// The configuration is the part that matters and the part nothing checked. Hooks
// in this repository run from githooks/ rather than .git/hooks, and that is true
// only because this script sets core.hooksPath - without it the supplier guard
// is a file nobody invokes and every shim tested elsewhere is unreachable.
func TestSetupWiresTheHooksAndSigning(t *testing.T) {
	light(t)
	f := newSetupFixture(t, "")

	out, err := f.run(t)
	if err != nil {
		t.Fatalf("the script failed on a machine where every tool is present: %v\n%s", err, out)
	}

	if got := f.gitConfig(t, "core.hooksPath"); got != "githooks" {
		t.Errorf(`core.hooksPath is %q, not "githooks".

git then runs .git/hooks, which pre-commit owns and overwrites, so the supplier
guard in githooks/pre-commit becomes a file nobody invokes. Every shim is
unreachable and nothing says so.`, got)
	}
	if got := f.gitConfig(t, "fetch.prune"); got != "true" {
		t.Errorf("fetch.prune is %q, so remote-tracking refs for deleted branches "+
			"accumulate in every checkout forever", got)
	}
	for _, want := range []struct{ key, value string }{
		{"gpg.format", "ssh"},
		{"commit.gpgsign", "true"},
	} {
		if got := f.gitConfig(t, want.key); got != want.value {
			t.Errorf(`%s is %q, want %q.

The all-branches ruleset carries required_signatures with no bypass actors, so
an unsigned commit is refused on every branch and the refusal carries no
readable reason.`, want.key, got, want.value)
		}
	}
	if key := f.gitConfig(t, "user.signingkey"); key == "" {
		t.Error("no signing key was configured, so commits from this checkout are unsigned")
	}

	// Every Python tool, library and Ansible collection in the lock reaches
	// the workstation, on a machine where each is already present. Presence
	// is not the locked version, and .pre-commit-config.yaml runs
	// pre-commit-hooks as local hooks from this install - a machine that
	// skipped it fails every commit (#416). The plays run from here too, so a
	// collection they use that the workstation never took is a play that
	// fails on its first task.
	asked := map[string]bool{}
	if f.repo.Exists("scripts/deliveries-taken") {
		for _, name := range strings.Fields(f.repo.OwnText(t, "scripts/deliveries-taken")) {
			asked[name] = true
		}
	}
	var pypi []string
	for _, s := range repository(t).DeliveriesLock(t) {
		if s.Kind == "pypi" || s.Kind == "library" {
			pypi = append(pypi, s.Name)
		}
	}
	sort.Strings(pypi)
	if len(pypi) == 0 {
		t.Fatal("scripts/deliveries.lock has no pypi: or library: section, so this cannot tell whether the workstation takes delivery of them")
	}
	for _, name := range pypi {
		if !asked[name] {
			t.Errorf("install-dependencies.sh never takes delivery of %s, which scripts/deliveries.lock locks; "+
				"a machine set up by it runs whatever %s it already had, or none", name, name)
		}
	}
}

// A machine with no GitHub user account is told so, and is not warned at.
//
// The agent has no user account by construction - there is nothing to register a
// key against, and it publishes through signedpush, which has GitHub sign on its
// behalf. A warning there would be noise on every run, and a warning that is
// always present is one nobody reads.
func TestSetupSaysNothingToRegisterWhereThereIsNoAccount(t *testing.T) {
	light(t)
	f := newSetupFixture(t, noAccount)

	out, err := f.run(t)
	if err != nil {
		t.Fatalf("the script failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "nothing to register") {
		t.Errorf("the script did not say why it registered no key:\n%s", out)
	}
	if strings.Contains(out, "WILL be refused") {
		t.Errorf("the script warned about refused pushes on a machine with no user "+
			"account, which signs through signedpush rather than with a key:\n%s", out)
	}
}

// A key that cannot be registered is a loud failure naming the two commands.
//
// THE CLAIM THAT COST AN EVENING (#292). This step used to present registering
// the key as optional. It is not: the ruleset wants a VERIFIED signature, so a
// commit signed with a key GitHub does not know is refused exactly like an
// unsigned one - and the operator's editor pushed into that refusal with no
// readable reason.
func TestSetupSaysPushesWillBeRefusedWithoutARegisteredKey(t *testing.T) {
	light(t)
	gh := "#!/usr/bin/env bash\ncase \"$1\" in\n  api) echo someone; exit 0 ;;\n  ssh-key) [ \"$2\" = list ] && exit 0; exit 1 ;;\nesac\nexit 0\n"
	f := newSetupFixture(t, gh)

	out, err := f.run(t)
	if err != nil {
		t.Fatalf("the script failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "WILL be refused") {
		t.Errorf(`the script did not say that pushes will be refused:

%s
Registering the key is not optional. required_signatures wants a VERIFIED
signature, so a commit signed with a key GitHub does not know is refused
exactly like an unsigned one.`, out)
	}
	for _, want := range []string{"gh auth refresh", "gh ssh-key add"} {
		if !strings.Contains(out, want) {
			t.Errorf("the warning does not name %q, so it states the problem without "+
				"the remedy:\n%s", want, out)
		}
	}
}

// Re-running leaves an already-configured checkout alone.
//
// The script's own header says it is safe to re-run and that claim was untested.
// Regenerating a signing key on a second run would replace the one GitHub knows
// about, turning a working setup into refused pushes.
func TestSetupIsSafeToReRun(t *testing.T) {
	light(t)
	f := newSetupFixture(t, "")

	if out, err := f.run(t); err != nil {
		t.Fatalf("first run: %v\n%s", err, out)
	}
	first := f.gitConfig(t, "user.signingkey")

	out, err := f.run(t)
	if err != nil {
		t.Fatalf("second run: %v\n%s", err, out)
	}
	if !strings.Contains(out, "commit signing already configured") {
		t.Errorf("a second run did not recognise that signing was already set up:\n%s", out)
	}
	if second := f.gitConfig(t, "user.signingkey"); second != first {
		t.Errorf(`the signing key changed on a re-run: %q -> %q.

Replacing the key GitHub knows about turns a working setup into refused pushes,
and the script says in its own header that it is safe to re-run.`, first, second)
	}
}

// --tools, which every commit runs, brings the tools to their pins and touches
// nothing else.
//
// WHY. The installer skipped Go, Node, kubectl and flux when any version was
// there, and nothing ran it again after the first day, so on 2026-12-26 a
// workstation was behind the pins on fourteen tools and checked its commits
// with them.
func TestTheToolsAreBroughtToTheirPins(t *testing.T) {
	light(t)
	f := newSetupFixture(t, "")
	f.repo.Write(t, deliveries.NodeLockPath, "lockfileVersion: '9.0'\n")
	f.repo.Write(t, "node_modules/.pnpm/lock.yaml", "lockfileVersion: '9.0'\n")

	out, err := f.run(t, "--tools")
	if err != nil {
		t.Fatalf("--tools failed where every tool is at its pin: %v\n%s", err, out)
	}
	if strings.TrimSpace(out) != "" {
		t.Errorf("--tools had nothing to change and said so on every commit:\n%s", out)
	}
	if got := f.gitConfig(t, "commit.gpgsign"); got != "" {
		t.Errorf("--tools set commit.gpgsign to %q; a commit must not reconfigure the checkout it is made in", got)
	}
	asked := map[string]bool{}
	for _, name := range strings.Fields(f.repo.OwnText(t, "scripts/deliveries-taken")) {
		asked[name] = true
	}
	for _, name := range []string{"kubectl", "flux", "opentofu", "conftest", "pre-commit"} {
		if !asked[name] {
			t.Errorf("--tools never asks the lock for %s, so it stays at whatever version this machine once had", name)
		}
	}

	// A Go that is behind is moved to the pin, once the pin has been fetched.
	f = newSetupFixture(t, "")
	f.repo.Write(t, deliveries.NodeLockPath, "lockfileVersion: '9.0'\n")
	parsed.WriteProgram(t, filepath.Join(f.bin, "go"),
		"#!/usr/bin/env bash\necho \"${GOTOOLCHAIN:-} $*\" >>\"$HOME/go-asked\"\n[ \"$2\" != GOVERSION ] || echo go1.0.0\n")
	parsed.WriteProgram(t, filepath.Join(f.bin, "pnpm"), "#!/usr/bin/env bash\necho \"$*\" >>\"$HOME/pnpm-asked\"\n")
	if out, err := f.run(t, "--tools"); err != nil {
		t.Fatalf("--tools failed where Go is behind: %v\n%s", err, out)
	}
	pin := "go" + versionsPinned(t)["GO_VERSION"]
	goAsked, err := os.ReadFile(filepath.Join(f.home, "go-asked"))
	if err != nil {
		t.Fatal(err)
	}
	fetched := strings.Index(string(goAsked), pin+" version")
	told := strings.Index(string(goAsked), "env -w GOTOOLCHAIN="+pin+"+auto")
	if fetched < 0 || told < fetched {
		t.Errorf("a Go that is behind was not fetched at %s and then told to use it; told of a version it cannot download, it runs nothing at all:\n%s", pin, goAsked)
	}
	if pnpmAsked, err := os.ReadFile(filepath.Join(f.home, "pnpm-asked")); err != nil || !strings.Contains(string(pnpmAsked), "install --frozen-lockfile") {
		t.Errorf("the Node packages differ from pnpm-lock.yaml and were not installed again: %v %s", err, pnpmAsked)
	}
}

// installDependencies is the script that provisions a workstation.
var installDependencies = filepath.ToSlash(filepath.Join("scripts", "install-dependencies.sh"))
