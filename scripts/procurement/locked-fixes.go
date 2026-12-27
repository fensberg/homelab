// The fixes of what only the npm lock names.
//
// Renovate moves such a package by making the lock again, and pnpm takes
// nothing into a lock that is younger than the week. So a fix waited the week
// however bad the flaw (#1233). What this prints pnpm is told of by name, and
// of nothing else: every other version waits as it did.
//
// A fix waits a day all the same, as pnpm-workspace.yaml has it: a poisoned
// release is usually found within hours, and one can be called a fix (the
// operator, 2026-12-26).
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"
)

const (
	npmRegistry = "https://registry.npmjs.org"
	// aRequest is how many packages one question names, so that the address
	// it is asked at stays one a server takes.
	aRequest = 100
	firstDay = 24 * time.Hour
)

func lockedFixesVerb(args []string) int {
	return lockedFixesTo(args, overTheWeb(os.Getenv("GITHUB_TOKEN")), os.Stdout)
}

func lockedFixesTo(args []string, ask asking, out io.Writer) int {
	fs := flag.NewFlagSet("locked-fixes", flag.ContinueOnError)
	held := fs.String("held", "", "every package the lock holds, name@version, as a JSON list")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	var packages []string
	if err := json.Unmarshal([]byte(*held), &packages); err != nil {
		return refuses("locked-fixes", fmt.Errorf("-held is not a JSON list: %w", err))
	}
	fixes, notes, err := lockedFixes(packages, ask, time.Now())
	say(notes)
	if err != nil {
		return refuses("locked-fixes", err)
	}
	body, err := json.Marshal(fixes)
	if err != nil {
		return refuses("locked-fixes", err)
	}
	fmt.Fprintln(out, string(body))
	return 0
}

// registry is where a lock's packages come from: what GitHub's advisories call
// it, what it is called here, and when it had a version.
type registry struct {
	ecosystem string
	name      string
	reads     func(text string) (version, bool)
	reached   func(name, at string, ask asking) (time.Time, error)
}

var npm = registry{"npm", "npm", versionOf, reachedNPM}

// lockedFixes is the version that mends each flaw announced in a package the
// npm lock holds, as name@version.
func lockedFixes(held []string, ask asking, now time.Time) (fixes, notes []string, err error) {
	mends, notes, err := npm.fixes(held, ask, now)
	fixes = []string{}
	for _, m := range mends {
		fixes = append(fixes, m.name+"@"+m.to)
	}
	return fixes, notes, err
}

// mending is a version that mends a flaw in one a lock holds.
type mending struct {
	name, to, page string
	since          time.Time
}

// fixes is every fix a day old of what a lock holds, each version once.
func (r registry) fixes(held []string, ask asking, now time.Time) (fixes []mending, notes []string, err error) {
	if len(held) == 0 {
		return nil, nil, errors.New("the lock holds no package, so nothing was looked up")
	}
	versions := map[string][]version{}
	for _, one := range held {
		// A scope starts with an @ of its own.
		at := strings.LastIndex(one, "@")
		v, ok := version{}, false
		if at > 0 {
			v, ok = r.reads(one[at+1:])
		}
		if !ok {
			return nil, nil, fmt.Errorf("%q is not a package and its version", one)
		}
		versions[one[:at]] = append(versions[one[:at]], v)
	}
	for some := range slices.Chunk(held, aRequest) {
		for page := gitHubAPI + "/advisories?ecosystem=" + r.ecosystem + "&per_page=100&affects=" + url.QueryEscape(strings.Join(some, ",")); page != ""; {
			body, next, err := ask(page, "")
			if err != nil {
				return nil, nil, fmt.Errorf("the advisories of %s's packages: %w", r.name, err)
			}
			var said []struct {
				Page string `json:"html_url"`
				In   []struct {
					Package struct {
						Name string `json:"name"`
					} `json:"package"`
					Range string `json:"vulnerable_version_range"`
					Fix   string `json:"first_patched_version"`
				} `json:"vulnerabilities"`
			}
			if err := json.Unmarshal(body, &said); err != nil {
				return nil, nil, fmt.Errorf("the advisories of %s's packages: %w", r.name, err)
			}
			for _, a := range said {
				for _, in := range a.In {
					spans, read := spansIn(in.Range)
					for _, v := range versions[in.Package.Name] {
						what := in.Package.Name + " " + v.String()
						switch {
						case !read:
							notes = append(notes, fmt.Sprintf("::notice title=Announced, and not clear about this version::%s may be in %s", what, a.Page))
						case !slices.ContainsFunc(spans, func(s span) bool { return s.holds(v) }):
						case in.Fix == "":
							notes = append(notes, fmt.Sprintf("::warning title=A vulnerability with no fix announced::%s: %s", what, a.Page))
						default:
							fixes = append(fixes, mending{name: in.Package.Name, to: in.Fix, page: a.Page})
						}
					}
				}
			}
			page = next
		}
	}
	slices.SortFunc(fixes, func(a, b mending) int { return strings.Compare(a.name+"@"+a.to, b.name+"@"+b.to) })
	fixes = slices.CompactFunc(fixes, func(a, b mending) bool { return a.name == b.name && a.to == b.to })
	var old []mending
	for _, fix := range fixes {
		if fix.since, err = r.reached(fix.name, fix.to, ask); err != nil {
			return nil, nil, err
		}
		if now.Sub(fix.since) < firstDay {
			notes = append(notes, fmt.Sprintf("::notice title=Waiting out its first day::%s@%s mends a vulnerability and reached %s at %s", fix.name, fix.to, r.name, fix.since.Format(time.RFC3339)))
			continue
		}
		old = append(old, fix)
	}
	slices.Sort(notes)
	return old, append(slices.Compact(notes), fmt.Sprintf("Looked up the %d packages of the %s lock: %d fixes do not wait the week.", len(held), r.name, len(old))), nil
}

// reachedNPM is when npm's registry had a version.
func reachedNPM(name, at string, ask asking) (time.Time, error) {
	body, _, err := ask(npmRegistry+"/"+strings.ReplaceAll(name, "/", "%2F"), "")
	if err != nil {
		return time.Time{}, fmt.Errorf("when %s@%s reached npm: %w", name, at, err)
	}
	var said struct {
		Time map[string]time.Time `json:"time"`
	}
	if err := json.Unmarshal(body, &said); err != nil {
		return time.Time{}, fmt.Errorf("when %s@%s reached npm: %w", name, at, err)
	}
	since, ok := said.Time[at]
	if !ok {
		return time.Time{}, fmt.Errorf("npm does not say when %s@%s reached it", name, at)
	}
	return since, nil
}
