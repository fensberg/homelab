package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"time"

	"homelab/details/ghapi"
)

// unread is how long an entry may go without being read. GitHub's own answer
// is a week, or until the store is over its limit, when it throws out the
// longest unread whoever needs it. The night's filling asks after every part
// the checks use, which counts as a read, so none of those gets this old.
const unread = 48 * time.Hour

// clear-caches deletes what nothing has read for two days from the Actions
// cache (#1304).
//
// A key is made from what its entry holds, so each change of a lock leaves the
// entry before it behind. On 2026-12-27 the store held 10.7 GB against
// GitHub's limit of 10, and 9.67 GB of it was read by no check.
//
// It asks nothing about what an entry is for, because deleting one that was
// wanted breaks nothing: a check downloads what it does not find, and the
// night's filling puts it back.
func clearCaches(args []string) int {
	fs := flag.NewFlagSet("clear-caches", flag.ExitOnError)
	repo := fs.String("repo", envOr("GITHUB_REPOSITORY", ""), "owner/name to inspect")
	confirm := fs.Bool("confirm", false, "actually delete; without this it only reports")
	_ = fs.Parse(args)

	return clearCachesWith(asked(*repo), time.Now(), *confirm)
}

type cacheEntry struct {
	ID   int64     `json:"id"`
	Key  string    `json:"key"`
	Ref  string    `json:"ref"`
	Size int64     `json:"size_in_bytes"`
	Read time.Time `json:"last_accessed_at"`
}

func clearCachesWith(c *github, now time.Time, confirm bool) int {
	entries, err := c.caches()
	if err != nil {
		fmt.Println("could not ask GitHub what is in the cache:", err)
		return 1
	}
	var old []cacheEntry
	var kept, freed int64
	for _, e := range entries {
		// Without a time it cannot be said to be old.
		if e.Read.IsZero() || now.Sub(e.Read) <= unread {
			kept += e.Size
			continue
		}
		old, freed = append(old, e), freed+e.Size
		fmt.Printf("  %s (%s, %d MB): last read %s ago\n", e.Key, e.Ref, e.Size/1e6, now.Sub(e.Read).Round(time.Hour))
	}
	fmt.Printf("%d cache entries, %d MB, were read in the last two days and stay\n", len(entries)-len(old), kept/1e6)
	if len(old) == 0 {
		fmt.Println("no cache entry has gone unread for longer")
		return 0
	}
	if !confirm {
		fmt.Printf("\n%d entries, %d MB, would be deleted. Re-run with -confirm to do it.\n", len(old), freed/1e6)
		return 0
	}
	for _, e := range old {
		if err := c.uncache(e.ID); err != nil {
			fmt.Printf("  %s: not deleted: %v\n", e.Key, err)
			return 1
		}
	}
	fmt.Printf("%d entries, %d MB, deleted\n", len(old), freed/1e6)
	return 0
}

// caches asks for every entry, a page at a time. All of them before any is
// deleted: a deletion moves what is on the pages after it.
func (c *github) caches() ([]cacheEntry, error) {
	const most = 100
	var all []cacheEntry
	for page := 1; ; page++ {
		body, code, err := c.get(ghapi.URL(c.api, "/repos/%s/actions/caches?per_page=%d&page=%d", c.repo, most, page))
		if err != nil {
			return nil, err
		}
		if code != http.StatusOK {
			return nil, fmt.Errorf("GitHub answered %d", code)
		}
		var answer struct {
			Entries []cacheEntry `json:"actions_caches"`
		}
		if err := json.Unmarshal(body, &answer); err != nil {
			return nil, err
		}
		all = append(all, answer.Entries...)
		if len(answer.Entries) < most {
			return all, nil
		}
	}
}

// uncache deletes one entry. GitHub answers 404 when it has gone already,
// which is what was wanted.
func (c *github) uncache(id int64) error {
	return c.send(http.MethodDelete, ghapi.URL(c.api, "/repos/%s/actions/caches/%d", c.repo, id),
		http.StatusNoContent, http.StatusNotFound)
}
