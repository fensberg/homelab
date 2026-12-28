// What is not proposed because something of ours stands in its way.
//
// A version that needs a newer Go, Node, Python, Kubernetes or Talos than we
// run is left out, and so is every later one, for as long as nobody moves what
// it waits for. A serious flaw nobody has mended stays the same way. A run says
// both in its log, which nobody reads, so it hands them on as well: one issue
// is kept for each thing that holds others back
// (scripts/tasks/update/held-back.sh). The week every version waits is none of
// this.
package main

import (
	"cmp"
	"encoding/json"
	"os"
	"path"
	"slices"
	"strings"
	"time"
)

// heldBack is one thing that waits, and what for: Go, Talos, or nothing of
// ours, where it is a flaw with no fix.
type heldBack struct {
	By   string `json:"by"`
	What string `json:"what"`
}

// unfixed is a thing with a serious flaw nobody has mended.
func unfixed(name, at string, flaws []flaw) []heldBack {
	var names []string
	for _, f := range seriousOf(flaws) {
		names = append(names, plain(f.Names[0]))
	}
	if len(names) == 0 {
		return nil
	}
	slices.Sort(names)
	return []heldBack{{What: path.Base(name) + " " + strings.TrimPrefix(at, "v") + ": " + strings.Join(slices.Compact(names), ", ")}}
}

// pastLimits is the newest version of a thing that only what it is held to
// keeps out. One not a week old is not waiting for that yet.
func pastLimits(p pinned, v version, all []published, limits, bars []bar, now time.Time) []heldBack {
	fits := func(_ string, at version) bool { return barred(at, limits) && !barred(at, bars) }
	past := safeAfter(v, all, 0, now, fits)
	if len(past) == 0 {
		return nil
	}
	return []heldBack{{By: "Talos", What: path.Base(p.Name) + " " + strings.TrimPrefix(past[len(past)-1], "v")}}
}

// handedOn is what a run keeps the issues by.
type handedOn struct {
	// Ours is the version of each thing others are held to.
	Ours map[string]string `json:"ours"`
	Held []heldBack        `json:"held"`
}

// writeHeld writes it to a file, and nowhere when none is named.
func (t told) writeHeld(file string) error {
	if file == "" {
		return nil
	}
	held := slices.Clone(t.HeldBack)
	slices.SortFunc(held, func(a, b heldBack) int { return cmp.Or(strings.Compare(a.By, b.By), strings.Compare(a.What, b.What)) })
	body, err := json.Marshal(handedOn{Ours: t.Ours, Held: append([]heldBack{}, slices.Compact(held)...)})
	if err != nil {
		return err
	}
	return os.WriteFile(file, body, 0o600)
}
