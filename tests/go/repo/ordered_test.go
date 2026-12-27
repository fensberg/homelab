package repo

import (
	"strings"
	"testing"

	"homelab/details/deliveries"
	"homelab/tests/parsed"
)

// A change whose version moved with nothing ordered is stopped by the first
// job. It is read from the commit: a gate runs with main's scripts in the
// checkout, and main's lock and pins agree with each other.
func TestAChangeNobodyOrderedIsStoppedFirst(t *testing.T) {
	light(t)
	section := func(kind, name, pin string) string { return "# [" + kind + ": " + name + " " + pin + "]\n# [end]\n" }
	for name, c := range map[string]struct{ pins, lock, says string }{
		"ordered":           {"A_VERSION=2\nB_VERSION=v1\n", section("fetch", "a", "A_VERSION=2") + section("elsewhere", "b-version", "B_VERSION=v1"), ""},
		"a tool":            {"A_VERSION=2\n", section("fetch", "a", "A_VERSION=1") + section("fetch", "a-more", "A_VERSION=1"), "::A_VERSION is now 2, but its lock and checksums are still for 1.%0A"},
		"written elsewhere": {"B_VERSION=v2\n", section("elsewhere", "b-version", "B_VERSION=v1"), "::B_VERSION is now v2, but its lock and checksums are still for v1.%0A"},
		"approved, not yet": {"A_VERSION=2\nC_VERSION=1\n", section("fetch", "a", "A_VERSION=2"), ""},
		"no lock":           {"A_VERSION=2\n", "", ""},
	} {
		root := repository(t).CopyOf(t, "scripts/tasks/gate/ordered.sh")
		root.Write(t, versionPins, c.pins)
		if c.lock != "" {
			root.Write(t, deliveries.Path, c.lock)
		}
		root.Commit(t, "the change")
		root.Write(t, versionPins, "A_VERSION=9\n")
		root.Write(t, deliveries.Path, section("fetch", "a", "A_VERSION=9"))
		out, errs, err := root.Invoke(parsed.Run{}, "bash", "scripts/tasks/gate/ordered.sh")
		if (err != nil) != (c.says != "") || strings.Contains(string(out), "::error title=This should not continue") != (c.says != "") || strings.Count(string(out), "_VERSION is now") > 1 || !strings.Contains(string(out), c.says) {
			t.Errorf("%s: got %v and\n%s%s\nwant %q", name, err, out, errs, c.says)
		}
	}
}
