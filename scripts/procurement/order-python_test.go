package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// shelf is PyPI and pip at once, small enough to follow: every version of a
// package, with what each asks for and how many days ago it came. Versions
// are whole numbers.
type shelf map[string]map[int]onShelf

type onShelf struct {
	needs []string
	days  int
	files []string
}

// fits is whether a version is one that a requirement or a constraint allows.
func fits(spec, name string, v int) bool {
	for _, op := range []string{"==", ">=", "<"} {
		if of, than, ok := strings.Cut(spec, op); ok {
			n, err := strconv.Atoi(than)
			if err != nil {
				panic(spec)
			}
			return of != name || op == "==" && v == n || op == ">=" && v >= n || op == "<" && v < n
		}
	}
	return true
}

func nameIn(spec string) string {
	return strings.FieldsFunc(spec, func(r rune) bool { return strings.ContainsRune("=<>", r) })[0]
}

// resolve takes the newest of each that every limit allows, asking again as
// the limits come in.
func (s shelf) resolve(_ string, wanted, constraints []string) (map[string]resolvedPackage, error) {
	asked := slices.Clone(wanted)
	for {
		out := map[string]resolvedPackage{}
		for i := 0; i < len(asked); i++ {
			name := nameIn(asked[i])
			if _, ok := out[name]; ok {
				continue
			}
			newest := 0
			for v := range s[name] {
				if v > newest && !slices.ContainsFunc(slices.Concat(asked, constraints), func(spec string) bool { return !fits(spec, name, v) }) {
					newest = v
				}
			}
			if newest == 0 {
				return nil, fmt.Errorf("%w: %s", errNoFit, name)
			}
			out[name] = resolvedPackage{name, strconv.Itoa(newest), s[name][newest].needs}
			for _, need := range s[name][newest].needs {
				if !slices.Contains(asked, need) {
					asked = append(asked, need)
				}
			}
		}
		again := false
		for name, p := range out {
			v, _ := strconv.Atoi(p.Version)
			again = again || slices.ContainsFunc(asked, func(spec string) bool { return !fits(spec, name, v) })
		}
		if !again {
			return out, nil
		}
	}
}

func (s shelf) release(name, version string) (published, error) {
	v, _ := strconv.Atoi(version)
	its, ok := s[name][v]
	if !ok {
		return published{}, errors.New("PyPI answered 404")
	}
	files := its.files
	if files == nil {
		files = []string{"h-" + name + "-" + version}
	}
	return published{files, time.Now().Add(-time.Duration(its.days) * 24 * time.Hour)}, nil
}

func (s shelf) index() index { return index{s.resolve, s.release} }

// aShop is a repository with two Python tools at the versions given.
func aShop(t *testing.T, one, two int, lock string) string {
	t.Helper()
	root := t.TempDir()
	for path, body := range map[string]string{
		suppliersPath: "tools:\n  - source: a/one\n    version: ONE_VERSION\n    pypi: one\n  - source: a/two\n    version: TWO_VERSION\n    pypi: two\n",
		versionsPath:  fmt.Sprintf("ONE_VERSION=%d\nTWO_VERSION=%d\n", one, two),
		lockPath:      lock,
	} {
		if err := os.MkdirAll(filepath.Join(root, filepath.Dir(path)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, path), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// aLock is the lock of those two: each needs shared and one package of its own.
const aLock = `# [pypi: one ONE_VERSION=1]
left==1 --hash=sha256:h-left-1
one==1 --hash=sha256:h-one-1
shared==1 --hash=sha256:h-shared-1
# [end]
# [pypi: two TWO_VERSION=1]
right==1 --hash=sha256:h-right-1
shared==1 --hash=sha256:h-shared-1
two==1 --hash=sha256:h-two-1
# [end]
`

func aShelf() shelf {
	return shelf{
		"one":    {1: {needs: []string{"left", "shared"}, days: 90}, 2: {needs: []string{"left", "shared"}, days: 9}},
		"two":    {1: {needs: []string{"right", "shared"}, days: 90}},
		"left":   {1: {days: 90}, 2: {days: 30}},
		"right":  {1: {days: 90}, 2: {days: 30}},
		"shared": {1: {days: 90}, 2: {days: 30}, 3: {days: 2}},
	}
}

func orderedPython(t *testing.T, s shelf, one int, lock string) (string, error) {
	t.Helper()
	body, err := renderDeliveriesLock(aShop(t, one, 1, lock), s.index(), func(string) (string, error) { return "", errors.New("nothing here is fetched") })
	var lines []string
	for line := range strings.Lines(body) {
		if name, _, ok := strings.Cut(line, " --hash"); ok {
			lines = append(lines, name)
		}
	}
	return strings.Join(slices.Compact(lines), " "), err
}

func TestAnOrderMovesNoPythonPackageNobodyAskedFor(t *testing.T) {
	const asLocked = "left==1 one==1 shared==1 right==1 shared==1 two==1"
	for name, c := range map[string]struct {
		change func(shelf)
		one    int
		lock   string
		want   string
	}{
		"nothing moved, with newer ones about": {one: 1, lock: aLock, want: asLocked},
		"a tool that can do with what is held": {one: 2, lock: aLock, want: strings.Replace(asLocked, "one==1", "one==2", 1)},
		"a tool that needs a newer one of its own": {
			change: func(s shelf) { s["one"][2] = onShelf{needs: []string{"left>=2", "shared"}, days: 9} },
			one:    2, lock: aLock, want: "left==2 one==2 shared==2 right==1 shared==2 two==1",
		},
		"a tool that needs what the other holds back": {
			change: func(s shelf) {
				s["one"][2] = onShelf{needs: []string{"left", "shared>=2"}, days: 9}
				s["right"][1] = onShelf{needs: []string{"shared<2"}, days: 90}
				s["two"][1] = onShelf{needs: []string{"right", "shared"}, days: 90}
			},
			one: 2, lock: aLock, want: "left==2 one==2 shared==2 right==2 shared==2 two==1",
		},
		"a tool that brings one that is new here": {
			change: func(s shelf) {
				s["one"][2] = onShelf{needs: []string{"left", "shared", "extra"}, days: 9}
				s["extra"] = map[int]onShelf{1: {days: 60}, 2: {days: 8}, 3: {days: 6}, 4: {days: 0}}
			},
			one: 2, lock: aLock, want: "extra==2 left==1 one==2 shared==1 right==1 shared==1 two==1",
		},
		"a tool chosen in its first week, which brings one as new": {
			change: func(s shelf) {
				s["one"][2] = onShelf{needs: []string{"left", "shared>=3"}, days: 2}
			},
			one: 2, lock: aLock, want: "left==2 one==2 shared==3 right==1 shared==3 two==1",
		},
		"one that Renovate moved": {
			one: 1, lock: strings.Replace(aLock, "left==1", "left==2", 1), want: strings.Replace(asLocked, "left==1", "left==2", 1),
		},
	} {
		s := aShelf()
		if c.change != nil {
			c.change(s)
		}
		if got, err := orderedPython(t, s, c.one, c.lock); err != nil || got != c.want {
			t.Errorf("%s:\n got %s, %v\nwant %s", name, got, err, c.want)
		}
	}
}

func TestAPythonOrderThatCannotBeKeptIsRefused(t *testing.T) {
	apart := strings.Replace(aLock, "shared==1", "shared==2", 1)
	for name, c := range map[string]struct {
		change func(shelf)
		one    int
		lock   string
		want   string
	}{
		"one package at two versions": {one: 1, lock: apart, want: "holds shared at"},
		"a line that is no package":   {one: 1, lock: strings.Replace(aLock, "left==1", "left", 1), want: "is not a package"},
		"what is held fits no more, no tool moved": {
			change: func(s shelf) { s["two"][1] = onShelf{needs: []string{"right", "shared>=2"}, days: 90} },
			one:    1, lock: aLock, want: errNoFit.Error(),
		},
		"a tool that needs one too young to take": {
			change: func(s shelf) { s["one"][2] = onShelf{needs: []string{"left", "shared>=3"}, days: 9} },
			one:    2, lock: aLock, want: "too young to be taken: shared<3",
		},
		"a tool PyPI does not have": {one: 3, lock: aLock, want: "looking up one 3"},
	} {
		s := aShelf()
		if c.change != nil {
			c.change(s)
		}
		if got, err := orderedPython(t, s, c.one, c.lock); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want a refusal with %q, got %q, %v", name, c.want, got, err)
		}
	}
}

// pip that could not reach PyPI has not said that nothing fits, so nothing is
// let go for it.
func TestAPlaceThatCannotBeReachedMovesNothing(t *testing.T) {
	s, asked := aShelf(), map[string]int{}
	var one sync.Mutex
	down := index{func(python string, _, _ []string) (map[string]resolvedPackage, error) {
		one.Lock()
		defer one.Unlock()
		asked[python]++
		return nil, pipRefused(errors.New("exit status 1"), "ERROR: Could not connect to pypi.org")
	}, s.release}
	if _, err := renderDeliveriesLock(aShop(t, 2, 1, aLock), down, nil); err == nil || errors.Is(err, errNoFit) || asked[lockedPythons[0]] != 1 {
		t.Errorf("asked pip %v times and got %v, want one refusal that is not about what fits", asked, err)
	}
	if err := pipRefused(errors.New("exit status 1"), "ERROR: ResolutionImpossible: for help visit"); !errors.Is(err, errNoFit) {
		t.Errorf("pip saying that nothing fits reads as %v", err)
	}
}

func TestTheHashesOfAHeldPackageAreItsOwn(t *testing.T) {
	s := aShelf()
	s["left"][1] = onShelf{days: 90, files: []string{"added-later", "h-left-1"}}
	root := aShop(t, 1, 1, aLock)
	got, err := renderDeliveriesLock(root, s.index(), nil)
	if err != nil || !strings.Contains(got, "\nleft==1 --hash=sha256:h-left-1\n") {
		t.Errorf("a file added to a release after it was locked was taken: %v\n%s", err, got)
	}
	// Renovate writes the version and leaves the hashes of the one before.
	moved := aShop(t, 1, 1, strings.Replace(aLock, "left==1", "left==2", 1))
	got, err = renderDeliveriesLock(moved, s.index(), nil)
	if err != nil || !strings.Contains(got, "\nleft==2 --hash=sha256:h-left-2\n") {
		t.Errorf("a package that moved kept the hashes of its old version: %v\n%s", err, got)
	}
}

func pythonRules(t *testing.T, s shelf, lock string, ask asking) (map[string]moveRule, []string, error) {
	t.Helper()
	rules, _, err := pythonPackages(aShop(t, 1, 1, lock), s.index(), &library{ask: ask}, time.Now())
	moves, still := map[string]moveRule{}, []string(nil)
	for _, r := range rules {
		if !slices.Equal(r.Files, []string{lockPath}) {
			t.Errorf("a rule for %v is not for the lock alone: %v", r.Names, r.Files)
		}
		if r.On != nil {
			still = append(still, r.Names...)
			continue
		}
		moves[strings.Join(r.Names, " ")] = r
	}
	return moves, still, err
}

func noFlaw(string, string) ([]byte, string, error) { return []byte(`{}`), "", nil }

func TestRenovateIsToldWhichPythonPackagesCanMove(t *testing.T) {
	s := aShelf()
	s["two"][1] = onShelf{needs: []string{"right<2", "shared"}, days: 90}
	moves, still, err := pythonRules(t, s, aLock, noFlaw)
	if err != nil {
		t.Fatal(err)
	}
	if len(moves) != 2 || moves["left"].AllowedVersions != exactly("", "2") || moves["shared"].AllowedVersions != exactly("", "2") || moves["left"].Age != "" {
		t.Errorf("want left and shared at 2, and shared's 3 left for its age: %+v", moves)
	}
	if want := []string{"one", "right", "two"}; !slices.Equal(still, want) {
		t.Errorf("left alone: %v, want %v: the tools themselves, and what one of them holds back", still, want)
	}
	if _, _, err := pythonRules(t, s, "", noFlaw); err == nil {
		t.Error("a lock with no Python package was looked up as if it had one")
	}
}

func TestAPythonFixDoesNotWaitTheWeek(t *testing.T) {
	asked := 0
	mends3 := func(string, string) ([]byte, string, error) {
		asked++
		return []byte(`{"vulns":[{"id":"GHSA-x","affected":[{"package":{"name":"shared","ecosystem":"PyPI"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"3"}]}]}]}]}`), "", nil
	}
	moves, _, err := pythonRules(t, aShelf(), aLock, mends3)
	if err != nil {
		t.Fatal(err)
	}
	if got := moves["shared"]; got.AllowedVersions != exactly("", "3") || got.Age == "" {
		t.Errorf("shared's 3 mends a flaw in the 1 that is held and is two days old: %+v (asked %d times)", got, asked)
	}
	s := aShelf()
	s["shared"][3] = onShelf{days: 0}
	if moves, _, err = pythonRules(t, s, aLock, mends3); err != nil || moves["shared"].AllowedVersions != exactly("", "2") {
		t.Errorf("a fix in its first day was taken: %+v, %v", moves["shared"], err)
	}
}

func TestThePythonPackagesArePrintedAsRenovatesRules(t *testing.T) {
	var out bytes.Buffer
	if code := pythonPackagesTo(nil, aShop(t, 1, 1, aLock), aShelf().index(), noFlaw, &out); code != 0 {
		t.Fatalf("ended with %d", code)
	}
	var rules []map[string]any
	if err := json.Unmarshal(out.Bytes(), &rules); err != nil || len(rules) == 0 || rules[len(rules)-1]["enabled"] != false {
		t.Errorf("not rules that end with what is left alone: %v\n%s", err, out.String())
	}
	out.Reset()
	if code := pythonPackagesTo(nil, t.TempDir(), aShelf().index(), noFlaw, &out); code == 0 || out.Len() > 0 {
		t.Errorf("a repository with no lock ended with %d and printed %q", code, out.String())
	}
	if code := pythonPackagesTo([]string{"-nothing"}, "", index{}, noFlaw, &out); code != 2 {
		t.Errorf("a flag it does not have ended with %d", code)
	}
}

// PyPI is asked once for each release, however many times one is looked at:
// an order and its age both ask.
func TestPyPIIsAskedOnceForEachRelease(t *testing.T) {
	was := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = was })
	asked := map[string]int{}
	http.DefaultTransport = answering(func(r *http.Request) (*http.Response, error) {
		asked[r.URL.String()]++
		status, body := http.StatusOK, `{"urls":[{"upload_time_iso_8601":"2026-12-02T10:00:00Z","digests":{"sha256":"aa"}}]}`
		switch {
		case strings.Contains(r.URL.Path, "/gone/"):
			status = http.StatusNotFound
		case strings.Contains(r.URL.Path, "/undated/"):
			body = `{"urls":[{"digests":{"sha256":"aa"}}]}`
		case strings.Contains(r.URL.Path, "/down/"):
			return nil, errors.New("no route")
		}
		return &http.Response{StatusCode: status, Status: http.StatusText(status), Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	release := pypiReleases()
	for range 2 {
		if its, err := release("Some.Tool", "1.0"); err != nil || len(its.Hashes) != 1 || its.At.IsZero() {
			t.Errorf("%+v, %v", its, err)
		}
	}
	if n := asked["https://pypi.org/pypi/Some.Tool/1.0/json"]; n != 1 || len(asked) != 1 {
		t.Errorf("asked %v, want one question", asked)
	}
	for _, name := range []string{"gone", "undated", "down"} {
		if _, err := release(name, "1.0"); err == nil {
			t.Errorf("%s: no refusal, so nothing says its hashes or its age are missing", name)
		}
	}
}

func TestThePythonPackagesVerbTakesNoFlag(t *testing.T) {
	if got := pythonPackagesVerb([]string{"-nothing"}); got != 2 {
		t.Errorf("a flag it does not have ended with %d", got)
	}
}
