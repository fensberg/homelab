package repo

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab/details/deliveries"
	"homelab/tests/parsed"
)

// The tools a change moves, taken by the offline action for the check that
// runs them (#1159). The action's own steps are run, with docker replaced by
// what it would do: the command, with what -e hands it and nothing else. curl
// serves what the test puts there, pip says what it was asked, and neither
// works where there is no network.

// movedTools runs a check that takes these tools, in an image holding what
// the lock held orders, on a change whose lock is ordered. It returns what
// was asked of the network, what the check said, and everything said.
func movedTools(t *testing.T, held, ordered, tools, command string, served map[string]string) (bool, string, string) {
	t.Helper()
	dir := t.TempDir()
	home, asked := filepath.Join(dir, "home"), filepath.Join(dir, "asked")
	root := repository(t).CopyOf(t, "scripts/take-delivery.sh", "scripts/retry.sh")
	venv := filepath.Join(home, ".local/share/deliveries/pypi/bin")
	taken := filepath.Join(home, ".local/share/deliveries/taken")
	for _, d := range []string{venv, taken, filepath.Join(dir, "serve")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, body string) {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, section := range strings.Split(strings.TrimSuffix(held, "# [end]\n"), "# [end]\n") {
		header, lines, _ := strings.Cut(section, "\n")
		write(filepath.Join(taken, strings.Fields(header)[2]), sha256Hex([]byte(lines))+"  -\n")
	}
	for name, body := range served {
		write(filepath.Join(dir, "serve", name), body)
	}
	write(asked, "")
	parsed.WriteProgram(t, filepath.Join(venv, "python"), `#!/usr/bin/env bash
case "$1 $2" in
"-c ") exit 0 ;;
"-m pip") case "$*" in *" download "*) [ "$NETWORK" != none ] || exit 1 ;; esac; echo "$*" >> "`+asked+`" ;;
-c*) echo a-command ;;
esac
`)
	root.Write(t, "scripts/deliveries.lock", ordered)
	root.Commit(t, "a change")
	path := fakeTools(t, map[string]string{
		"sleep": "exit 0\n",
		"task":  "exit 0\n",
		"curl": `[ "$NETWORK" != none ] || exit 1
while [ $# -gt 0 ]; do case "$1" in -o) out="$2"; shift ;; https:*) url="$1" ;; esac; shift; done
echo "curl $url" >> "` + asked + `"
cp "` + dir + `/serve/${url##*/}" "$out"
`,
		"docker": offlineDocker,
	})
	out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: []string{"PATH=" + path, "HOME=" + home, "GIT_CONFIG_GLOBAL=/dev/null",
		"IMAGE=image", "OFFLINE=" + filepath.Join(dir, "offline"), "TOOLS=" + tools, "TAKES=" + tools, "RECORD_OF=", "RELEASE_OF=",
		"COMMAND=" + command, "WORKING_DIRECTORY=.", "NAMES="}}, "bash", "-c", offlineSteps(t, ""))
	network, _ := os.ReadFile(asked)
	return err == nil, string(network), string(out) + string(errs)
}

func TestACheckRunsTheToolTheChangeOrders(t *testing.T) {
	light(t)
	const at = "https://github.com/a/tool/releases/download/"
	program := func(v string) string { return "#!/bin/sh\necho the tool is " + v + "\n" }
	fetch := func(url, v string) string {
		return "# [fetch: tool TOOL_VERSION=" + v + "]\n" + url + " --hash=sha256:" + sha256Hex([]byte(program(v))) + "\n# [end]\n"
	}
	python := func(line string) string { return "# [pypi: alpha ALPHA_VERSION=2]\n" + line + "\n# [end]\n" }
	hash := " --hash=sha256:" + strings.Repeat("a", 64)
	old, moved := fetch(at+"tool-1", "1"), fetch(at+"tool-2", "2")
	served := map[string]string{"tool-1": program("1"), "tool-2": program("2")}

	if ok, network, said := movedTools(t, old, old, "tool", "echo checked", served); !ok || network != "" || !strings.Contains(said, "checked") {
		t.Errorf("a tool the image holds as ordered was fetched again (%q), or its check did not run:\n%s", network, said)
	}
	if ok, network, said := movedTools(t, old, moved, "tool", `"$HOME/.local/bin/tool"`, served); !ok || network != "curl "+at+"tool-2\n" || !strings.Contains(said, "the tool is 2\n") {
		t.Errorf("the check did not run the version the change orders, or more was fetched for it than that (%q):\n%s", network, said)
	}
	// Go and Node from where each is published, as the checks used to run the
	// version before (#1444).
	for _, from := range []string{"https://proxy.golang.org/golang.org/toolchain/@v/", "https://nodejs.org/dist/v2/"} {
		if ok, network, said := movedTools(t, old, fetch(from+"tool-2", "2"), "tool", `"$HOME/.local/bin/tool"`, served); !ok || network != "curl "+from+"tool-2\n" || !strings.Contains(said, "the tool is 2\n") {
			t.Errorf("what %s publishes was not taken (%q):\n%s", from, network, said)
		}
	}
	ok, network, said := movedTools(t, old+python("alpha==1"+hash), old+python("alpha==2"+hash), "tool alpha", "echo checked", served)
	fetched, installed, _ := strings.Cut(network, "\n")
	for _, want := range []string{" --isolated download ", " --index-url https://pypi.org/simple ", " --only-binary :all: ", " --require-hashes "} {
		if !strings.Contains(fetched, want) {
			t.Errorf("a Python tool was fetched by %q, and was to be with %q", fetched, want)
		}
	}
	if !ok || !strings.Contains(installed, "install --no-index ") || !strings.Contains(said, "checked") {
		t.Errorf("a Python tool was installed by %q, and was to be from what was fetched alone, before the check:\n%s", installed, said)
	}

	for name, c := range map[string]struct{ ordered, tool, says string }{
		"another publisher":      {fetch("https://example.com/tool-2", "2"), "tool", "from a publisher"},
		"another Go module":      {fetch("https://proxy.golang.org/example.com/a/@v/tool-2", "2"), "tool", "from a publisher"},
		"a publisher's name in":  {fetch("https://github.com.example.com/tool-2", "2"), "tool", "from a publisher"},
		"another file":           {strings.Replace(moved, "tool-2", "tool-1", 1), "tool", "is not the file scripts/deliveries.lock was ordered with"},
		"ordered twice":          {moved + moved, "tool", "does not order it once"},
		"ordered by nobody":      {old, "stranger", "does not order it once"},
		"a package with no hash": {python("alpha==2"), "alpha", "is not a package at a version, by its hashes"},
		"another index":          {python("--index-url https://example.com/\nalpha==2" + hash), "alpha", "is not a package at a version, by its hashes"},
		"an index on the line":   {python("alpha==2" + hash + " --index-url https://example.com/"), "alpha", "is not a package at a version, by its hashes"},
	} {
		t.Run(name, func(t *testing.T) {
			ok, network, said := movedTools(t, old, c.ordered, c.tool, "echo checked", served)
			if ok || !strings.Contains(said, c.says) || strings.Contains(said, "checked") {
				t.Errorf("was to be refused before the check, saying %q:\n%s", c.says, said)
			}
			if name != "another file" && network != "" {
				t.Errorf("asked the network %q before it was refused", network)
			}
		})
	}
}

// A pnpm a change orders keeps what it checked and what the registry said in
// a form of its own, so it cannot read what the image's pnpm left there, and
// asks the registry again where there is none until the job times out (#1333).
// The image's pnpm has held this lockfile to our settings a step before, so
// the check takes its word. The step with a network is told nothing of it.
func TestANewPnpmTakesTheLockfileTheFetchHeldToOurSettings(t *testing.T) {
	light(t)
	dir := t.TempDir()
	home, held := filepath.Join(dir, "home"), filepath.Join(dir, "held")
	taken := filepath.Join(home, ".local/share/deliveries/taken")
	if err := errors.Join(os.MkdirAll(taken, 0o755), os.WriteFile(filepath.Join(taken, "pnpm"), []byte(sha256Hex([]byte("as the lock orders it\n"))+"  -\n"), 0o644)); err != nil {
		t.Fatal(err)
	}
	root := repository(t).CopyOf(t, "scripts/retry.sh")
	root.Write(t, "scripts/deliveries.lock", "# [fetch: pnpm PNPM_VERSION=1]\nas the lock orders it\n# [end]\n")
	for _, f := range []string{deliveries.NodePath, deliveries.NodeLockPath, deliveries.NodeWorkspacePath} {
		root.Write(t, f, "a: b\n")
	}
	root.Commit(t, "a change")
	path := fakeTools(t, map[string]string{
		"sleep": "exit 0\n",
		"task":  "exit 0\n",
		"pnpm": `case "$1" in
fetch) [ "$NETWORK" != none ] && [ -z "${pnpm_config_trust_lockfile:-}" ] || exit 1
mkdir -p "$pnpm_config_store_dir" && cat pnpm-lock.yaml > "` + held + `" ;;
install) [ "$NETWORK" = none ] && [ "${pnpm_config_trust_lockfile:-}" = true ] && cmp pnpm-lock.yaml "` + held + `" || exit 1 ;;
esac
`,
		"docker": offlineDocker,
	})
	out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: []string{"PATH=" + path, "HOME=" + home, "GIT_CONFIG_GLOBAL=/dev/null",
		"IMAGE=image", "OFFLINE=" + filepath.Join(dir, "offline"), "TOOLS=pnpm", "TAKES=", "RECORD_OF=", "RELEASE_OF=",
		"COMMAND=pnpm install --frozen-lockfile && echo installed", "WORKING_DIRECTORY=.", "NAMES="}}, "bash", "-c", offlineSteps(t, ""))
	if _, unheld := os.Stat(held); unheld != nil {
		t.Fatalf("the lockfile was not held to our settings where there is a network, by a pnpm told to trust nothing:\n%s%s", out, errs)
	}
	if err != nil || !strings.Contains(string(out), "installed") {
		t.Errorf("the check asked again about a lockfile the fetch had just held to our settings, with no network to ask:\n%s%s", out, errs)
	}
}
