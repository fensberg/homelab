package parsed

import (
	"strings"
	"testing"
)

// A module is built from its own directory and every directory of the tree
// a replace points at; one replaced by a version, or by a module path, is
// fetched, and is not.
func TestAModuleIsBuiltFromItsOwnDirectoryAndEveryLocalReplace(t *testing.T) {
	got, err := BuiltFromGoMod("scripts/prog", []byte(`module homelab/prog

go 1.25

require homelab/shared v0.0.0

replace homelab/shared => ../shared

replace example.test/far => example.test/near v1.2.3

replace example.test/here => ./vendored/here
`))
	if err != nil {
		t.Fatal(err)
	}
	want := "scripts/prog,scripts/shared,scripts/prog/vendored/here"
	if strings.Join(got, ",") != want {
		t.Errorf("built from %v, want %s", got, want)
	}
	if _, err := BuiltFromGoMod("x", []byte("module")); err == nil {
		t.Error("a go.mod Go cannot read was read")
	}
}

func TestWhatAModuleAsksForItselfIsToldFromTheRest(t *testing.T) {
	got, err := RequiresOfGoMod([]byte(`module homelab/prog

go 1.25

tool example.test/tool/cmd/run

require (
	example.test/asked v1.0.0
	example.test/tool v1.0.0
	example.test/through v1.0.0 // indirect
)
`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "example.test/asked" {
		t.Errorf("asks for %v, want example.test/asked alone", got)
	}
}

// An import of a second major version fits the first one's path as well, and
// is not one of it.
func TestANewMajorVersionIsNotImportedByTheOldOnesName(t *testing.T) {
	requires := []string{"example.test/parser", "example.test/parser/v2"}
	for imports, want := range map[string]string{
		"example.test/parser/ast":                            "example.test/parser/v2",
		"example.test/parser/v2/ast":                         "example.test/parser",
		"example.test/parser/ast example.test/parser/v2":     "",
		"example.test/parserless example.test/parser/v2/ast": "example.test/parser",
	} {
		if got := strings.Join(NotImported(requires, strings.Fields(imports)), " "); got != want {
			t.Errorf("with %s imported, %q was said to be imported by nothing, want %q", imports, got, want)
		}
	}
}
