// The engineer says what a site can carry.
//
// It takes what was measured of a site and what a change declares, and stamps
// the change or refuses it before it is built. It holds no key, reads no
// vault and changes nothing: everything it is given is a record that holds
// nothing real, and the repository itself. What a site is rated to carry is
// the operator's to decide, written where the engineer reads it; the
// engineer applies a rating and has no authority to set one.
package main

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"homelab/contractor/config"
	"homelab/details/applications"
	"homelab/details/capacity"
	"homelab/details/drafter"
	"homelab/details/repopath"
)

const usage = `engineer says what a site can carry.

usage: engineer <verb> [flags]

verbs:
  stamp   Hold a change to what the site can hold. Has the site's own
          scheduler place what the change asks for on the site as last
          recorded, with each worker gone in turn, and refuses a change
          that leaves work that cannot wait with nowhere to run. It says
          nothing of a change that fits.
`

func main() {
	code := run(os.Args[1:], os.Stdout, os.Stderr)
	if code != 0 {
		os.Exit(code)
	}
}

// run is the program: what it was asked, and where to answer. It returns
// how to exit: zero when the change is stamped, one when it is refused or
// could not be judged, two when it was not asked something it does.
func run(args []string, out, complaints io.Writer) int {
	if len(args) < 1 || args[0] != "stamp" {
		fmt.Fprint(complaints, usage)
		return 2
	}
	here, err := repopath.Here()
	if err != nil {
		fmt.Fprintln(complaints, "error:", err)
		return 2
	}
	return stamp(args[1:], out, complaints, here, archived,
		func(tree string, builds []string, paths ...string) (map[string]json.RawMessage, error) {
			return drafter.Draw(tree, builds, paths...)
		}, realScheduler)
}

// stamp is the verb, with the repository, the way a commit's tree is taken
// out, the way a directory is built and the scheduler handed to it.
func stamp(args []string, out, complaints io.Writer, repository string, treeAt func(repository, revision string) (string, func(), error), draw drawer, place judge) int {
	fs := flag.NewFlagSet("stamp", flag.ContinueOnError)
	fs.SetOutput(complaints)
	site := fs.String("site", "", "The site the change is held to, by its key.")
	record := fs.String("record", "", "The directory the site's as-built record was saved to.")
	base := fs.String("base", "", "The commit the change is a change from.")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *site == "" || *record == "" || *base == "" {
		fmt.Fprintln(complaints, "error: stamp needs -site, -record and -base")
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintln(complaints, "error:", err)
		return 1
	}

	var standing capacity.Snapshot
	raw, err := os.ReadFile(filepath.Join(*record, capacity.File))
	onRecord, unread := err == nil, ""
	switch {
	case errors.Is(err, os.ErrNotExist):
		// Said below, and only if the change asks the site for something.
	case err != nil:
		return fail(err)
	default:
		// A record that cannot be read is no record. It is said below, and
		// only if the change asks the site for something: the record a site
		// holds was written by its last converge, and a pull request that
		// touches nothing a site runs is not that record's to stop.
		if standing, err = capacity.Unmarshal(raw); err != nil {
			onRecord, unread = false, ": "+err.Error()
		}
	}

	// A workload that runs a pod on each worker asks for as many as there
	// are, which the site's own record says. With no record, one: the
	// change is refused below in any case if it asks for anything.
	workers := max(len(standing.Workers()), 1)

	before, done, err := treeAt(repository, *base)
	if err != nil {
		return fail(fmt.Errorf("the tree this change is a change from could not be taken out, so nothing can be compared: %w", err))
	}
	defer done()

	was, err := asked(before, *site, workers, draw)
	if err != nil {
		return fail(fmt.Errorf("before the change: %w", err))
	}
	is, err := asked(repository, *site, workers, draw)
	if err != nil {
		return fail(fmt.Errorf("with the change: %w", err))
	}
	// What the change leaves the site's workers as: fewer, or a different
	// size. A change to them is tried as surely as a change to the work.
	left := unchanged(standing)
	if onRecord {
		if left, err = leftBy(standing, filepath.Join(before, filepath.FromSlash(config.TemplateRel)), filepath.Join(repository, filepath.FromSlash(config.TemplateRel)), *site); err != nil {
			return fail(err)
		}
	}
	// Said only when it is refused. A change that asks the site for what
	// it already runs is the ordinary case, and an answer to every one of
	// them is an answer nobody reads on the day it matters. The operator:
	// "I want negative, not positive, information."
	if !worthTrying(was, is, left) {
		return 0
	}
	if !onRecord {
		fmt.Fprintf(out, "What %s runs is not on record%s.\n\nThis change alters what the site is asked to run.\n\nREFUSED: there is nothing to try the change against. The next converge takes the record.\n", *site, unread)
		return 1
	}
	// What the cluster would refuse to take at all comes before whether it
	// has room: a layer Flux cannot apply applies nothing.
	if edits := edited(was, is); len(edits) > 0 {
		refused, err := refusedEdits(standing.Of(capacity.KindPriorityClass), edits)
		if err != nil {
			return fail(err)
		}
		if len(refused) > 0 {
			fmt.Fprintf(out, "%s, as read %s, would refuse this change as Flux applies it:\n\n%s\n", *site, standing.Taken, strings.Join(refused, "\n"))
			fmt.Fprintf(out, "\nREFUSED: an object the site already has cannot be changed this way. Flux would be refused the whole layer it is in, and every layer behind it. Replace the object instead: an object that carries kustomize.toolkit.fluxcd.io/force: Enabled is deleted and made again when an edit is refused.\n")
			return 1
		}
	}
	waits, err := heldOn(standing, left, was, is, place)
	if err != nil {
		return fail(err)
	}
	if len(waits) == 0 {
		return 0
	}
	fmt.Fprintf(out, "%s, as read %s, tried with this change by the site's own scheduler.\n\n%s\n", *site, standing.Taken, strings.Join(waits, "\n\n"))
	fmt.Fprintf(out, "\nREFUSED: work that cannot wait would have nowhere to run. A pod of an application is tried as the pod its manifest makes; anything else the change raises is tried as that much more, which is close and not exact.\n")
	return 1
}

// archived takes a commit's tree out of the repository into a directory of
// its own: the parts a site's work is declared in, and nothing else.
func archived(repository, revision string) (string, func(), error) {
	dir, err := os.MkdirTemp("", "engineer-before-")
	if err != nil {
		return "", nil, err
	}
	done := func() { _ = os.RemoveAll(dir) }
	// The revision is the operator's, or the workflow's own; it is passed
	// as one argument and never through a shell.
	// The whole tree is asked for and the parts wanted are kept. Asking git
	// for the parts fails outright when one of them is not there, and a
	// repository with no application yet is a repository, not an error.
	wanted := []string{applications.SitesDir + "/", applications.Dir + "/", config.TemplateRel}
	cmd := exec.Command("git", "-C", repository, "archive", "--format=tar", revision)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if err != nil {
		done()
		return "", nil, fmt.Errorf("git archive %s: %w: %s", revision, err, strings.TrimSpace(stderr.String()))
	}
	tr := tar.NewReader(bytes.NewReader(raw))
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			done()
			return "", nil, err
		}
		keep := false
		for _, w := range wanted {
			keep = keep || strings.HasPrefix(h.Name, w)
		}
		if !keep || h.Typeflag != tar.TypeReg {
			continue
		}
		target := filepath.Join(dir, filepath.FromSlash(h.Name))
		if !strings.HasPrefix(target, dir+string(os.PathSeparator)) {
			done()
			return "", nil, fmt.Errorf("the archive holds %q, which is outside it", h.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			done()
			return "", nil, err
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			done()
			return "", nil, err
		}
		if err := os.WriteFile(target, body, 0o644); err != nil {
			done()
			return "", nil, err
		}
	}
	return dir, done, nil
}

// worthTrying is whether a change asks the site anything a trial could
// refuse: different work, or different workers to run it on.
func worthTrying(was, is asks, left machinesLeft) bool {
	return !same(was, is) || left.changed
}
