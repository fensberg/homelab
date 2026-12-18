package repo

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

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

// scan / workflows (online) (#1104, decided 2026-12-18): main's zizmor, in
// the image main pins, over the change's workflows with the job's token;
// then main's zizmor again with no network, held to what the offline lane
// said. Run as a job runs it, with docker replaced by a program that logs
// what it was asked and answers as main's zizmor would.
func TestTheOnlineScanHoldsTheOfflineLaneToWhatMainsZizmorFinds(t *testing.T) {
	light(t)
	// covers: shell:scripts/tasks/gate/workflows.sh
	// covers: shell:scripts/tasks/gate/checks-image.sh
	root := repository(t).CopyOf(t,
		"scripts/tasks/gate/workflows.sh",
		"scripts/tasks/gate/checks-image.sh",
	)
	git := func(args ...string) string {
		t.Helper()
		out, errs, err := root.Invoke(parsed.Run{}, "git", args...)
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, errs)
		}
		return strings.TrimSpace(string(out))
	}
	pool := func(digests ...string) string {
		body := "kind: HelmRelease\nmetadata:\n  name: pull-requests-builds\n"
		for _, d := range digests {
			body += "      image: ghcr.io/o/checks@sha256:" + strings.Repeat(d, 64) + "\n"
		}
		return body
	}
	root.Write(t, fluxTree+"/site0/pools.yaml", pool("a"))
	root.Write(t, ".github/workflows/w.yml", "on: push\n")
	root.Commit(t, "main")
	branch := git("branch", "--show-current")
	git("remote", "add", "origin", ".")

	// The image a commit pins, asked of git, as both gates ask it.
	image := func(rev string) (string, error) {
		t.Helper()
		out, errs, err := root.Invoke(parsed.Run{}, "bash", "scripts/tasks/gate/checks-image.sh", rev)
		return strings.TrimSpace(string(out) + string(errs)), err
	}
	if got, err := image("HEAD"); err != nil || got != "ghcr.io/o/checks@sha256:"+strings.Repeat("a", 64) {
		t.Errorf("the image the builds pool is pinned to was not found, alone: %v\n%s", err, got)
	}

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
*" --offline "*) printf '%s' "$MAINS"; exit "${MAINS_EXIT:-0}" ;;
*) echo "online findings, as zizmor prints them"; exit "${ONLINE_EXIT:-0}" ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}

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
		case strings.HasPrefix(line, "pull "):
		case strings.Contains(line, " --offline "):
			if !strings.Contains(line, "--network none") || strings.Contains(line, "GH_TOKEN") {
				t.Errorf("main's zizmor ran with no network to compare, and was asked: %s", line)
			}
		default:
			if strings.Contains(line, "--network none") || !strings.Contains(line, "-e GH_TOKEN") {
				t.Errorf("main's zizmor ran the online audits without a network or the token: %s", line)
			}
		}
		if !strings.Contains(line, "ghcr.io/o/checks@sha256:"+strings.Repeat("a", 64)) {
			t.Errorf("main's zizmor ran in an image main does not pin: %s", line)
		}
	}
	if strings.Count("\n"+asked, "\nrun ") != 2 || !strings.Contains(asked, " --offline ") {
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
	root.Write(t, fluxTree+"/site0/pools.yaml", pool("b"))
	root.Commit(t, "the change moves the pin")
	out, _, err = scan("moved-scan", "moved", "["+hidden+"]", "[]")
	if err != nil || !strings.Contains(out, "template-injection .github/workflows/w.yml:3") {
		t.Errorf("a change moving the pin was not passed showing what its zizmor finds: %v\n%s", err, out)
	}

	git("checkout", "-q", "-B", "two", branch)
	root.Write(t, fluxTree+"/site0/pools.yaml", pool("b", "c"))
	root.Commit(t, "the change pins two")
	if got, err := image("HEAD"); err == nil || !strings.Contains(got, "2 image(s)") {
		t.Errorf("a commit pinning two images for the builds pool was taken to pin one: %v\n%s", err, got)
	}
	out, _, err = scan("two-scan", "two", "[]", "[]")
	if err == nil || !strings.Contains(out, "2 image(s)") {
		t.Errorf("a change pinning two images for the builds pool was scanned anyway: %v\n%s", err, out)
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
	if err := os.WriteFile(filepath.Join(bin, "zizmor"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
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
