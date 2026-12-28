// Which versions a published vulnerability is in, and which mend it.
//
// A publisher writes the versions by hand, each in its own way: "< 1.14.9",
// ">= v1.20.0, < v1.20.2", "v0.26.0 - v0.34.1". One that cannot be read is
// said by name, and never taken to be harmless.
package main

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// version is a version as numbers, with what makes it come before the one it
// leads up to.
type version struct {
	numbers [4]int
	before  string
}

// Python writes what leads up to a version with no dash: 2.16.19rc1.
const written = `v?\d+(?:\.\d+){0,3}(?:-[0-9A-Za-z][0-9A-Za-z.]*|(?:a|b|rc)\d+)?`

var (
	aVersion = regexp.MustCompile(`^v?(\d+(?:\.\d+){0,3})(?:-([0-9A-Za-z.-]+)|((?:a|b|rc)\d+))?$`)
	// leadsUp is what a version that is not out yet ends in. An image's own
	// ending, -distroless to one, is no such thing.
	leadsUp = regexp.MustCompile(`^(?:\d|alpha|beta|rc|ea|pre|dev|nightly)`)
	bounded = regexp.MustCompile(`(<=|>=|<|>|=)?\s*(` + written + `)`)
	through = regexp.MustCompile(`^(` + written + `)\s*(?:-|–|to|through)\s*(` + written + `)$`)
)

func versionOf(text string) (version, bool) {
	var v version
	m := aVersion.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return v, false
	}
	for i, n := range strings.Split(m[1], ".") {
		v.numbers[i], _ = strconv.Atoi(n)
	}
	if leadsUp.MatchString(m[2]) {
		v.before = m[2]
	}
	if m[3] != "" {
		v.before = m[3]
	}
	return v, true
}

func (v version) compare(o version) int {
	switch c := slices.Compare(v.numbers[:], o.numbers[:]); {
	case c != 0:
		return c
	case v.before == o.before:
		return 0
	case v.before == "":
		return 1
	case o.before == "":
		return -1
	}
	return slices.CompareFunc(strings.Split(v.before, "."), strings.Split(o.before, "."), func(a, b string) int {
		x, notX := strconv.Atoi(a)
		y, notY := strconv.Atoi(b)
		if notX == nil && notY == nil {
			return cmp.Compare(x, y)
		}
		return strings.Compare(a, b)
	})
}

func (v version) String() string {
	out := strconv.Itoa(v.numbers[0]) + "." + strconv.Itoa(v.numbers[1]) + "." + strconv.Itoa(v.numbers[2])
	if v.numbers[3] != 0 {
		out += "." + strconv.Itoa(v.numbers[3])
	}
	if v.before != "" {
		out += "-" + v.before
	}
	return out
}

// near is how much of two versions is the same: their major and minor, their
// major, or neither.
func (v version) near(o version) int {
	switch {
	case v.numbers[0] != o.numbers[0]:
		return 0
	case v.numbers[1] != o.numbers[1]:
		return 1
	}
	return 2
}

// limit is one end of a range.
type limit struct {
	by string
	at version
}

// span is a range of versions: those within every one of its limits.
type span []limit

func (s span) holds(v version) bool {
	return !slices.ContainsFunc(s, func(l limit) bool {
		c := v.compare(l.at)
		switch l.by {
		case "<":
			return c >= 0
		case "<=":
			return c > 0
		case ">":
			return c <= 0
		case ">=":
			return c < 0
		}
		return c != 0
	})
}

// ends is whether a range names the last version it holds.
func (s span) ends() bool {
	return slices.ContainsFunc(s, func(l limit) bool { return l.by != ">" && l.by != ">=" })
}

// spansIn is the ranges a publisher wrote, and whether all of it was read.
func spansIn(text string) ([]span, bool) {
	text = strings.TrimSpace(text)
	if m := through.FindStringSubmatch(text); m != nil {
		from, _ := versionOf(m[1])
		to, _ := versionOf(m[2])
		return []span{{{">=", from}, {"<=", to}}}, true
	}
	var spans []span
	for part := range strings.SplitSeq(text, "||") {
		var s span
		for _, m := range bounded.FindAllStringSubmatch(part, -1) {
			at, ok := versionOf(m[2])
			if !ok {
				return nil, false
			}
			s = append(s, limit{m[1], at})
		}
		if len(s) == 0 || strings.Trim(bounded.ReplaceAllString(part, ""), ", \t") != "" {
			return nil, false
		}
		spans = append(spans, s)
	}
	return spans, true
}

// versionsIn is every version a text names.
func versionsIn(text string) []version {
	var out []version
	for _, m := range regexp.MustCompile(`\b`+written).FindAllString(text, -1) {
		if v, ok := versionOf(strings.TrimRight(m, ".")); ok && strings.Contains(m, ".") {
			out = append(out, v)
		}
	}
	return out
}

// flaw is one published vulnerability, as it bears on one thing.
type flaw struct {
	// Names is its identifiers. Two sources that share one tell of one flaw.
	Names    []string
	Summary  string
	Severity string
	// By is who announced it, On the day they did, and Page where.
	By, On, Page string
	In           []span
	Fixed        []version
	// Unread is what was written of its versions, where that was not
	// understood.
	Unread string
	// Partly is that a whole range was not understood, so a version past every
	// fix that was may still be in it.
	Partly bool
}

// known is whether a flaw says of a version that it is in it, or is not.
//
// A fix is of the line it is in. That an older line has one says nothing of a
// later line, whose own may not be out: past it is mended only where nothing
// says otherwise, and not sure where a range with no end does.
func (f flaw) known(v version) (in, sure bool) {
	for _, fix := range f.Fixed {
		if v.near(fix) == 2 && v.compare(fix) >= 0 {
			return false, true
		}
	}
	past := !f.Partly && len(f.Fixed) > 0 && v.compare(slices.MaxFunc(f.Fixed, version.compare)) >= 0
	open := false
	for _, s := range f.In {
		switch {
		case !s.holds(v):
		case s.ends() || !past:
			return true, true
		default:
			open = true
		}
	}
	return false, !open && (past || f.Unread == "")
}

// fixFrom is the version nearest to one that mends a flaw: in its own line,
// then under its major version, then after it. Nothing further than nearest
// allows is given.
func (f flaw) fixFrom(v version, nearest int) (version, bool) {
	var best version
	found := false
	for _, fix := range f.Fixed {
		if fix.compare(v) <= 0 || v.near(fix) < nearest {
			continue
		}
		if !found || v.near(fix) > v.near(best) || v.near(fix) == v.near(best) && fix.compare(best) < 0 {
			best, found = fix, true
		}
	}
	return best, found
}

// mend is the smallest version that mends every flaw in v that one no further
// than nearest mends. It is v when there is none. What it lands on is asked
// again, since a later flaw may be in a version that mended an earlier one.
func mend(v version, flaws []flaw, nearest int) version {
	at := v
	for {
		next := at
		for _, f := range flaws {
			if in, _ := f.known(at); !in {
				continue
			}
			if fix, ok := f.fixFrom(at, nearest); ok && v.near(fix) >= nearest && fix.compare(next) > 0 {
				next = fix
			}
		}
		if next == at {
			return at
		}
		at = next
	}
}

// cures is the versions a fix starts from, for one with flaws in it: the smallest
// that mends all it can in the line it is of, and, where some are mended in a
// later one alone, that as well. closest is how near the first has to be: a
// part of the platform keeps to its minor version, a tool to its major.
func cures(v version, flaws []flaw, closest int) []version {
	var out []version
	for _, at := range []version{mend(v, flaws, closest), mend(v, flaws, 0)} {
		if at != v && !slices.Contains(out, at) {
			out = append(out, at)
		}
	}
	return out
}
