package deliveries

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestParseReadsEachSectionAndItsLines(t *testing.T) {
	got, err := Parse("# header prose\n\n# [pypi: a-b A_VERSION=1.2]\na-b==1.2 --hash=sha256:x\n# a comment inside\n# [end]\n\n# [fetch: tool TOOL_VERSION=3]\nhttps://example.invalid/tool --hash=sha256:y\n# [end]\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("read %d sections, want 2: %+v", len(got), got)
	}
	a := got["pypi:a-b"]
	if a.VersionKey != "A_VERSION" || a.Version != "1.2" || !slices.Equal(a.Lines, []string{"a-b==1.2 --hash=sha256:x"}) {
		t.Errorf("the pypi section was read as %+v", a)
	}
	if f := got["fetch:tool"]; f.Kind != "fetch" || len(f.Lines) != 1 {
		t.Errorf("the fetch section was read as %+v", f)
	}
}

func TestParseRefusesAMalformedLock(t *testing.T) {
	for _, body := range []string{
		"# [end]\n",
		"# [pypi: a A_VERSION=1]\n# [pypi: b B_VERSION=1]\n",
		"# [pypi: a A_VERSION=1]\na==1 --hash=sha256:x\n# [end]\n# [pypi: a A_VERSION=1]\n# [end]\n",
		"# [pypi: a A_VERSION=1]\na==1\n",
	} {
		if _, err := Parse(body); err == nil {
			t.Errorf("want a refusal for:\n%s", body)
		}
	}
}

// A pin no delivery names has a section of its own under the key Parse gives
// it, so the lock can be held to it. One that a delivery names has none.
func TestAPinNoDeliveryNamesHasASectionOfItsOwn(t *testing.T) {
	got := Elsewhere(map[string]string{"SOME_BASE_VERSION": "4.5.6", "A_TOOL_VERSION": "1"}, map[string]bool{"A_TOOL_VERSION": true})
	want, err := Parse("# [elsewhere: some-base-version SOME_BASE_VERSION=4.5.6]\n# [end]\n")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// Each controller's manifest is beside the values it is rendered with.
func TestAControllerIsRenderedBesideItsValues(t *testing.T) {
	if got := ControllerRender("somewhere/machines-values.yaml"); got != "somewhere/machines.yaml" {
		t.Errorf("got %s", got)
	}
}

// A line that runs an image is found by the image's whole name with a digest
// beside it, and a comment runs nothing.
func TestALineThatRunsAnImageIsRead(t *testing.T) {
	at := "@sha256:" + strings.Repeat("a", 64)
	for line, tag := range map[string]string{
		"          image: r.test/runs/this:1.2" + at: "1.2",
		"- image: r.test/runs/this:1.2" + at + " #":  "1.2",
		"# image: r.test/runs/this:1.2" + at:         "",
		"image: r.test/runs/this-more:1.2" + at:      "",
		"image: rxtest/runs/this:1.2" + at:           "",
		"image: r.test/runs/this:1.2":                "",
	} {
		got := ""
		if m := ImageAt("r.test/runs/this").FindStringSubmatch(line); m != nil {
			got = m[2]
		}
		if got != tag {
			t.Errorf("%q runs it at %q, want %q", line, got, tag)
		}
	}
}

// The installer is Talos's own for a platform and a schematic: one of another
// platform starts the machine as something it is not.
func TestAnInstallerIsNamedByItsPlatformAndSchematic(t *testing.T) {
	const want = "factory.talos.dev/metal-installer/abc"
	if got := InstallerImage("metal", "abc"); got != want {
		t.Errorf("the installer is %s, want %s", got, want)
	}
}
