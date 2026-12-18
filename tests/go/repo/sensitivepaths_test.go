package repo

import (
	"homelab/tests/parsed"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The gate, run whole: task review:sensitive-paths as shipped, in a fixture
// repository, with `go` and `gh` stood in by programs that say what they
// were asked. What the gate does is what it hands the estate's programs, in
// order: the standing order first; then the keys a change hands out, worked
// out on every change and asked about under a topic of their own only when
// there are some. A refusal from either fails the gate, and the gate never
// touches a label.
//
// These were properties of the workflow's steps - which step ran, under what
// condition, handed what - read by five configuration rules. The steps are
// one task now (epoch 16, decision 18), so they are asked of what it does.

const gateStandIns = `echo "$(basename "$0") $*" >> "$ASKED"
case "$*" in
  *"scripts/superintendent . enforce-standing-order"*) exit "${FAKE_ORDER:-0}" ;;
  *"scripts/security . challenge-keys"*) printf '%s\n' "$FAKE_KEYS" ;;
  *"scripts/attestation ."*) exit "${FAKE_ATTEST:-0}" ;;
esac`

type gateRun struct {
	ok         bool
	asked      []string
	logs       string
	base, head string
}

// runSensitiveGate runs the gate over a change to one file.
func runSensitiveGate(t *testing.T, env ...string) gateRun {
	t.Helper()
	root := repository(t).CopyOf(t)
	root.Write(t, "other/b.txt", "one\n")
	root.Commit(t, "base")
	root.Write(t, "other/b.txt", "two\n")
	root.Commit(t, "head")
	rev := func(args ...string) string {
		out, errs, err := root.Invoke(parsed.Run{}, "git", args...)
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, errs)
		}
		return strings.TrimSpace(string(out))
	}
	run := gateRun{base: rev("rev-parse", "HEAD~1"), head: rev("rev-parse", "HEAD")}

	asked := filepath.Join(t.TempDir(), "asked")
	path := fakeTools(t, map[string]string{"go": gateStandIns, "gh": gateStandIns})
	scratch := t.TempDir()
	stdout, stderr, err := root.Invoke(parsed.Run{Bare: true, Env: append(env,
		"PATH="+path, "HOME="+scratch, "ASKED="+asked,
		"BASE="+run.base, "HEAD="+run.head, "PR=7", "REPO=example/homelab",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")},
		"bash", "-c", taskScript(t, "review/sensitive-paths.sh"))
	run.ok = err == nil
	run.logs = string(stdout) + string(stderr)
	said, _ := os.ReadFile(asked)
	for _, line := range strings.Split(strings.TrimSpace(string(said)), "\n") {
		if line != "" {
			run.asked = append(run.asked, line)
		}
	}
	return run
}

// asking is each call of the gate's that line names, by what it contains.
func (g gateRun) asking(words string) []string {
	var out []string
	for _, line := range g.asked {
		if strings.Contains(line, words) {
			out = append(out, line)
		}
	}
	return out
}

const keysAsked = "asked=true\ndigest=k3ys\nanchor=scripts/x.go\nreport<<END\na key\nEND"

func TestTheGateAsksAboutWhatAChangeTouchesAndHandsOut(t *testing.T) {
	light(t)

	t.Run("the standing order first, then the keys, asking nobody", func(t *testing.T) {
		g := runSensitiveGate(t, "FAKE_KEYS=asked=false")
		if !g.ok {
			t.Fatalf("the gate failed:\n%s", g.logs)
		}
		if len(g.asked) == 0 || !strings.Contains(g.asked[0], "enforce-standing-order -base "+g.base+" -head "+g.head) {
			t.Errorf("the standing order is not what the gate asks first, of the change's base and head: %q", g.asked)
		}
		if len(g.asking("challenge-keys -base "+g.base+" -head "+g.head)) != 1 {
			t.Errorf("the keys the change hands out were not worked out from its base and head: %q", g.asked)
		}
		if convo := g.asking("scripts/attestation ."); len(convo) != 0 {
			t.Errorf("a change that hands out no key opened a conversation: %q", convo)
		}
	})

	t.Run("a key handed out is asked about in its own conversation", func(t *testing.T) {
		g := runSensitiveGate(t, "FAKE_KEYS="+keysAsked)
		if !g.ok {
			t.Fatalf("the gate failed:\n%s", g.logs)
		}
		convo := g.asking("scripts/attestation .")
		if len(convo) != 1 || !strings.Contains(convo[0], "-topic keys") {
			t.Fatalf("a key handed out opens one conversation under its own topic; the gate asked %q", convo)
		}
		for _, want := range []string{"-digest k3ys ", "-anchor scripts/x.go ", "-head " + g.head + " ", "-pr 7 "} {
			if !strings.Contains(convo[0]+" ", want) {
				t.Errorf("the keys' conversation is not asked with %q: %s", want, convo[0])
			}
		}
	})

	t.Run("a refusal fails the gate", func(t *testing.T) {
		for name, env := range map[string][]string{
			"the standing order":  {"FAKE_ORDER=1", "FAKE_KEYS=" + keysAsked},
			"the acknowledgement": {"FAKE_ATTEST=1", "FAKE_KEYS=" + keysAsked},
		} {
			if g := runSensitiveGate(t, env...); g.ok {
				t.Errorf("%s refused and the gate passed: %q", name, g.asked)
			}
		}
		if g := runSensitiveGate(t, "FAKE_ORDER=1", "FAKE_KEYS="+keysAsked); len(g.asking("scripts/attestation .")) != 0 {
			t.Errorf("a change beyond the standing order was asked about all the same: %q", g.asked)
		}
	})

	t.Run("no label is touched", func(t *testing.T) {
		g := runSensitiveGate(t, "FAKE_KEYS="+keysAsked)
		for _, line := range g.asked {
			if strings.Contains(line, "label") {
				t.Errorf("the gate touches a label: %s. The acknowledgement is a conversation; a label beside it is a second, weaker gate", line)
			}
		}
	})
}
