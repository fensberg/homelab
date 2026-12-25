package repo

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"homelab/details/deliveries"
	"homelab/details/workorders"
	"homelab/superintendent/signature"
	"homelab/tests/parsed"
)

// zizmor's JSON, as 1.30 writes it: one finding of ident at path, on the
// zero-based row, with what else a finding holds left out.
func zizmorFinding(ident, path string, row int, ignored bool) string {
	return `{"ident":"` + ident + `","ignored":` + map[bool]string{true: "true", false: "false"}[ignored] +
		`,"locations":[{"symbolic":{"key":{"Local":{"verbatim_path":"` + path + `"}},"kind":"Primary"},` +
		`"concrete":{"location":{"start_point":{"row":` + strconv.Itoa(row) + `,"column":0}}}},` +
		`{"symbolic":{"key":{"Local":{"verbatim_path":"elsewhere.yml"}},"kind":"Related"},` +
		`"concrete":{"location":{"start_point":{"row":0,"column":0}}}}]}`
}

// lockOf is a delivery's section in the lock, ordering zizmor at a version.
func lockOf(version string) string {
	return "# [pypi: zizmor ZIZMOR_VERSION=" + version + "]\nzizmor==" + version + " --hash=sha256:0\n# [end]\n"
}

// checksOrder is a repository whose checks image is made from a Dockerfile, a
// pin and the lock, and main as it stands.
func checksOrder(t *testing.T, more ...string) *parsed.Tree {
	t.Helper()
	root := repository(t).CopyOf(t, append(more, checksImage, "scripts/tasks/build/pins.sh", "scripts/tasks/build/fingerprint.sh",
		"scripts/tasks/build/reuse.sh", signature.VerifyScript, deliveries.TrustFile)...)
	root.Write(t, workorders.Path, `{"orders":[{"name":"`+pullRequestRunnerOrder(t).Name+`","context":"checks","reads":["scripts/deliveries.lock"]}]}`)
	root.Write(t, "checks/Dockerfile", "ARG GO_VERSION\nFROM scratch\n")
	root.Write(t, "scripts/versions.env", "# pins\nGO_VERSION=1.2.3\nOTHER_VERSION=1\n")
	root.Write(t, "scripts/deliveries.lock", lockOf("1"))
	root.Write(t, ".github/workflows/w.yml", "on: push\n")
	root.Commit(t, "main")
	return root
}

// registryOf is a cosign for a registry of images main signed: each by its
// tag, what it was made from, and its digest.
const registryOf = `#!/usr/bin/env bash
echo "cosign $*" >>"${ASKED:-/dev/null}"
[ -z "${REGISTRY_DOWN:-}" ] || { echo "Error: connection refused" >&2; exit 1; }
made=""
for a in "$@"; do case "$a" in made-from=*) made="${a#made-from=}" ;; esac; done
while read -r tag from digest; do
	[ "${2##*:}" = "$tag" ] || continue
	[ "$from" != unsigned ] || { echo "Error: no signatures found" >&2; exit 10; }
	[ -z "$made" ] || [ "$made" = "$from" ] || { echo "Error: no matching attestations: annotation" >&2; exit 1; }
	echo "[{\"critical\":{\"image\":{\"docker-manifest-digest\":\"$digest\"}}}]"
	exit 0
done <<<"$HOLDS"
echo "Error: image tag not found: MANIFEST_UNKNOWN: manifest unknown" >&2
exit 1
`

// The image a commit's checks run in is found by what the commit makes it
// from (#1159): under the very fingerprint the fabricator gives it, so a tool
// that moves needs no line moved after it, and as main signed it. Until main
// has built it, it is the newest main signed; and when that cannot be told,
// there is no image.
func TestTheChecksRunInTheImageMainBuiltForWhatTheCommitOrders(t *testing.T) {
	light(t)
	// covers: shell:scripts/tasks/gate/checks-image.sh
	// covers: shell:scripts/tasks/build/fingerprint.sh
	root := checksOrder(t)
	bin := t.TempDir()
	parsed.WriteProgram(t, filepath.Join(bin, "cosign"), registryOf)
	parsed.WriteProgram(t, filepath.Join(bin, "gh"), "#!/usr/bin/env bash\ncase \"$2\" in users/*) echo User ;; esac\n")
	path := "PATH=" + bin + ":" + os.Getenv("PATH")
	repo := "ghcr.io/o/r-" + pullRequestRunnerOrder(t).Name
	find := func(rev, holds string, env ...string) (string, string, error) {
		t.Helper()
		out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: append([]string{path, "HOME=" + t.TempDir(), "GITHUB_REPOSITORY=O/r", "HOLDS=" + holds}, env...)},
			"bash", checksImage, rev)
		return strings.TrimSpace(string(out)), string(errs), err
	}
	// As the fabricator names it: its own step, handed what its task hands it.
	named := func(pins string) string {
		t.Helper()
		out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: []string{path, "HOME=" + t.TempDir(), "OWNER=o", "PACKAGE=p", "GITHUB_OUTPUT=/dev/stdout",
			"CONTEXT=checks", `READS=["scripts/deliveries.lock"]`, "PINS=" + pins}}, "bash", "scripts/tasks/build/reuse.sh")
		if err != nil {
			t.Fatalf("%v\n%s", err, errs)
		}
		print, _, _ := strings.Cut(strings.TrimPrefix(string(out), "fingerprint="), "\n")
		return print
	}
	if out, errs, err := root.Invoke(parsed.Run{Env: []string{"CONTEXT=nowhere"}}, "bash", "scripts/tasks/build/fingerprint.sh"); err == nil || len(out) != 0 {
		t.Errorf("a build context that holds no file was given a fingerprint, %q\n%s", out, errs)
	}
	was := named("--build-arg GO_VERSION=1.2.3")
	holds := was + " " + was + " " + aDigest + "\nlatest fp-newest " + anotherDigest
	if got, said, err := find("HEAD", holds); err != nil || got != repo+"@"+aDigest {
		t.Errorf("main built the image of what the commit orders, as %s, and it was not found: %q %v\n%s", was, got, err, said)
	}

	root.Write(t, "scripts/deliveries.lock", lockOf("2"))
	root.Commit(t, "a tool moves")
	now := named("--build-arg GO_VERSION=1.2.3")
	if got, said, err := find("HEAD", holds); err != nil || got != repo+"@"+anotherDigest || !strings.Contains(said, "newest one it signed") {
		t.Errorf("main has not built the image of a tool that moved, and the checks were not run in the newest it signed: %q %v\n%s", got, err, said)
	}
	if got, said, err := find("HEAD~1", holds); err != nil || got != repo+"@"+aDigest {
		t.Errorf("the image of an earlier commit is not found while another is checked out: %q %v\n%s", got, err, said)
	}
	for name, tag := range map[string]string{"put there and not signed": now + " unsigned " + aDigest, "main made from something else": now + " " + was + " " + aDigest} {
		if got, said, err := find("HEAD", tag+"\nlatest fp-newest "+anotherDigest); err != nil || got != repo+"@"+anotherDigest {
			t.Errorf("the image under the fingerprint is one %s, and was run in: %q %v\n%s", name, got, err, said)
		}
	}
	root.Write(t, "scripts/versions.env", "GO_VERSION=1.2.4\n")
	root.Commit(t, "a pin moves")
	if got := named("--build-arg GO_VERSION=1.2.4"); got == now {
		t.Error("a pin moved and the fingerprint did not")
	} else if image, said, err := find("HEAD", got+" "+got+" "+aDigest); err != nil || image != repo+"@"+aDigest {
		t.Errorf("the image built with a pin that moved was not found: %q %v\n%s", image, err, said)
	}

	for name, c := range map[string]struct {
		holds string
		env   []string
	}{
		"a registry that is down":         {holds, []string{"REGISTRY_DOWN=1"}},
		"a newest that main never signed": {"latest unsigned " + aDigest, nil},
		"nothing there at all":            {"", nil},
	} {
		if got, said, err := find("HEAD", c.holds, c.env...); err == nil || got != "" {
			t.Errorf("%s: an image was named, %q\n%s", name, got, said)
		}
	}
	root.Write(t, "scripts/versions.env", "OTHER_VERSION=1\n")
	root.Commit(t, "a pin goes")
	if got, said, err := find("HEAD", holds); err == nil || !strings.Contains(said, "does not pin all") {
		t.Errorf("a commit that does not pin what its image is built from was given one: %q\n%s", got, said)
	}
	root.Write(t, workorders.Path, `{"orders":[{"name":"another"}]}`)
	root.Commit(t, "the order goes")
	if got, said, err := find("HEAD", holds); err == nil || !strings.Contains(said, "not one work order named") {
		t.Errorf("a commit with no order for the checks image was given one: %q\n%s", got, said)
	}
}

// scan / workflows (online) (#1104, decided 2026-12-18): main's zizmor, in
// the image main's checks run in, over the change's workflows with the job's
// token; then main's zizmor again with no network, held to what the offline
// lane said. Run as a job runs it, with docker replaced by a program that logs
// what it was asked and answers as main's zizmor would.
func TestTheOnlineScanHoldsTheOfflineLaneToWhatMainsZizmorFinds(t *testing.T) {
	light(t)
	// covers: shell:scripts/tasks/gate/workflows.sh
	root := checksOrder(t, "scripts/tasks/gate/workflows.sh")
	git := func(args ...string) string {
		t.Helper()
		out, errs, err := root.Invoke(parsed.Run{}, "git", args...)
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, errs)
		}
		return strings.TrimSpace(string(out))
	}
	branch := git("branch", "--show-current")
	git("remote", "add", "origin", ".")

	bin := t.TempDir()
	log := filepath.Join(bin, "asked")
	fake := `#!/usr/bin/env bash
echo "$*" >>"$ASKED"
case "$1" in
pull) exit 0 ;;
run) ;;
*) exit 2 ;;
esac
case " $* " in
*/taken/zizmor*) echo "$HELD  -"; exit 0 ;;
*" --offline "*) printf '%s' "$MAINS"; exit "${MAINS_EXIT:-0}" ;;
*) echo "online findings, as zizmor prints them"; exit "${ONLINE_EXIT:-0}" ;;
esac
`
	parsed.WriteProgram(t, filepath.Join(bin, "docker"), fake)
	parsed.WriteProgram(t, filepath.Join(bin, "cosign"), registryOf)
	// The image records the lock's lines for each tool, by their hash.
	_, lines, _ := strings.Cut(strings.TrimSuffix(lockOf("1"), "# [end]\n"), "\n")
	held := sha256Hex([]byte(lines))

	hidden := zizmorFinding("template-injection", ".github/workflows/w.yml", 2, false)
	quiet := zizmorFinding("artipacked", ".github/workflows/w.yml", 4, true)
	scan := func(name, from, said, mains string, extra ...string) (string, string, error) {
		t.Helper()
		_ = os.Remove(log)
		git("checkout", "-q", "-B", name, from)
		run := parsed.Run{Env: append([]string{
			"PATH=" + bin + ":" + os.Getenv("PATH"), "HOME=" + t.TempDir(),
			"GITHUB_ACTIONS=true", "MAIN=" + branch, "GH_TOKEN=t", "ASKED=" + log,
			"OFFLINE_FINDINGS=" + said, "MAINS=" + mains,
			"GITHUB_REPOSITORY=o/r", "HOLDS=latest fp-newest " + aDigest, "HELD=" + held,
		}, extra...), Bare: true}
		out, errs, err := root.Invoke(run, "bash", "scripts/tasks/gate/workflows.sh")
		asked, _ := os.ReadFile(log)
		return string(out) + string(errs), string(asked), err
	}

	out, asked, err := scan("agree", branch, "["+hidden+","+quiet+"]", "["+hidden+"]")
	if err != nil {
		t.Errorf("the offline lane said what main's zizmor finds, a finding it ignores beside it, and the scan failed: %v\n%s", err, out)
	}
	for _, line := range strings.Split(strings.TrimSpace(asked), "\n") {
		switch {
		case strings.HasPrefix(line, "cosign "):
			continue
		case strings.HasPrefix(line, "pull "), strings.Contains(line, "/taken/zizmor"):
		case strings.Contains(line, " --offline "):
			if !strings.Contains(line, "--network none") || strings.Contains(line, "GH_TOKEN") {
				t.Errorf("main's zizmor ran with no network to compare, and was asked: %s", line)
			}
		default:
			if strings.Contains(line, "--network none") || !strings.Contains(line, "-e GH_TOKEN") {
				t.Errorf("main's zizmor ran the online audits without a network or the token: %s", line)
			}
		}
		if !strings.Contains(line, "@"+aDigest) {
			t.Errorf("main's zizmor ran in an image main did not sign: %s", line)
		}
	}
	if strings.Count("\n"+asked, "\nrun ") != 3 || !strings.Contains(asked, " --offline ") {
		t.Errorf("main's zizmor did not run both online and offline:\n%s", asked)
	}

	out, _, err = scan("hides", branch, "[]", "["+hidden+"]")
	if err == nil || !strings.Contains(out, "template-injection .github/workflows/w.yml:3") {
		t.Errorf("the offline lane hid what main's zizmor finds in the same image, and the scan did not fail naming it: %v\n%s", err, out)
	}

	out, _, err = scan("silent", branch, "", "[]")
	if err == nil || !strings.Contains(out, "offline lane said nothing") {
		t.Errorf("the offline lane said nothing at all, and the scan did not fail saying so: %v\n%s", err, out)
	}

	out, _, err = scan("garbled", branch, "not json", "[]")
	if err == nil || !strings.Contains(out, "offline lane said nothing") {
		t.Errorf("the offline lane said something that is not zizmor's findings, and the scan did not fail saying so: %v\n%s", err, out)
	}

	out, _, err = scan("online", branch, "[]", "[]", "ONLINE_EXIT=14")
	if err == nil {
		t.Errorf("main's zizmor found something online, and the scan passed:\n%s", out)
	}

	out, _, err = scan("broken", branch, "[]", "", "MAINS_EXIT=1")
	if err == nil {
		t.Errorf("main's zizmor failed to run offline, and the scan passed:\n%s", out)
	}

	git("checkout", "-q", "-B", "moved", branch)
	root.Write(t, "scripts/deliveries.lock", lockOf("2"))
	root.Commit(t, "the change moves zizmor")
	// While a gate runs, the lock in the checkout is main's.
	root.Write(t, "scripts/deliveries.lock", lockOf("1"))
	out, _, err = scan("moved-scan", "moved", "["+hidden+"]", "[]")
	if err != nil || !strings.Contains(out, "template-injection .github/workflows/w.yml:3") {
		t.Errorf("a change moving zizmor was not passed showing what its own finds: %v\n%s", err, out)
	}

	git("checkout", "-q", "-f", "-B", "two", branch)
	order := `{"name":"` + pullRequestRunnerOrder(t).Name + `","context":"checks"}`
	root.Write(t, workorders.Path, `{"orders":[`+order+`,`+order+`]}`)
	root.Commit(t, "main orders the checks image twice")
	out, _, err = scan("two-scan", "two", "[]", "[]", "MAIN=two")
	if err == nil || !strings.Contains(out, "not one work order named") {
		t.Errorf("main orders two images for the checks and one of them was taken: %v\n%s", err, out)
	}
}

// scan / workflows (offline): the change's own zizmor, which says what it
// found for the online lane to hold it to, offline whatever the lane's
// network, and fails as zizmor does.
func TestTheOfflineScanSaysWhatItFound(t *testing.T) {
	light(t)
	// covers: shell:scripts/tasks/scan/workflows.sh
	root := repository(t).CopyOf(t, "scripts/tasks/scan/workflows.sh")
	bin := t.TempDir()
	log := filepath.Join(bin, "asked")
	fake := `#!/usr/bin/env bash
echo "$*" >>"$ASKED"
case " $* " in
*" --format json "*) printf '[\n  %s\n]\n' "$FOUND" ;;
*) echo "findings, as zizmor prints them" ;;
esac
exit "${FOUND_EXIT:-0}"
`
	parsed.WriteProgram(t, filepath.Join(bin, "zizmor"), fake)
	finding := zizmorFinding("template-injection", ".github/workflows/w.yml", 2, false)
	scan := func(output bool, extra ...string) (string, string, string, error) {
		t.Helper()
		_ = os.Remove(log)
		said := filepath.Join(t.TempDir(), "output")
		env := []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "ASKED=" + log, "FOUND=" + finding}
		if output {
			env = append(env, "GITHUB_OUTPUT="+said)
		}
		out, errs, err := root.Invoke(parsed.Run{Env: append(env, extra...), Bare: true}, "bash", "scripts/tasks/scan/workflows.sh")
		asked, _ := os.ReadFile(log)
		written, _ := os.ReadFile(said)
		return string(out) + string(errs), string(asked), string(written), err
	}

	out, asked, written, err := scan(true, "FOUND_EXIT=14")
	if err == nil {
		t.Errorf("zizmor found something, and the scan passed:\n%s", out)
	}
	if !strings.HasPrefix(written, "workflows=[") || strings.Count(written, "\n") != 1 || !strings.Contains(written, `"template-injection"`) {
		t.Errorf("the scan found something and did not say it, on one line, as workflows=: %q", written)
	}
	if !strings.Contains(asked, "--offline --format json") {
		t.Errorf("what the scan said was not zizmor's offline findings, which are all main's zizmor compares:\n%s", asked)
	}

	out, _, written, err = scan(true)
	if err != nil || !strings.HasPrefix(written, "workflows=[") {
		t.Errorf("zizmor found nothing, and the scan failed or said nothing: %v %q\n%s", err, written, out)
	}

	out, asked, _, err = scan(false)
	if err != nil || strings.Contains(asked, "--format json") {
		t.Errorf("at a terminal the scan is zizmor, once: %v\n%s\n%s", err, asked, out)
	}

	out, _, written, err = scan(true, "FOUND_EXIT=1")
	if err == nil || written != "" {
		t.Errorf("zizmor failed to run, and the scan passed or said what it found: %v %q\n%s", err, written, out)
	}
}
