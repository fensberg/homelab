package applications

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"homelab/details/holds"
	"homelab/details/sizing"
)

// CoreDeclaration is where the core declares itself, from the top of the
// repository: beside the modules that build what every site runs, and
// outside the Flux tree, because Flux does not read it (#962).
const CoreDeclaration = "modules/infrastructure/core.json"

// Core is the core's declaration: the part of an application's that a
// thing every site runs can have. It is not chosen, removed or released on
// its own, so it requires nothing, is given no secrets and makes no release.
type Core struct {
	// Comment is for the reader of the file. Nothing reads it.
	Comment []string `json:"_comment,omitempty"`
	// Routes are as an application's.
	Routes map[string]int `json:"routes,omitempty"`
	// Names are what a person types, each against the route it is reached
	// at. Judged by the applications module, which sees every route; named
	// here so the file is read whole and a misspelled field is refused.
	Names map[string]string `json:"names,omitempty"`
	// Holds are as an application's, owned by the core.
	Holds []holds.Asset `json:"holds,omitempty"`
	// SizedFrom is as an application's.
	SizedFrom sizing.Declared `json:"sized_from,omitempty"`
}

// ReadCore reads the core's declaration. A repository with no such file has
// a core that declares nothing, which the guards over what it reserves and
// holds then judge.
func ReadCore(repoRoot string) (Core, error) {
	raw, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(CoreDeclaration)))
	if os.IsNotExist(err) {
		return Core{}, nil
	}
	if err != nil {
		return Core{}, err
	}
	return ParseCore(raw)
}

// ParseCore reads the core's declaration and refuses what an application's
// would be refused for.
func ParseCore(raw []byte) (Core, error) {
	var c Core
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return c, fmt.Errorf("%s is not a declaration this reads: %w", CoreDeclaration, err)
	}
	if err := checkRoutes(CoreDeclaration, c.Routes); err != nil {
		return c, err
	}
	if err := c.SizedFrom.Check(CoreDeclaration); err != nil {
		return c, err
	}
	held, err := holds.Owned(c.Holds, holds.Core, CoreDeclaration)
	if err != nil {
		return c, err
	}
	c.Holds = held
	return c, nil
}
