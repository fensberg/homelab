package repo

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"homelab/details/deliveries"
	"homelab/superintendent/signature"
	"homelab/tests/parsed"
)

const (
	signedPackage = "ghcr.io/owner/repo-thing"
	aCommit       = "c0ffee0123456789c0ffee0123456789c0ffee01"
	madeFrom      = "fp-0123456789abcdef"
)

var (
	aDigest       = "sha256:" + strings.Repeat("a", 64)
	anotherDigest = "sha256:" + strings.Repeat("b", 64)
)

// checkedAs is what cosign prints for a signature it accepted.
func checkedAs(digests ...string) string {
	var out []string
	for _, d := range digests {
		out = append(out, `{"critical":{"image":{"docker-manifest-digest":"`+d+`"}}}`)
	}
	return "echo '[" + strings.Join(out, ",") + "]'"
}

// What main did not sign is refused: a signature is asked for by the
// workflow that publishes the thing, on main and on no other branch, because
// a workflow on any branch can write to the registry and can sign too. What
// is printed is the digest that was checked. And not being able to tell is
// an answer of its own: cosign exits the same for a signature by somebody
// else and for a registry that did not answer, and only the first is one.
func TestOnlyWhatMainSignedIsAccepted(t *testing.T) {
	light(t)
	verify := func(cosign string, env ...string) (code int, said, asked, logs string) {
		t.Helper()
		log := filepath.Join(t.TempDir(), "asked")
		path := fakeTools(t, map[string]string{"cosign": `echo "$*" > "` + log + "\"\n" + cosign})
		out, errs, err := repository(t).Invoke(parsed.Run{Bare: true, Env: append([]string{"PATH=" + path, "HOME=" + t.TempDir(),
			"GITHUB_REPOSITORY=Owner/Repo", "SUBJECT=" + signedPackage + ":a-tag"}, env...)}, "bash", signature.VerifyScript)
		got, _ := os.ReadFile(log)
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return code, strings.TrimSpace(string(out)), string(got), string(errs)
	}

	code, said, asked, logs := verify(checkedAs(aDigest, aDigest))
	if code != 0 || said != aDigest {
		t.Fatalf("what main signed: exit %d, saying %q, want the digest that was checked\n%s", code, said, logs)
	}
	for _, want := range []string{
		"verify " + signedPackage + ":a-tag ",
		"--certificate-identity https://github.com/Owner/Repo/.github/workflows/fabricator.yml@refs/heads/main ",
		"--certificate-oidc-issuer https://token.actions.githubusercontent.com ",
		"--trusted-root " + deliveries.TrustFile + " ",
	} {
		if !strings.Contains(asked, want) {
			t.Errorf("cosign was not asked for %q, so something main did not sign may pass:\n%s", want, asked)
		}
	}
	if _, _, asked, _ := verify(checkedAs(aDigest), "SIGNER=other.yml"); !strings.Contains(asked, "/.github/workflows/other.yml@refs/heads/main ") {
		t.Errorf("another workflow's signature was asked for as %s", asked)
	}
	if strings.Contains(asked, "--annotations") {
		t.Errorf("nobody said what it was made from, and cosign was asked: %s", asked)
	}
	if _, _, asked, _ := verify(checkedAs(aDigest), "MADE_FROM="+madeFrom); !strings.Contains(asked, "--annotations made-from="+madeFrom+" ") {
		t.Errorf("cosign was not asked what it was made from, so an older thing main signed passes for this one: %s", asked)
	}

	for name, c := range map[string]struct {
		cosign string
		code   int
	}{
		"no signature":              {`echo "Error: no signatures found" >&2; exit 10`, 1},
		"signed on a branch":        {`echo "Error: no matching attestations: no matching CertificateIdentity found" >&2; exit 1`, 1},
		"made from something else":  {`echo "Error: no matching attestations: missing or incorrect annotation" >&2; exit 1`, 1},
		"signed by an older cosign": {`echo "Error: no matching signatures: none of the expected identities matched" >&2; exit 1`, 1},
		"nothing under that name":   {`echo "Error: image tag not found: GET https://ghcr.io/v2/a/manifests/b: MANIFEST_UNKNOWN: manifest unknown" >&2; exit 1`, 1},
		"a registry that is down":   {`echo "Error: Get https://ghcr.io/v2/: connect: connection refused" >&2; exit 1`, 2},
		"accepted without a digest": {`echo '[]'`, 2},
		"accepted as two things":    {checkedAs(aDigest, anotherDigest), 2},
	} {
		if code, said, _, logs := verify(c.cosign); code != c.code || said != "" {
			t.Errorf("%s: exit %d, saying %q, want exit %d and nothing said\n%s", name, code, said, c.code, logs)
		}
	}
}

// The job that signs is handed digests and signs each of them, as the
// workflow it runs in, and finds each accepted the way whatever uses it will
// ask. It signs nothing at all when one of them is not a package of this
// repository's by its digest: what a tag names can change between the push
// and the signature. And it needs GitHub's word for which workflow it is.
func TestWhatThisRunPublishedIsSignedByItsDigest(t *testing.T) {
	light(t)
	sign := func(published map[string]string, cosign string, env ...string) (ok bool, asked, logs string) {
		t.Helper()
		root := repository(t).CopyOf(t, "scripts/tasks/signature/sign.sh", signature.VerifyScript, deliveries.TrustFile)
		for name, body := range published {
			root.Write(t, "published/"+name, body)
		}
		log := filepath.Join(t.TempDir(), "asked")
		path := fakeTools(t, map[string]string{"cosign": `echo "$*" >> "` + log + `"
case "$1" in
  login) echo "password $(cat)" >> "` + log + `" ;;
  verify) ` + cosign + ` ;;
esac`, "oras": `echo "oras $*" >> "` + log + `"`})
		out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: append([]string{"PATH=" + path, "HOME=" + t.TempDir(), "GH_TOKEN=the-token",
			"GITHUB_REPOSITORY=Owner/Repo", "GITHUB_ACTOR=someone", "GITHUB_WORKFLOW_REF=Owner/Repo/.github/workflows/makes.yml@refs/heads/main",
			"ACTIONS_ID_TOKEN_REQUEST_URL=https://example.invalid"}, env...)}, "bash", "scripts/tasks/signature/sign.sh")
		got, _ := os.ReadFile(log)
		return err == nil, string(got), string(out) + string(errs)
	}
	two := map[string]string{"kit": signedPackage + "@" + aDigest + " " + madeFrom + " latest\n", "bundle": "ghcr.io/owner/repo-bundle-release@" + anotherDigest + " " + aCommit + "\n"}

	ok, asked, logs := sign(two, checkedAs(aDigest))
	if !ok {
		t.Fatalf("signing failed:\n%s", logs)
	}
	for _, want := range []string{
		"login ghcr.io -u someone --password-stdin\npassword the-token\n",
		"sign --yes --annotations made-from=" + madeFrom + " " + signedPackage + "@" + aDigest + "\n",
		"sign --yes --annotations made-from=" + aCommit + " ghcr.io/owner/repo-bundle-release@" + anotherDigest + "\n",
		"--annotations made-from=" + madeFrom + " --output json",
		"--certificate-identity https://github.com/Owner/Repo/.github/workflows/makes.yml@refs/heads/main ",
	} {
		if !strings.Contains(asked, want) {
			t.Errorf("cosign was not asked for %q:\n%s", want, asked)
		}
	}
	// The newest is one main signed, and only an image is one: what is asked
	// for as latest is asked for before its signature is there otherwise.
	tagged := "oras tag " + signedPackage + "@" + aDigest + " latest\n"
	if _, after, _ := strings.Cut(asked, "verify "+signedPackage+"@"+aDigest); strings.Count(asked, "oras ") != 1 || !strings.Contains(after, tagged) {
		t.Errorf("the image was to be the newest once its signature was checked, and nothing else was:\n%s", asked)
	}
	// A site's record is that site's newest the same way: a pull request's
	// plan refuses one that is not signed.
	record := map[string]string{"record": "ghcr.io/owner/repo-as-built@" + aDigest + " " + aCommit + " site0\n"}
	ok, asked, logs = sign(record, checkedAs(aDigest))
	if _, after, _ := strings.Cut(asked, "verify ghcr.io/owner/repo-as-built@"+aDigest); !ok || !strings.Contains(after, "oras tag ghcr.io/owner/repo-as-built@"+aDigest+" site0\n") {
		t.Errorf("the record was to be the site's once its signature was checked: ok=%v\n%s\n%s", ok, asked, logs)
	}
	if ok, asked, _ := sign(two, "exit 10"); ok || strings.Contains(asked, "oras ") {
		t.Errorf("a signature nothing would accept was taken for one:\n%s", asked)
	}
	if ok, asked, logs := sign(nil, "exit 10"); !ok || asked != "" || !strings.Contains(logs, "published nothing") {
		t.Errorf("a run that published nothing: ok=%v, and cosign was asked %q\n%s", ok, asked, logs)
	}
	if ok, asked, logs := sign(two, checkedAs(aDigest), "ACTIONS_ID_TOKEN_REQUEST_URL="); ok || asked != "" || !strings.Contains(logs, "id-token: write") {
		t.Errorf("with nothing to say which workflow it is: ok=%v, and cosign was asked %q\n%s", ok, asked, logs)
	}
	for name, subject := range map[string]string{
		"a tag":                       signedPackage + ":latest " + madeFrom,
		"another owner's":             "ghcr.io/somebody/repo-thing@" + aDigest + " " + madeFrom,
		"another repository's":        "ghcr.io/owner/repository@" + aDigest + " " + madeFrom,
		"another registry's":          "example.invalid/owner/repo-thing@" + aDigest + " " + madeFrom,
		"one that says no origin":     signedPackage + "@" + aDigest,
		"one with a flag for origin":  signedPackage + "@" + aDigest + " --key=x",
		"one with more after its own": signedPackage + "@" + aDigest + " " + madeFrom + " --key=x",
		"one with a tag of its own":   signedPackage + "@" + aDigest + " " + madeFrom + " v1",
		"a record with no such site":  "ghcr.io/owner/repo-as-built@" + aDigest + " " + madeFrom + " a:b",
	} {
		if ok, asked, logs := sign(map[string]string{"a": two["kit"], "b": subject + "\n"}, checkedAs(aDigest)); ok || asked != "" {
			t.Errorf("%s was handed over to be signed: ok=%v, and cosign was asked %q\n%s", name, ok, asked, logs)
		}
	}
}
