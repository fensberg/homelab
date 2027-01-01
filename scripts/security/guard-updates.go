package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"homelab/details/deliveries"
	"homelab/details/facts"
	"homelab/details/flux"
	"homelab/details/suppliers"
)

// A version nobody can move falls behind with nothing said. So every version
// in this repository is one Renovate moves, and is locked to a fingerprint
// where its format has one (#1098). What Renovate reads with nothing held
// back, which is every version there is, is compared with what it reads as
// .github/renovate.json has it.

// signedImage is the one image that runs by a tag: every machine refuses one
// main did not sign (epoch 18).
const signedImage = facts.RunnerImageImage + ":latest"

// dependency is one version, as Renovate's report has it.
type dependency deliveries.Dependency

// reading is one run of Renovate over the repository.
type reading []dependency

func readingOf(file string) (reading, error) {
	read, err := deliveries.Reading(file)
	var all reading
	for _, d := range read {
		all = append(all, dependency(d))
	}
	return all, err
}

func (d dependency) called() string {
	switch {
	case d.Name != "":
		return d.Name
	case d.Package != "":
		return d.Package
	}
	return d.Written
}

// left is whether Renovate passes a version by. That it had no token of
// GitHub's says nothing of the version: these readings have no network.
func (d dependency) left() bool {
	return d.Skipped != "" && d.Skipped != "github-token-required"
}

// identity is what two readings of one version share.
func (d dependency) identity() [2]string { return [2]string{d.File, d.called()} }

// fingerprint is one sha256 written in a file, as git grep found it.
type fingerprint struct{ file, line, hash, text string }

var hashed = regexp.MustCompile(`(?i)sha(?:256)?["']?[:= ]+["']?([0-9a-f]{64})\b`)

func bare(digest string) string { return strings.TrimPrefix(digest, "sha256:") }

// fingerprintsIn reads git grep's lines, file:number:text.
func fingerprintsIn(found string) ([]fingerprint, error) {
	var all []fingerprint
	for line := range strings.Lines(found) {
		parts := strings.SplitN(strings.TrimSpace(line), ":", 3)
		if len(parts) != 3 {
			return nil, fmt.Errorf("%q is not a line git grep wrote", strings.TrimSpace(line))
		}
		for _, m := range hashed.FindAllStringSubmatch(parts[2], -1) {
			all = append(all, fingerprint{parts[0], parts[1], m[1], strings.TrimSpace(parts[2])})
		}
	}
	if len(all) == 0 {
		return nil, errors.New("no fingerprint was found in the repository, so none was looked for in what Renovate moves")
	}
	return all, nil
}

// noVersion is what Renovate lists that names no version of somebody else's.
func noVersion(d dependency, everything reading, signed string, text func(string) string) bool {
	switch {
	case d.Digest == "" && d.called()+":"+d.Version == signed:
		// The newest image main signed, by a tag that says no version. By its
		// digest it would be one more version nobody moves.
		return true
	case d.Skipped == "local", d.Skipped == "local-dependency", d.Skipped == "workspace":
		return true
	case strings.HasPrefix(d.Version, "${"), d.Datasource == "terraform-module" && strings.Contains(d.Name, "${"):
		// It reads a version written elsewhere, which is listed there.
		return true
	case d.Datasource == "deb":
		// Debian keeps the current version alone. The base it is installed on
		// is held by its digest (policy/conftest/rules/image_bases).
		return true
	case d.Manager == deliveries.ReadsPython && d.File == deliveries.PythonProjectPath:
		// A tool the order writes there from its pin, which is listed too, and
		// which Pythons it is locked for. What the tools bring is moved by
		// making uv's lock again (locksPythonAgain).
		return true
	case d.Manager == deliveries.ReadsRenovate:
		// Which versions Renovate may choose from, and nothing that runs.
		return true
	case d.Manager == "dockerfile" && d.Version == "" && d.Digest == "" && d.Name != "" && !strings.Contains(d.Name, "/"):
		// A build context, by the name its mount gives it.
		return strings.Contains(text(d.File), "from="+d.Name+",") && !strings.Contains(text(d.File), "FROM "+d.Name)
	case d.Manager == "gomod" && strings.HasPrefix(d.Version, "v0.0.0"):
		// A module of ours, taken from the directory beside it.
		return slices.ContainsFunc(everything, func(r dependency) bool {
			return r.Skipped == "local-dependency" && r.File == d.File && strings.HasSuffix(d.Name, path.Base(r.called()))
		})
	}
	return false
}

// hasFingerprint is whether a version's own format takes one beside it. A
// pin in versions.env has its hash in scripts/deliveries.lock, or its chart
// rendered into the tree.
func hasFingerprint(d dependency) bool {
	return d.File != versionsPath && (d.Datasource == "docker" || d.Kind == "action")
}

// rule is one of packageRules, by what it matches on. A narrower one matches
// on something not read here as well.
type rule struct {
	deliveries.Rule
	narrower bool
}

func rulesIn(settings []byte) ([]rule, error) {
	written, err := deliveries.RulesIn(settings)
	if err != nil {
		return nil, err
	}
	var rules []rule
	for _, body := range written {
		var r rule
		var keys map[string]any
		if err := errors.Join(json.Unmarshal(body, &r), json.Unmarshal(body, &keys)); err != nil {
			return nil, err
		}
		for key := range keys {
			read := slices.Contains([]string{"matchManagers", "matchDatasources", "matchDepTypes", "matchDepNames", "matchFileNames"}, key)
			r.narrower = r.narrower || strings.HasPrefix(key, "match") && !read
		}
		r.narrower = r.narrower || slices.ContainsFunc(r.Files, aPattern)
		rules = append(rules, r)
	}
	return rules, nil
}

// switchesOn is whether a rule turns on what Renovate leaves off by itself. A
// rule that matches on anything not read here is not taken to.
func switchesOn(rules []rule, d dependency) bool {
	return slices.ContainsFunc(rules, func(r rule) bool { return r.On != nil && *r.On && !r.narrower && r.over(d) })
}

// aPattern is whether a rule's file is a pattern, which is not worked out
// here: such a rule is taken to be over every file, and to be narrower.
func aPattern(file string) bool { return strings.ContainsAny(file, "*?[{!^$") }

// over is whether what a rule matches on that is read here matches a version.
func (r rule) over(d dependency) bool {
	matches := func(names []string, name string) bool { return names == nil || slices.Contains(names, name) }
	return matches(r.Managers, d.Manager) && matches(r.Datasources, d.Datasource) && matches(r.Kinds, d.Kind) && matches(r.Names, d.Name) &&
		(matches(r.Files, d.File) || slices.ContainsFunc(r.Files, aPattern))
}

var sourced = regexp.MustCompile(`(?m)^# renovate:.* depName=(\S+).*\n(?:#.*\n)*([A-Z0-9_]+)=`)

var atAVersion = regexp.MustCompile(`:\$\{([A-Z0-9_]+)\}[^\s@]*@sha256:`)

// orderedWith is the keys of versions.env whose version Renovate moves and
// then has procurement order: that writes the fingerprint of every image a
// Dockerfile starts from at one, of Node's files, of the image a cloud
// controller runs, of Flux's controllers, of what upgrades a machine to a
// Talos, and of an image our manifests run.
func orderedWith(rules []rule, moved reading, versions string) map[string]bool {
	keys := map[string]bool{}
	for _, m := range sourced.FindAllStringSubmatch(versions, -1) {
		for _, d := range moved {
			if d.File != versionsPath || d.Name != m[1] || d.left() {
				continue
			}
			ordered := slices.ContainsFunc(rules, func(r rule) bool {
				return !r.narrower && r.over(d) && slices.ContainsFunc(r.After.Commands, func(c string) bool {
					return strings.HasSuffix(c, " "+deliveries.OrderVerb)
				})
			})
			off := slices.ContainsFunc(rules, func(r rule) bool { return r.On != nil && !*r.On && r.over(d) })
			keys[m[2]] = ordered && !off
		}
	}
	return keys
}

// bringsImages is the files whose chart Renovate moves with the images it
// ships: a rule over the chart has our command run on its file, and the
// chart is not switched off.
func bringsImages(rules []rule, moved reading) map[string]bool {
	files := map[string]bool{}
	for _, d := range moved {
		if d.Manager != "flux" || d.Kind != "HelmChart" || d.left() {
			continue
		}
		over := func(wanted func(rule) bool) bool {
			return slices.ContainsFunc(rules, func(r rule) bool { return wanted(r) && r.over(d) })
		}
		brings := over(func(r rule) bool {
			return !r.narrower && slices.ContainsFunc(r.After.Commands, func(c string) bool {
				return strings.HasSuffix(c, " "+deliveries.ImageDigestsVerb+" {{{packageFile}}}")
			})
		})
		if brings && !heldStill(rules, d) {
			files[d.File] = true
		}
	}
	return files
}

// heldStill is whether the rules switch a version off. The last rule that
// says so is the one that holds.
func heldStill(rules []rule, d dependency) bool {
	off := false
	for _, r := range rules {
		if r.On != nil && r.over(d) && (!*r.On || !r.narrower) {
			off = !*r.On
		}
	}
	return off
}

// movesWithItsChart is whether what a rule over a release's images switches
// off is each moved by something else: an image with the chart that ships it,
// a chart by a later rule that switches it on again, and the image main signs
// by what builds it. Such a rule is by its reader and its registries alone.
func movesWithItsChart(rule map[string]any, rules []rule, moved reading, signed string, text func(string) string) bool {
	by := 0
	for key := range rule {
		if strings.HasPrefix(key, "match") {
			by++
		}
	}
	if by != 2 || !reflect.DeepEqual(rule["matchManagers"], []any{"flux"}) || !reflect.DeepEqual(rule["matchDatasources"], []any{"docker"}) {
		return false
	}
	brings, matched := bringsImages(rules, moved), 0
	for _, d := range moved {
		if d.Manager != "flux" || d.Datasource != "docker" {
			continue
		}
		matched++
		switch {
		case noVersion(d, moved, signed, text):
		case d.Kind == "HelmChart" && !heldStill(rules, d):
		case d.Kind != "HelmChart" && brings[d.File] && pinnedBeside(text(d.File), d.called()):
		default:
			return false
		}
	}
	return matched > 0
}

var besideAnImage = regexp.MustCompile(`^(tag|digest|sha): `)

var anImage = regexp.MustCompile(`^ *repository: *["']?([^"'\s]+)`)

// pinnedBeside is whether a release names an image with a fingerprint beside
// it, which is what our command moves. One with a version alone is not.
func pinnedBeside(text, image string) bool {
	lines, found := strings.Split(text, "\n"), false
	indent := func(i int) int { return len(lines[i]) - len(strings.TrimLeft(lines[i], " ")) }
	for at, line := range lines {
		m := anImage.FindStringSubmatch(line)
		if m == nil || image != m[1] && !strings.HasSuffix(image, "/"+m[1]) {
			continue
		}
		from, to := at, at
		for from > 0 && indent(from-1) >= indent(at) {
			from--
		}
		for to < len(lines)-1 && indent(to+1) >= indent(at) {
			to++
		}
		if !slices.ContainsFunc(lines[from:to+1], hashed.MatchString) {
			return false
		}
		found = true
	}
	return found
}

// immovable lists each version Renovate does not move, and each that is not
// locked to a fingerprint its format has, by the file it is in.
func immovable(everything, moved reading, rules []rule, found []fingerprint, signed string, text func(string) string) []string {
	var gaps []string
	moves, locked, off := map[[2]string]bool{}, map[[2]string]bool{}, map[[2]string]bool{}
	hashes, written := map[[2]string]bool{}, map[[2]string]bool{}
	elsewhere := map[string]bool{}
	for _, f := range found {
		written[[2]string{f.file, f.hash}] = true
	}
	for _, d := range moved {
		if d.left() || d.Datasource == "docker" && d.Version == "" {
			// A fingerprint with no version beside it is moved to whatever its
			// publisher calls latest.
			continue
		}
		if d.On != nil && !*d.On && !switchesOn(rules, d) {
			off[d.identity()] = true
			continue
		}
		moves[d.identity()] = true
		locked[d.identity()] = locked[d.identity()] || d.Digest != ""
		hashes[[2]string{d.File, bare(d.Digest)}] = true
		elsewhere[d.Datasource+" "+path.Base(d.Package)] = true
	}
	brings, ordered := bringsImages(rules, moved), orderedWith(rules, moved, text(versionsPath))
	for _, d := range everything {
		if brings[d.File] && d.Manager == "flux" && d.Datasource == "docker" && d.Kind != "HelmChart" && pinnedBeside(text(d.File), d.called()) {
			// It moves with its chart.
			continue
		}
		hash := bare(d.Digest)
		if m := hashed.FindStringSubmatch(d.Written); m != nil {
			hash = m[1]
		}
		if written[[2]string{d.File, hash}] || noVersion(d, everything, signed, text) {
			// One with its fingerprint beside it is looked for by that, below.
			continue
		}
		if d.Skipped == "unspecified-version" && elsewhere[d.Datasource+" "+path.Base(d.Package)] {
			// A module takes the version its root says.
			continue
		}
		at := strings.TrimSpace(fmt.Sprintf("%s: %s %s", d.File, d.called(), d.Version))
		switch {
		case moves[d.identity()] && hasFingerprint(d) && !locked[d.identity()]:
			gaps = append(gaps, at+": not locked to a fingerprint")
		case moves[d.identity()]:
		case off[d.identity()]:
			gaps = append(gaps, at+": Renovate leaves this kind alone unless a rule in .github/renovate.json switches it on")
		case d.left():
			gaps = append(gaps, fmt.Sprintf("%s: Renovate cannot read it (%s)", at, d.Skipped))
		default:
			gaps = append(gaps, at+": .github/renovate.json leaves it out")
		}
	}
	for _, f := range found {
		if at := atAVersion.FindStringSubmatch(f.text); at != nil && path.Base(f.file) == "Dockerfile" && ordered[at[1]] {
			continue
		}
		if ordered[deliveries.Controllers[f.file]] && besideAnImage.MatchString(f.text) {
			continue
		}
		if f.file == deliveries.FluxRenderPath && besideAnImage.MatchString(f.text) && ordered[deliveries.FluxVersion] {
			continue
		}
		if f.file == deliveries.DiskImagesPath && runsAnUpgrade.MatchString(f.text) && ordered[deliveries.TalosVersion] {
			continue
		}
		if image := orderedImage(f, ordered); image != "" {
			if slices.ContainsFunc(moved, func(d dependency) bool {
				return d.identity() == [2]string{f.file, image} && !d.left() && !heldStill(rules, d)
			}) {
				gaps = append(gaps, fmt.Sprintf("%s:%s: the order writes %s at its version in %s, and Renovate moves it by itself as well: switch that off in .github/renovate.json", f.file, f.line, image, versionsPath))
			}
			continue
		}
		if !hashes[[2]string{f.file, f.hash}] && !(brings[f.file] && besideAnImage.MatchString(f.text)) {
			gaps = append(gaps, fmt.Sprintf("%s:%s: Renovate does not move this fingerprint: %.110s", f.file, f.line, f.text))
		}
	}
	slices.Sort(gaps)
	return slices.Compact(gaps)
}

// holdsNothing is whether what a rule switches off is no version at all: Go
// modules of ours, which are the directory beside them, or a major version of
// a Go package taken in through another, which is a different package and for
// the one that takes it in to choose. A rule that matches on anything else is
// not taken to be either.
func holdsNothing(rule map[string]any, everything reading) bool {
	list := func(key string) (out []string) {
		values, _ := rule[key].([]any)
		for _, v := range values {
			s, _ := v.(string)
			out = append(out, s)
		}
		return out
	}
	by := 0
	for key := range rule {
		if strings.HasPrefix(key, "match") {
			by++
		}
	}
	if !slices.Equal(list("matchManagers"), []string{"gomod"}) {
		return false
	}
	if by == 3 && slices.Equal(list("matchDepTypes"), []string{"indirect"}) && slices.Equal(list("matchUpdateTypes"), []string{"major"}) {
		return true
	}
	names, matched := list("matchDepNames"), 0
	if by != 2 || len(names) == 0 {
		return false
	}
	for _, d := range everything {
		if d.Manager != "gomod" || !slices.ContainsFunc(names, func(name string) bool { ok, _ := path.Match(name, d.Name); return ok }) {
			continue
		}
		if !noVersion(d, everything, "", nil) {
			return false
		}
		matched++
	}
	return matched > 0
}

// movesWithUVsLock is whether what a rule switches off is the Python tools and
// what they bring, one version at a time: a tool moves with its pin in
// versions.env, and the rest when uv makes its lock again.
func movesWithUVsLock(rule map[string]any, again bool) bool {
	by := 0
	for key := range rule {
		if strings.HasPrefix(key, "match") {
			by++
		}
	}
	return again && by == 2 && reflect.DeepEqual(rule["matchManagers"], []any{deliveries.ReadsPython}) && rule["matchDepTypes"] != nil
}

// locksPythonAgain is whether the settings have uv make its lock again, and
// the lock the tools are installed from written in the same pull request.
func locksPythonAgain(settings any, rules []rule) bool {
	all, _ := settings.(map[string]any)
	reader, _ := all[deliveries.ReadsPython].(map[string]any)
	again, _ := reader["lockFileMaintenance"].(map[string]any)
	return again["enabled"] == true && slices.ContainsFunc(rules, func(r rule) bool {
		return !r.narrower && slices.Contains(r.Files, deliveries.PythonProjectPath) && slices.ContainsFunc(r.After.Commands, func(c string) bool {
			return strings.HasSuffix(c, " "+deliveries.OrderVerb)
		})
	})
}

// movesWithAnother is whether what a rule switches off is versions the order
// pins itself, each when the version it comes with moves. That one has to be
// moved and ordered: held still too, it would leave both behind.
func movesWithAnother(rule map[string]any, ordered map[string]bool, versions string) bool {
	for key := range rule {
		if strings.HasPrefix(key, "match") && key != "matchFileNames" && key != "matchDepNames" {
			return false
		}
	}
	files, _ := rule["matchFileNames"].([]any)
	names, _ := rule["matchDepNames"].([]any)
	if len(files) != 1 || files[0] != versionsPath || len(names) == 0 {
		return false
	}
	keys := map[any][]string{}
	for _, m := range sourced.FindAllStringSubmatch(versions, -1) {
		keys[m[1]] = append(keys[m[1]], m[2])
	}
	return !slices.ContainsFunc(names, func(name any) bool {
		return len(keys[name]) == 0 || slices.ContainsFunc(keys[name], func(key string) bool { return !ordered[deliveries.Follows[key]] })
	})
}

// runsAnUpgrade is an image the order writes beside the disk images of a Talos:
// what upgrades a machine to it, by its name and version.
var runsAnUpgrade = regexp.MustCompile(`^"[a-z0-9./-]+:v[0-9][^"\s]*": "sha256:[0-9a-f]{64}",?$`)

// orderedImage is the image a fingerprint is of, where the order writes it
// into a manifest at its version in versions.env, or nothing.
func orderedImage(f fingerprint, ordered map[string]bool) string {
	if !strings.HasPrefix(f.file, flux.Core) || path.Ext(f.file) != ".yaml" {
		return ""
	}
	for image, key := range deliveries.Images {
		if ordered[key] && deliveries.ImageAt(image).MatchString(f.text) {
			return image
		}
	}
	return ""
}

// movesWithItsPin is whether what a rule switches off is images the order
// writes into our manifests, each when its version in versions.env moves.
// That one has to be moved and ordered: held still too, it would leave both
// behind.
func movesWithItsPin(rule map[string]any, ordered map[string]bool) bool {
	for key := range rule {
		if strings.HasPrefix(key, "match") && key != "matchManagers" && key != "matchDepNames" {
			return false
		}
	}
	names, _ := rule["matchDepNames"].([]any)
	return reflect.DeepEqual(rule["matchManagers"], []any{"kubernetes"}) && len(names) > 0 && !slices.ContainsFunc(names, func(name any) bool {
		image, _ := name.(string)
		return !ordered[deliveries.Images[image]]
	})
}

// switchedOff lists what the settings hold still by name. Renovate reads such
// a version and proposes nothing for it, so a reading alone does not show it.
// harmless is whether a rule that switches something off leaves none behind.
func switchedOff(settings any, harmless func(rule map[string]any) bool) []string {
	var off []string
	switch v := settings.(type) {
	case map[string]any:
		what := "everything it matches"
		for _, by := range []string{"matchDepNames", "matchPackageNames"} {
			if names, ok := v[by].([]any); ok {
				what = strings.Trim(fmt.Sprint(names), "[]")
			}
		}
		if v["enabled"] == false && !harmless(v) {
			off = append(off, ".github/renovate.json: switched off: "+what)
		}
		if allowed, ok := v["allowedVersions"]; ok {
			off = append(off, fmt.Sprintf(".github/renovate.json: held to %v: %s", allowed, what))
		}
		if ignored, ok := v["ignoreDeps"].([]any); ok && len(ignored) > 0 {
			off = append(off, ".github/renovate.json: ignored: "+strings.Trim(fmt.Sprint(ignored), "[]"))
		}
		for _, inner := range v {
			off = append(off, switchedOff(inner, harmless)...)
		}
	case []any:
		for _, inner := range v {
			off = append(off, switchedOff(inner, harmless)...)
		}
	}
	slices.Sort(off)
	return off
}

// nowhere lists each version whose vulnerabilities nobody announces anywhere
// that is looked. It is one to replace: there is no list to put it on (#1098).
// A chart is looked into by the images it runs, each of which is listed too
// where our values name it.
func nowhere(everything reading, entries []suppliers.Announced, signed string, text func(string) string) []string {
	var gaps []string
	for _, d := range everything {
		name := d.Package
		if name == "" {
			name = d.Name
		}
		switch {
		case name == "" || noVersion(d, everything, signed, text):
			continue
		case d.Datasource == "helm", d.Kind == "HelmChart":
			continue
		case d.Datasource == deliveries.KubernetesKinds, d.Datasource == deliveries.GitHubRunners:
			// Kubernetes' own kinds, and the machine GitHub keeps up to date.
			continue
		}
		if _, ok := suppliers.PlaceOf(d.Datasource, name, entries); !ok {
			gaps = append(gaps, fmt.Sprintf("%s: %s: nowhere its vulnerabilities are announced is known. Replace it, or name its project under advisories: in %s", d.File, name, suppliers.Path))
		}
	}
	slices.Sort(gaps)
	return slices.Compact(gaps)
}

// exact is a version that names one release, and not a range or the newest.
var exact = regexp.MustCompile(`^v?\d+(\.\d+)+([-+][0-9A-Za-z.+-]+)?$`)

// writtenTwice lists each thing whose exact version is written in more than
// one file. They move apart, or an update of one is taken for an update of
// both (#1446). A tool and its image are one thing where they are of one
// project and have one name: a project's other images are not.
//
// One that Renovate is told to leave still is written by what moves the other,
// which switchedOff holds it to. An action is held to one place by
// policy/conftest/rules/action_commits, which reads each of its parts, and
// each Go module says for itself what it needs.
func writtenTwice(everything reading, rules []rule, entries []suppliers.Announced, signed string, text func(string) string) []string {
	files, called := map[string][]string{}, map[string]string{}
	for _, d := range everything {
		if !exact.MatchString(d.Version) || d.Manager == deliveries.ReadsActions || d.Manager == "gomod" ||
			noVersion(d, everything, signed, text) || heldStill(rules, d) {
			continue
		}
		name := d.Package
		if name == "" {
			name = d.Name
		}
		thing := d.Datasource + " " + name
		if place, _ := suppliers.PlaceOf(d.Datasource, name, entries); place.Project != "" {
			thing = place.Project + " " + path.Base(name)
		}
		if called[thing] == "" {
			called[thing] = name
		}
		if !slices.Contains(files[thing], d.File) {
			files[thing] = append(files[thing], d.File)
		}
	}
	var gaps []string
	for thing, in := range files {
		if len(in) > 1 {
			gaps = append(gaps, fmt.Sprintf("%s is written in %s. Keep its version in one of them, and have the order write the other", called[thing], strings.Join(in, " and ")))
		}
	}
	slices.Sort(gaps)
	return gaps
}

// touching lists each two fingerprints of different things on lines that
// touch. Each thing moves in a pull request of its own, git reads lines that
// touch as one change, and so whichever is merged second is in conflict and
// has to be made again (#1337, by the Go update merged before it).
//
// A list of Go packages is left out: the lines are where Go's own tool puts
// them.
func touching(everything reading, found []fingerprint, text func(string) string) []string {
	of := map[string]map[int]string{}
	holds := func(file, line string, number int, hash string) {
		before, _, _ := strings.Cut(line, hash)
		words := strings.Fields(before)
		if len(words) == 0 {
			return
		}
		if of[file] == nil {
			of[file] = map[int]string{}
		}
		of[file][number] = words[len(words)-1]
	}
	for _, f := range found {
		if number, err := strconv.Atoi(f.line); err == nil {
			holds(f.file, f.text, number, f.hash)
		}
	}
	for _, d := range everything {
		if d.Digest == "" || d.Manager == "gomod" {
			continue
		}
		for i, line := range strings.Split(text(d.File), "\n") {
			if strings.Contains(line, bare(d.Digest)) {
				holds(d.File, line, i+1, bare(d.Digest))
			}
		}
	}
	var gaps []string
	for file, lines := range of {
		for number, one := range lines {
			if next, ok := lines[number+1]; ok && next != one {
				gaps = append(gaps, fmt.Sprintf("%s:%d: %s and %s, on the next line, move in pull requests of their own, and the second to merge would be in conflict. Put a line between them", file, number, one, next))
			}
		}
	}
	slices.Sort(gaps)
	return gaps
}

func guardUpdates(args []string) int {
	fs := flag.NewFlagSet("guard-updates", flag.ContinueOnError)
	everything := fs.String("everything", "", "Renovate's report with nothing held back")
	moved := fs.String("moved", "", "Renovate's report as its settings have it")
	fingerprints := fs.String("fingerprints", "", "every fingerprint in the repository, as git grep wrote them")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	gaps, read, err := findImmovable(*everything, *moved, *fingerprints, signedImage)
	if err != nil {
		return refusesUpdates(err)
	}
	if len(gaps) == 0 {
		fmt.Printf("Renovate moves every version here, each is locked to a fingerprint where its format has one, its vulnerabilities are announced somewhere, none is written in two files, and no two are on lines that touch (%d read).\n", read)
		return 0
	}
	for _, gap := range gaps {
		fmt.Println(gap)
	}
	return refusesUpdates(fmt.Errorf("%d gaps, listed above. Each is a version that falls behind, or has a vulnerability, with nothing said, or whose update another's would put in conflict. "+
		"Where a line does not say what to do, have Renovate move it, in .github/renovate.json, and its fingerprint with it (#1098)", len(gaps)))
}

func findImmovable(everythingFile, movedFile, fingerprintsFile, signed string) ([]string, int, error) {
	root, err := repositoryRoot()
	if err != nil {
		return nil, 0, err
	}
	everything, err := readingOf(everythingFile)
	if err != nil {
		return nil, 0, err
	}
	moved, err := readingOf(movedFile)
	if err != nil {
		return nil, 0, err
	}
	// What only uv's lock names is read where a rule asks for it, and nowhere
	// else (movesWithUVsLock).
	asSet := slices.DeleteFunc(slices.Clone(moved), func(d dependency) bool {
		return d.Manager == deliveries.ReadsPython && d.Kind == filepath.Base(deliveries.PythonLockPath)
	})
	if len(asSet) > len(everything) {
		return nil, 0, fmt.Errorf("Renovate read %d versions with nothing held back and %d as it is set, so the first reading missed some", len(everything), len(asSet))
	}
	lines, err := os.ReadFile(fingerprintsFile)
	if err != nil {
		return nil, 0, err
	}
	found, err := fingerprintsIn(string(lines))
	if err != nil {
		return nil, 0, err
	}
	var settings any
	body, err := os.ReadFile(filepath.Join(root, deliveries.UpdatesPath))
	if err != nil {
		return nil, 0, err
	}
	if err := json.Unmarshal(body, &settings); err != nil {
		return nil, 0, err
	}
	rules, err := rulesIn(body)
	if err != nil {
		return nil, 0, err
	}
	text := func(file string) string {
		body, _ := os.ReadFile(filepath.Join(root, file))
		return string(body)
	}
	ordered := orderedWith(rules, moved, text(versionsPath))
	again := locksPythonAgain(settings, rules)
	harmless := func(rule map[string]any) bool {
		return holdsNothing(rule, everything) || movesWithAnother(rule, ordered, text(versionsPath)) || movesWithItsPin(rule, ordered) ||
			movesWithItsChart(rule, rules, moved, signed, text) || movesWithUVsLock(rule, again)
	}
	entries, err := suppliers.Announcements([]byte(text(suppliers.Path)))
	if err != nil {
		return nil, 0, err
	}
	var gaps []string
	if !again && slices.ContainsFunc(everything, func(d dependency) bool { return d.Manager == deliveries.ReadsPython }) {
		gaps = append(gaps, ".github/renovate.json: what the Python tools bring does not move: uv is not told to make "+deliveries.PythonLockPath+" again, with the order after it")
	}
	gaps = append(gaps, switchedOff(settings, harmless)...)
	gaps = append(gaps, immovable(everything, moved, rules, found, signed, text)...)
	gaps = append(gaps, touching(everything, found, text)...)
	gaps = append(gaps, writtenTwice(everything, rules, entries, signed, text)...)
	return append(gaps, nowhere(everything, entries, signed, text)...), len(everything), nil
}

func refusesUpdates(err error) int {
	fmt.Fprintf(os.Stderr, "security guard-updates: %v\n", err)
	return 1
}
