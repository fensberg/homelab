// Which release lines of a thing are still mended, and until when (#1299).
//
// endoflife.date says, for the products it knows. One it does not know is
// proposed as before: that nobody wrote down when a line ends says nothing of
// it. Which product a thing is, the list says itself, by the project or the
// package it is made from, so no table of ours has to.
package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"homelab/details/deliveries"
	"homelab/details/suppliers"
)

const (
	endOfLife = "https://endoflife.date/api/v1"
	// endsSoon is how long before the end of the line we are on a run warns.
	endsSoon = 90 * 24 * time.Hour
)

// line is one release line, by the numbers its versions start with.
type line struct {
	Name  string `json:"name"`
	Over  bool   `json:"isEol"`
	Until string `json:"eolFrom"`
}

// starts is where a line does and where the next one would.
func (l line) starts() (from, next version, ok bool) {
	from, ok = versionOf(l.Name)
	next = from
	next.numbers[strings.Count(l.Name, ".")]++
	return from, next, ok && from.before == ""
}

func (l line) holds(v version) bool {
	from, next, ok := l.starts()
	return ok && v.compare(from) >= 0 && v.compare(next) < 0
}

// products is which product each project and package is of. One that is of two
// is of neither: which of them is meant is not said.
func products(ask asking) (map[string]string, error) {
	var said struct {
		Result []struct {
			Of      string `json:"identifier"`
			Product struct {
				Name string `json:"name"`
			} `json:"product"`
		} `json:"result"`
	}
	if err := askedFor(ask, endOfLife+"/identifiers/purl/", &said); err != nil {
		return nil, err
	}
	if len(said.Result) == 0 {
		return nil, fmt.Errorf("%s names no product, so it is written another way now", endOfLife)
	}
	out := map[string]string{}
	for _, r := range said.Result {
		of := strings.ToLower(r.Of)
		if had, ok := out[of]; ok && had != r.Product.Name {
			out[of] = ""
			continue
		}
		out[of] = r.Product.Name
	}
	return out, nil
}

func askedFor(ask asking, address string, into any) error {
	body, _, err := ask(address, "")
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, into); err != nil {
		return fmt.Errorf("%s: %w", address, err)
	}
	return nil
}

// identifier is what the list knows a thing by.
func identifier(p pinned, place suppliers.Place) string {
	switch {
	case p.Datasource == deliveries.GoVersions:
		return "pkg:github/golang/go"
	case place.Project != "":
		return "pkg:github/" + strings.ToLower(place.Project)
	case len(place.Names) == 1:
		return "pkg:" + strings.ToLower(place.Ecosystem+"/"+place.Names[0])
	}
	return ""
}

func linesOf(ask asking, product string) ([]line, error) {
	var said struct {
		Result struct {
			Releases []line `json:"releases"`
		} `json:"result"`
	}
	err := askedFor(ask, endOfLife+"/products/"+product+"/", &said)
	return said.Result.Releases, err
}

// ended is a bar for each line that is over, but for the one we are on: what
// is still released there is better than what we have.
func ended(v version, lines []line) []bar {
	var out []bar
	for _, l := range lines {
		from, next, ok := l.starts()
		if ok && l.Over && !l.holds(v) {
			out = append(out, bar{why: "release line " + plain(l.Name) + " is no longer supported", at: []version{from, next}, holds: l.holds})
		}
	}
	return out
}

// ending warns of the line we are on, once it is over and before.
func ending(what string, v version, lines []line, now time.Time) []string {
	for _, l := range lines {
		if !l.holds(v) {
			continue
		}
		until, err := time.Parse(time.DateOnly, l.Until)
		switch {
		case l.Over:
			return []string{fmt.Sprintf("::warning title=A release line that is over::%s is of line %s, which its publisher no longer supports", what, plain(l.Name))}
		case err == nil && until.Sub(now) < endsSoon:
			return []string{fmt.Sprintf("::warning title=A release line that ends soon::%s is of line %s, which its publisher supports until %s", what, plain(l.Name), plain(l.Until))}
		}
	}
	return nil
}
