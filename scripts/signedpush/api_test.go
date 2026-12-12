package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func stub(t *testing.T, handler http.HandlerFunc) (*api, *[]map[string]any) {
	t.Helper()
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodies = append(bodies, body)
		handler(w, r)
	}))
	t.Cleanup(srv.Close)

	// apiBase is a const, so point the client at the stub by overriding the
	// transport rather than the URL.
	client := srv.Client()
	client.Transport = rewrite{srv.URL, client.Transport}
	return &api{token: "test", http: client}, &bodies
}

type rewrite struct {
	base string
	next http.RoundTripper
}

func (rw rewrite) RoundTrip(r *http.Request) (*http.Response, error) {
	u := strings.TrimPrefix(rw.base, "http://")
	r.URL.Scheme, r.URL.Host = "http", u
	return rw.next.RoundTrip(r)
}

// The entire point of this program. If GitHub declines to sign, that must be a
// hard failure - an unverified commit is exactly the outcome being prevented,
// and nothing downstream would notice it.
func TestCreateCommitRejectsAnUnverifiedResult(t *testing.T) {
	a, _ := stub(t, func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"sha":          "abc123",
			"verification": map[string]any{"verified": false, "reason": "unsigned"},
		})
	})

	_, err := a.createCommit("o", "r", "msg", "tree", []string{"parent"})
	if err == nil {
		t.Fatal("an unverified commit must be an error, not a success")
	}
	if !strings.Contains(err.Error(), "UNVERIFIED") {
		t.Errorf("the error should say the commit was unverified, got: %v", err)
	}
}

func TestCreateCommitAcceptsAVerifiedResult(t *testing.T) {
	a, _ := stub(t, func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"sha":          "abc123",
			"verification": map[string]any{"verified": true, "reason": "valid"},
		})
	})

	sha, err := a.createCommit("o", "r", "msg", "tree", []string{"parent"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sha != "abc123" {
		t.Errorf("got sha %q", sha)
	}
}

// GitHub signs an app's commit only when the request supplies no author,
// committer or signature. Sending any of them silently yields an unsigned
// commit, so the request body is asserted rather than assumed.
func TestCreateCommitSendsNoAuthorshipFields(t *testing.T) {
	a, bodies := stub(t, func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"sha":          "abc123",
			"verification": map[string]any{"verified": true, "reason": "valid"},
		})
	})

	if _, err := a.createCommit("o", "r", "msg", "tree", []string{"parent"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(*bodies) != 1 {
		t.Fatalf("expected one request, got %d", len(*bodies))
	}
	for _, forbidden := range []string{"author", "committer", "signature"} {
		if _, present := (*bodies)[0][forbidden]; present {
			t.Errorf("request carries %q; GitHub will refuse to sign the commit", forbidden)
		}
	}
	for _, required := range []string{"message", "tree", "parents"} {
		if _, present := (*bodies)[0][required]; !present {
			t.Errorf("request is missing %q", required)
		}
	}
}

// The ordinary path never forces. A rewrite has to be asked for explicitly,
// which is what setRefForce is for.
func TestSetRefNeverForces(t *testing.T) {
	a, bodies := stub(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	})

	if err := a.setRef("o", "r", "heads/b", "sha", true); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if force, ok := (*bodies)[0]["force"]; ok && force != false {
		t.Errorf("force = %v, want false or absent", force)
	}
}

// The App's assertion is exchanged for a token of its one installation, and
// anything else - no installation, several, or no token in the answer - is
// refused rather than guessed at.
func TestTheInstallationTokenIsOneInstallations(t *testing.T) {
	for _, c := range []struct {
		name, installs, token, refusal string
		want                           string
	}{
		{"one installation", `[{"id": 7}]`, `{"token": "ghs_x"}`, "", "ghs_x"},
		{"none", `[]`, "", "not installed on any account", ""},
		{"several", `[{"id": 7}, {"id": 8}]`, "", "2 installations", ""},
		{"no token in the answer", `[{"id": 7}]`, `{}`, "no token", ""},
	} {
		a, _ := stub(t, func(w http.ResponseWriter, r *http.Request) {
			if got := r.Header.Get("Authorization"); !strings.HasSuffix(got, "the-assertion") {
				t.Errorf("%s: asked with %q, not the App's assertion", c.name, got)
			}
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/app/installations":
				_, _ = w.Write([]byte(c.installs))
			case r.Method == http.MethodPost && r.URL.Path == "/app/installations/7/access_tokens":
				_, _ = w.Write([]byte(c.token))
			default:
				t.Errorf("%s: unexpected %s %s", c.name, r.Method, r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
			}
		})
		got, err := installationToken("the-assertion", a.http)
		switch {
		case c.refusal == "" && (err != nil || got != c.want):
			t.Errorf("%s: got %q, %v; want %q", c.name, got, err, c.want)
		case c.refusal != "" && (err == nil || !strings.Contains(err.Error(), c.refusal)):
			t.Errorf("%s: got %q, %v; want a refusal saying %q", c.name, got, err, c.refusal)
		}
	}
}

// A branch GitHub does not have is a new branch, not an error; any other
// failure to read it is an error, since publishing on a guess could create
// a branch that exists.
func TestARefIsReadAsThereNotThereOrUnknown(t *testing.T) {
	there, _ := stub(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/o/r/git/ref/heads/b" {
			t.Errorf("read %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"object": {"sha": "abc"}}`))
	})
	if sha, ok, err := there.refSHA("o", "r", "heads/b"); sha != "abc" || !ok || err != nil {
		t.Errorf("an existing branch read as %q, %v, %v", sha, ok, err)
	}
	gone, _ := stub(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message": "Not Found"}`))
	})
	if sha, ok, err := gone.refSHA("o", "r", "heads/b"); sha != "" || ok || err != nil {
		t.Errorf("a missing branch read as %q, %v, %v", sha, ok, err)
	}
	broken, _ := stub(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message": "Forbidden"}`))
	})
	if _, ok, err := broken.refSHA("o", "r", "heads/b"); ok || err == nil {
		t.Errorf("a refused read was taken as an answer: %v, %v", ok, err)
	}
}

// The scratch ref is deleted by its own name, and nothing else.
func TestTheScratchRefIsDeletedByName(t *testing.T) {
	a, _ := stub(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/repos/o/r/git/refs/signing/x" {
			t.Errorf("deleted with %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	if err := a.deleteRef("o", "r", "signing/x"); err != nil {
		t.Errorf("deleting the scratch ref: %v", err)
	}
}
