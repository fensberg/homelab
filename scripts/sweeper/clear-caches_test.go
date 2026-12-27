package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// aStore is GitHub's cache, holding the entries given and saying what was
// taken out of it. A refusal is answered to every deletion when it is set.
func aStore(t *testing.T, entries []string, refusal int) (*github, *[]string) {
	t.Helper()
	var gone []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer t" {
			t.Errorf("%s %s was asked without the token", r.Method, r.URL)
		}
		if r.Method == http.MethodDelete {
			gone = append(gone, r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
			w.WriteHeader(refusal)
			return
		}
		page := 1
		_, _ = fmt.Sscan(r.URL.Query().Get("page"), &page)
		from := min((page-1)*100, len(entries))
		_, _ = fmt.Fprintf(w, `{"actions_caches":[%s]}`, strings.Join(entries[from:min(from+100, len(entries))], ","))
	}))
	t.Cleanup(srv.Close)
	return &github{repo: "owner/repo", token: "t", api: srv.URL}, &gone
}

func entry(id int, read time.Time) string {
	return fmt.Sprintf(`{"id":%d,"key":"k%d","ref":"refs/heads/main","size_in_bytes":1000000,"last_accessed_at":%q}`,
		id, id, read.Format(time.RFC3339Nano))
}

var noon = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

// What nothing has read for two days goes, whoever wrote it, and what was
// read since stays. An entry GitHub gives no time for is not an old one.
func TestClearCaches_TakesOnlyWhatNothingHasReadForTwoDays(t *testing.T) {
	entries := []string{
		entry(1, noon.Add(-49*time.Hour)),
		entry(2, noon.Add(-47*time.Hour)),
		entry(3, noon),
		`{"id":4,"key":"k4"}`,
	}
	for _, tc := range []struct {
		name    string
		confirm bool
		want    []string
	}{
		{"asked only to say", false, nil},
		{"asked to do it", true, []string{"1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, gone := aStore(t, entries, http.StatusNoContent)
			if code := clearCachesWith(c, noon, tc.confirm); code != 0 {
				t.Errorf("exit %d, want 0", code)
			}
			if !slices.Equal(*gone, tc.want) {
				t.Errorf("deleted %v, want %v", *gone, tc.want)
			}
		})
	}
}

// The verb as the task runs it: told what to do by its flag, and where by what
// GitHub gives a job.
func TestClearCaches_IsToldByTheJobWhereAndByItsFlagWhat(t *testing.T) {
	c, gone := aStore(t, []string{entry(1, time.Now().Add(-72*time.Hour)), entry(2, time.Now())}, http.StatusNoContent)
	t.Setenv("GITHUB_API_URL", c.api)
	t.Setenv("GITHUB_REPOSITORY", c.repo)
	t.Setenv("GITHUB_TOKEN", c.token)
	if code := clearCaches(nil); code != 0 || len(*gone) != 0 {
		t.Errorf("not told to confirm: exit %d having deleted %v, want nothing deleted", code, *gone)
	}
	if code := clearCaches([]string{"-confirm"}); code != 0 || !slices.Equal(*gone, []string{"1"}) {
		t.Errorf("told to confirm: exit %d having deleted %v, want the unread one", code, *gone)
	}
}

// GitHub lists a hundred at a time, and the store held 95 the day this was
// written.
func TestClearCaches_ReadsPastTheFirstPage(t *testing.T) {
	var entries []string
	for i := range 100 {
		entries = append(entries, entry(i, noon))
	}
	c, gone := aStore(t, append(entries, entry(100, noon.Add(-72*time.Hour))), http.StatusNoContent)
	if code := clearCachesWith(c, noon, true); code != 0 || !slices.Equal(*gone, []string{"100"}) {
		t.Errorf("exit %d having deleted %v, want 0 and the one on the second page", code, *gone)
	}
}

// One that is gone already is done. A refusal fails, or the store would fill
// with every sweep green.
func TestClearCaches_FailsWhenGitHubRefuses(t *testing.T) {
	for _, tc := range []struct{ status, want int }{
		{http.StatusNotFound, 0},
		{http.StatusForbidden, 1},
	} {
		c, _ := aStore(t, []string{entry(1, time.Time{}.AddDate(2000, 0, 0))}, tc.status)
		if code := clearCachesWith(c, noon, true); code != tc.want {
			t.Errorf("a deletion answered %d: exit %d, want %d", tc.status, code, tc.want)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer srv.Close()
	if code := clearCachesWith(&github{repo: "owner/repo", token: "t", api: srv.URL}, noon, true); code != 1 {
		t.Errorf("a list GitHub refused: exit %d, want 1", code)
	}
}
