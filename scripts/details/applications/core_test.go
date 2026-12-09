package applications

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab/details/holds"
	"homelab/details/sizing"
)

func TestTheCoresDeclarationIsReadWholeOrNotAtAll(t *testing.T) {
	good := `{"_comment": ["x"],
		"routes": {"door": 45},
		"names": {"board": "door"},
		"holds": [{"what": "history", "lifetime": "site", "lives_on": "machine", "held_by": "HelmRelease/metrics"}],
		"sized_from": {"HelmRelease/a": {"*": {"kind": "estimate", "basis": "chosen"}}}}`
	got, err := ParseCore([]byte(good))
	switch {
	case err != nil:
		t.Fatalf("a sound declaration was refused: %v", err)
	case got.Routes["door"] != 45 || got.Names["board"] != "door":
		t.Errorf("the routes and names were read as %v and %v", got.Routes, got.Names)
	case len(got.Holds) != 1 || got.Holds[0].Owner != holds.Core || got.Holds[0].Path != CoreDeclaration:
		t.Errorf("what it holds was read as %+v, not as the core's in %s", got.Holds, CoreDeclaration)
	case got.SizedFrom["HelmRelease/a"][sizing.EveryPod].Kind != sizing.Estimate:
		t.Errorf("where its sizes came from was read as %+v", got.SizedFrom)
	}
	for name, c := range map[string]struct{ body, want string }{
		"a field nothing reads":         {`{"holds": [], "keeps": []}`, "unknown field"},
		"a route that is no Service":    {`{"routes": {"No Door": 45}}`, "not a name a Service can have"},
		"a route out of the band":       {`{"routes": {"door": 64}}`, "from 1 to 63"},
		"an asset that is not sound":    {`{"holds": [{"what": "history", "lifetime": "site", "lives_on": "machine"}]}`, "held_by"},
		"an object that is not one":     {`{"sized_from": {"a": {"*": {"kind": "estimate", "basis": "x"}}}}`, `"a"`},
		"a source that is not believed": {`{"sized_from": {"HelmRelease/a": {"*": {"kind": "measured", "basis": "x"}}}}`, "HelmRelease/a"},
		"a list where a file belongs":   {`[]`, "not a declaration this reads"},
	} {
		if _, err := ParseCore([]byte(c.body)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: wanted a refusal saying %q, got %v", name, c.want, err)
		}
	}

	root := t.TempDir()
	if got, err := ReadCore(root); err != nil || got.Routes != nil || got.Holds != nil || got.SizedFrom != nil {
		t.Errorf("a repository with no such file was read as %+v, %v", got, err)
	}
	path := filepath.Join(root, filepath.FromSlash(CoreDeclaration))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(good), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadCore(root); err != nil || len(got.Holds) != 1 || len(got.SizedFrom) != 1 {
		t.Errorf("the core's file was read as %+v, %v", got, err)
	}
	if err := os.WriteFile(path, []byte(`{`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadCore(root); err == nil {
		t.Error("a core file that does not parse was read as declaring nothing")
	}
}
