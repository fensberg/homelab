package repo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab/tests/parsed"
)

// A site's as-built record is published where a pull request's plan takes it
// with no token (#1055): a package of this repository's, tagged by the site's
// key, so the tag is always the newest record of that site. It is pushed by
// oras, linked to the repository so the job's own token may push it again,
// and a run that took no record pushes nothing and leaves the tag on the one
// before.
func TestARecordIsPublishedWhereAPlanTakesItWithNoToken(t *testing.T) {
	light(t)
	digest := "sha256:" + strings.Repeat("e", 64)
	publish := func(root *parsed.Tree, env ...string) (bool, string, string) {
		t.Helper()
		logs := t.TempDir()
		path := fakeTools(t, map[string]string{
			"oras": `echo "oras $*" >> "` + logs + `/ran"
if [ "$1" = push ]; then for f in *.tar; do tar -tf "$f" | sed "s|^|holds |" >> "` + logs + `/ran"; done; echo '{"digest":"` + digest + `"}'; fi
if [ "$1" = login ]; then echo "login password $(cat)" >> "` + logs + `/ran"; fi
`,
		})
		out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: append([]string{"PATH=" + path, "HOME=" + t.TempDir(),
			"SITE=site0", "GH_TOKEN=the-token", "GITHUB_REPOSITORY=Owner/Repo", "GITHUB_SHA=c0ffee", "GITHUB_ACTOR=someone"}, env...)},
			"bash", "scripts/tasks/record/publish.sh")
		ran, _ := os.ReadFile(filepath.Join(logs, "ran"))
		return err == nil, string(ran), string(out) + string(errs)
	}

	root := repository(t).CopyOf(t, "scripts/tasks/record/publish.sh")
	root.Write(t, "as-built/site0/cluster/record.json", "{}\n")
	root.Write(t, "as-built/site0/platform/record.json", "{}\n")
	ok, ran, out := publish(root)
	if !ok {
		t.Fatalf("the record was not published:\n%s", out)
	}
	for _, want := range []string{
		"oras login ghcr.io -u someone --password-stdin",
		"login password the-token",
		"oras push ghcr.io/owner/repo-as-built:site0 ",
		"--artifact-type application/vnd.homelab.as-built.record",
		"--annotation org.opencontainers.image.source=https://github.com/Owner/Repo ",
		"--annotation org.opencontainers.image.revision=c0ffee ",
		"record.tar:application/x-tar",
		"holds ./cluster/record.json",
		"holds ./platform/record.json",
	} {
		if !strings.Contains(ran, want) {
			t.Errorf("publishing did not do %q:\n%s", want, ran)
		}
	}
	if left := root.Script(t, "published/as-built-site0"); strings.TrimSpace(left) != "ghcr.io/owner/repo-as-built@"+digest+" c0ffee" {
		t.Errorf("what was pushed is left to be signed as %q", left)
	}
	if root.Exists("record.tar") {
		t.Error("the archive was left in the checkout")
	}

	if ok, ran, out := publish(repository(t).CopyOf(t, "scripts/tasks/record/publish.sh")); !ok || ran != "" || !strings.Contains(out, "no record of site0") {
		t.Errorf("a run that took no record pushed one, failed, or did not say so: %v\n%s\n%s", ok, ran, out)
	}
	if ok, _, out := publish(root, "SITE="); ok || !strings.Contains(out, "SITE") {
		t.Errorf("a publish naming no site was not refused: %s", out)
	}
}

// Main's converge publishes the record it took, and nothing else does: not
// a converge run from a workstation, which is of whatever was checked out
// there, and not one that failed, which took no record of the estate as
// main has it. A publish that fails leaves the converge as it came out,
// since it has already applied, and says so.
func TestAConvergeInAWorkflowPublishesItsRecordAndNoOtherDoes(t *testing.T) {
	light(t)
	root := repository(t).CopyOf(t, "scripts/tasks/converge/site.sh", "scripts/tasks/record/publish.sh")
	root.WriteExecutable(t, "toolshed/contractor", `mkdir -p as-built/site0/cluster && echo '{}' > as-built/site0/cluster/record.json; exit "${CODE:-0}"`+"\n")
	converge := func(env ...string) (bool, string, string) {
		t.Helper()
		logs := t.TempDir()
		path := fakeTools(t, map[string]string{
			// It reads the password, as oras does: one that ended without
			// reading it now and then broke the pipe it was written to, and
			// failed the login.
			"oras": `echo "oras $1" >> "` + logs + `/ran"
[ "$1" != login ] || cat >/dev/null
[ "$1" != push ] || { echo '{"digest":"sha256:` + strings.Repeat("e", 64) + `"}'; exit "${ORAS_EXIT:-0}"; }
`,
		})
		out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: append([]string{"PATH=" + path, "HOME=" + t.TempDir(),
			"SITE=site0", "GH_TOKEN=t", "GITHUB_REPOSITORY=o/r", "GITHUB_SHA=c0ffee"}, env...)},
			"bash", "scripts/tasks/converge/site.sh")
		ran, _ := os.ReadFile(filepath.Join(logs, "ran"))
		return err == nil, string(ran), string(out) + string(errs)
	}
	if ok, ran, out := converge("GITHUB_ACTIONS=true"); !ok || !strings.Contains(ran, "oras push") {
		t.Errorf("main's converge did not publish the record it took: %v\n%s\n%s", ok, ran, out)
	}
	if ok, ran, _ := converge(); !ok || ran != "" {
		t.Errorf("a converge from a workstation published a record: %v\n%s", ok, ran)
	}
	if ok, ran, _ := converge("GITHUB_ACTIONS=true", "CODE=2"); ok || ran != "" {
		t.Errorf("a failed converge published a record, or did not fail: %v\n%s", ok, ran)
	}
	if ok, _, out := converge("GITHUB_ACTIONS=true", "ORAS_EXIT=1"); !ok || !strings.Contains(out, "::error::the record of site0 was taken and not published") {
		t.Errorf("a publish that failed failed the converge, or said nothing: %v\n%s", ok, out)
	}
}
