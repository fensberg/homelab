package repo

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"homelab/tests/parsed"
)

// Which versions Renovate cannot move is judged by scripts/security, on
// what this hands it: Renovate's own reading of the checkout, twice, once with
// nothing held back and once as its settings have it. It reads a pull
// request's files, so with no network, no way to write to them and nothing of
// the job's environment. And every fingerprint written here but what a program
// renders, or this estate builds.
//
// Run as shipped, with a docker that leaves a report and a go that keeps what
// it is handed.
func TestRenovateReadsEveryVersionWithNothingHeldBack(t *testing.T) {
	light(t)
	// Whoever's estate this is, its own images are under its owner's name.
	registry, owner := "", ""
	images := imagesRun(t)
	if len(images) == 0 {
		t.Fatal("no manifest here names an image, so whose the estate's own are is not known")
	}
	for _, image := range images {
		if m := regexp.MustCompile(`^(ghcr\.io/([^/]+)/)[^/]+-runner[:@]`).FindStringSubmatch(image); m != nil {
			registry, owner = m[1], m[2]
		}
	}
	if owner == "" {
		t.Fatal("no manifest runs the estate's own runner image, so whose images these are is not known")
	}
	for name, c := range map[string]struct {
		fails  string
		passes bool
	}{
		"both readings":                   {"nothing", true},
		"the one with nothing held back":  {"RENOVATE_FORCE", false},
		"the one as its settings have it": {"as-set", false},
	} {
		t.Run(name, func(t *testing.T) {
			scratch := t.TempDir()
			path := fakeTools(t, map[string]string{
				"docker": `[ "$1" = run ] || exit 0
kind=as-set
case "$*" in *RENOVATE_FORCE=*) kind=RENOVATE_FORCE ;; esac
printf '%s\n' "$@" >"$GIVEN/$kind"
for a in "$@"; do case "$a" in *:/out) echo '{}' >"${a%:/out}/report.json" ;; esac; done
[ "$kind" != "$FAILS" ]`,
				"go": `while [ $# -gt 0 ]; do
	[ "$1" != -fingerprints ] || cp "$2" "$GIVEN/found"
	shift
done`,
			})
			run := parsed.Run{Env: []string{"PATH=" + path, "GIVEN=" + scratch, "FAILS=" + c.fails, "GITHUB_REPOSITORY=" + owner + "/anything"}}
			out, errs, err := repository(t).Invoke(run, "bash", parsed.Here("scripts/tasks/validate/updates.sh"))
			if passed := err == nil; passed != c.passes {
				t.Fatalf("passed is %v, want %v:\n%s%s", passed, c.passes, out, errs)
			}
			if !c.passes {
				return
			}
			handed := func(name string) string {
				body, err := os.ReadFile(filepath.Join(scratch, name))
				if err != nil {
					t.Fatalf("%v:\n%s%s", err, out, errs)
				}
				return string(body)
			}
			for _, kind := range []string{"RENOVATE_FORCE", "as-set"} {
				args := handed(kind)
				if !strings.Contains(args, "--network\nnone\n") {
					t.Errorf("the reading %s has a network:\n%s", kind, args)
				}
				if !strings.Contains(args, ":/repository:ro\n") {
					t.Errorf("the reading %s may write to the checkout:\n%s", kind, args)
				}
				if regexp.MustCompile(`(?m)^--env\n[A-Z_]+$`).MatchString(args) {
					t.Errorf("the reading %s is handed a variable of the job's:\n%s", kind, args)
				}
			}
			for _, held := range []string{`"enabledManagers":[]`, `"includePaths":[]`, `"ignorePaths":[]`, `"packageRules":[]`} {
				if !strings.Contains(handed("RENOVATE_FORCE"), held) {
					t.Errorf("the reading that finds every version does not lift %s", held)
				}
			}
			found := handed("found")
			if !strings.Contains(found, "scripts/tasks/update/versions.sh:") {
				t.Errorf("Renovate's own image is not among the fingerprints:\n%s", found)
			}
			others := []string{"management/versions.json:", registry, "scripts/deliveries.lock:"}
			for file := range vendoredFiles(t, repository(t).Files(t)) {
				others = append(others, file+":")
			}
			for _, moved := range others {
				if strings.Contains(found, moved) {
					t.Errorf("%s is asked of Renovate, and something else moves it", moved)
				}
			}
		})
	}
}

// The one way Renovate is had to read the checkout, by whichever task asks. It
// leaves its report where it is told, says so when Renovate failed, and reads
// nothing for a task that did not say where its own directory is.
func TestAReadingOfRenovateLeavesItsReportWhereItIsTold(t *testing.T) {
	light(t)
	for name, c := range map[string]struct {
		work, exit string
		passes     bool
	}{
		"a reading":            {t.TempDir(), "0", true},
		"one that failed":      {t.TempDir(), "1", false},
		"with nowhere to work": {"", "0", false},
	} {
		path := fakeTools(t, map[string]string{
			"docker": `for a in "$@"; do case "$a" in *:/out) echo "$@" >"${a%:/out}/report.json" ;; esac; done
exit "$EXIT"`,
		})
		run := parsed.Run{Env: []string{"PATH=" + path, "work=" + c.work, "image=an/image", "EXIT=" + c.exit}}
		out, errs, err := repository(t).Invoke(run, "bash", "-c", `set -eu; source "$0"; reads here --env MORE=1`, parsed.Here("scripts/tasks/update/read.sh"))
		if passed := err == nil; passed != c.passes {
			t.Errorf("%s: passed is %v, want %v:\n%s%s", name, passed, c.passes, out, errs)
		}
		if !c.passes {
			continue
		}
		report, err := os.ReadFile(filepath.Join(c.work, "here", "report.json"))
		if err != nil || !strings.Contains(string(report), "--env MORE=1 ") || !strings.Contains(string(report), " an/image renovate ") {
			t.Errorf("%s: %v, %s", name, err, report)
		}
	}
}
