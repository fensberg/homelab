package repo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab/tests/parsed"
)

// heldBackTask keeps one issue for each thing that holds newer versions back
// (epoch 18).
const heldBackTask = "update/held-back.sh"

// fakeHeldBack is gh as that task uses it: OPEN is what is open already, and
// each thing it is told to do is a line of $OUT/did, a line's end written as
// one space.
const fakeHeldBack = `#!/usr/bin/env bash
set -euo pipefail
case "$1 $2" in
  "issue list") printf '%s' "${OPEN:-[]}" ;;
  "issue create"|"issue edit"|"issue close")
    printf '%s\n' "$(printf '%s ' "$@" | tr '\n' ' ')" >> "$OUT/did"
    [ "$2" != create ] || echo https://example.invalid/issues/9 ;;
  *) echo "the stand-in gh does not answer: $*" >&2; exit 1 ;;
esac
`

// One issue is kept for each thing others wait for. It is written again when
// what waits changes, left alone when nothing did, and closed when nothing
// waits. Nobody else's is touched, whatever it says.
func TestEachThingThatHoldsOthersBackKeepsOneIssue(t *testing.T) {
	light(t)
	root := repository(t).CopyOf(t, "scripts/tasks/"+heldBackTask)
	bin := t.TempDir()
	parsed.WriteProgram(t, filepath.Join(bin, "gh"), fakeHeldBack)
	after := func(held, open string) string {
		t.Helper()
		out := t.TempDir()
		run := parsed.Run{Bare: true, Env: []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "OUT=" + out,
			"HELD=" + held, "OPEN=" + open, "GH_TOKEN=x", "RUN_URL=https://example.invalid/run"}}
		if stdout, stderr, err := root.Invoke(run, "bash", "scripts/tasks/"+heldBackTask); err != nil {
			t.Fatalf("held %s, open %s: %v\n%s%s", held, open, err, stdout, stderr)
		}
		did, _ := os.ReadFile(filepath.Join(out, "did"))
		return strings.TrimSpace(string(did))
	}
	issue := func(body, by string) string {
		return `[{"number":5,"title":"x","body":"` + strings.ReplaceAll(body, "\n", `\r\n`) + `","author":{"login":"` + by + `"}}]`
	}
	const ours, python = "app/github-actions", `[{"by":"Python","at":"1.2.3","waits":["one 4.5","two 6.7"]}]`
	const mark = "<!-- held back by: Python -->"

	did := after(python, "")
	for _, want := range []string{"issue create", "Python is holding back newer versions", "We run Python 1.2.3", "- one 4.5 - two 6.7", mark, "issue edit https://example.invalid/issues/9 --type Tech debt"} {
		if !strings.Contains(did, want) {
			t.Errorf("nothing is open, and what it does has no %q:\n%s", want, did)
		}
	}
	if did := after(`[{"by":"","at":"","waits":["tool 1.0.0: CVE-1"]}]`, ""); !strings.Contains(did, "No fix is out for a serious flaw in tool") || !strings.Contains(did, "tool 1.0.0: CVE-1") {
		t.Errorf("a flaw with no fix opens\n%s", did)
	}
	if did := after(python, issue("Less.\n\n"+mark, ours)); !strings.HasPrefix(did, "issue edit 5 --body") || strings.Contains(did, "create") || !strings.Contains(did, "- two 6.7") {
		t.Errorf("more waits than the open issue says, and it did\n%s", did)
	}
	if did := after(`[]`, issue("Less.\n\n"+mark, ours)); !strings.HasPrefix(did, "issue close 5 ") || strings.Contains(did, "\n") {
		t.Errorf("nothing waits any more, and it did\n%s", did)
	}
	for name, open := range map[string]string{"one somebody else opened": issue("Less.\n\n"+mark, "somebody"), "one of ours about something else": issue("Another.", ours)} {
		if did := after(`[]`, open); did != "" {
			t.Errorf("%s was touched:\n%s", name, did)
		}
		if did := after(python, open); !strings.HasPrefix(did, "issue create") {
			t.Errorf("%s was taken for the one to keep:\n%s", name, did)
		}
	}
}
