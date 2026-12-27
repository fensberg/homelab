package repo

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab/tests/parsed"
)

// What main kept is not asked for again (#490). tofu fetches every provider a
// configuration names whether the mirror holds it or not, so the offline
// action asks only for a lock that names one the mirror lacks: a supplier that
// does not answer stops only the change that moved a provider.
func TestAProviderMainKeptIsNotAskedForAgain(t *testing.T) {
	light(t)
	const place = "registry.example.com/owner/%/terraform-provider-%_1.2.3_linux_amd64.zip"
	lock := func(name string) string {
		return "provider \"registry.example.com/owner/" + name + "\" {\n  version     = \"1.2.3\"\n}\n"
	}
	for name, c := range map[string]struct {
		kept []string
		want string
	}{
		"nothing kept":      {nil, "one\ntwo\n"},
		"one of them moved": {[]string{"one"}, "two\n"},
		"all of them kept":  {[]string{"one", "two"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			offline, asked := filepath.Join(dir, "offline"), filepath.Join(dir, "asked")
			home := filepath.Join(dir, "home")
			root := repository(t).CopyOf(t, "scripts/retry.sh")
			root.Write(t, "scripts/deliveries.lock", "# [fetch: opentofu TOFU_VERSION=1]\nheld\n# [end]\n")
			root.Write(t, "a/.terraform.lock.hcl", lock("one"))
			root.Write(t, "b/.terraform.lock.hcl", lock("two"))
			root.Commit(t, "two locks")
			put := func(at, body string) {
				if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(at, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			put(asked, "")
			put(filepath.Join(home, ".local/share/deliveries/taken/opentofu"), sha256Hex([]byte("held\n"))+"  -\n")
			for _, provider := range c.kept {
				put(filepath.Join(offline, "providers", strings.ReplaceAll(place, "%", provider)), "")
			}
			path := fakeTools(t, map[string]string{
				"sleep":  "exit 0\n",
				"task":   "exit 0\n",
				"docker": offlineDocker,
				"tofu":   `sed -n 's/^    \([a-z]*\) = .*/\1/p' main.tf >> "` + asked + "\"\n",
			})
			out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: []string{"PATH=" + path, "HOME=" + home, "GIT_CONFIG_GLOBAL=/dev/null",
				"IMAGE=image", "OFFLINE=" + offline, "TOOLS=opentofu", "TAKES=opentofu", "RECORD_OF=", "RELEASE_OF=",
				"COMMAND=echo checked", "WORKING_DIRECTORY=.", "NAMES="}}, "bash", "-c", offlineSteps(t, ""))
			if err != nil || !strings.Contains(string(out), "checked") {
				t.Fatalf("the check did not run: %v\n%s%s", err, out, errs)
			}
			if got, _ := os.ReadFile(asked); string(got) != c.want {
				t.Errorf("the registry was asked for %q, and was to be asked for %q", got, c.want)
			}
		})
	}
}

// Nor is a schema main kept (#1351). One is taken only when it is the file the
// lock orders, by its hash, so a copy that is another is fetched, and one the
// lock has dropped is not handed to the check.
func TestASchemaMainKeptIsNotAskedForAgain(t *testing.T) {
	light(t)
	const from = "https://raw.githubusercontent.com/owner/kinds/v1/"
	for name, c := range map[string]struct {
		kept map[string]string
		want string
	}{
		"nothing kept":             {nil, from + "one.json\n" + from + "two.json\n"},
		"one of them moved":        {map[string]string{"one.json": "one.json\n", "two.json": "as it was\n"}, from + "two.json\n"},
		"one is ordered no longer": {map[string]string{"one.json": "one.json\n", "two.json": "two.json\n", "gone.json": "gone.json\n"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			offline, asked, home := filepath.Join(dir, "offline"), filepath.Join(dir, "asked"), filepath.Join(dir, "home")
			root := repository(t).CopyOf(t, "scripts/retry.sh")
			lock := "# [fetch: kubeconform KUBECONFORM_VERSION=1]\nheld\n# [end]\n# [schema: kinds KINDS_VERSION=1]\n"
			for _, file := range []string{"one.json", "two.json"} {
				lock += from + file + " --hash=sha256:" + sha256Hex([]byte(file+"\n")) + "\n"
			}
			root.Write(t, "scripts/deliveries.lock", lock+"# [end]\n")
			root.Commit(t, "two schemas")
			files := map[string]string{asked: "", filepath.Join(home, ".local/share/deliveries/taken/kubeconform"): sha256Hex([]byte("held\n")) + "  -\n"}
			for file, body := range c.kept {
				files[filepath.Join(offline, "schemas/kinds/v1", file)] = body
			}
			for at, body := range files {
				if err := errors.Join(os.MkdirAll(filepath.Dir(at), 0o755), os.WriteFile(at, []byte(body), 0o644)); err != nil {
					t.Fatal(err)
				}
			}
			path := fakeTools(t, map[string]string{
				"sleep":  "exit 0\n",
				"task":   "exit 0\n",
				"docker": offlineDocker,
				"curl": `while [ $# -gt 1 ]; do [ "$1" != -o ] || out="$2"; shift; done
echo "$1" >> "` + asked + `"
basename "$1" > "$out"
`,
			})
			out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: []string{"PATH=" + path, "HOME=" + home, "GIT_CONFIG_GLOBAL=/dev/null",
				"IMAGE=image", "OFFLINE=" + offline, "TOOLS=kubeconform", "TAKES=kubeconform", "RECORD_OF=", "RELEASE_OF=",
				`COMMAND=echo handed; cd "$DELIVERED_SCHEMAS/kinds/v1" && grep . *`, "WORKING_DIRECTORY=.", "NAMES="}}, "bash", "-c", offlineSteps(t, ""))
			if want := "handed\none.json:one.json\ntwo.json:two.json\n"; err != nil || !strings.HasSuffix(string(out), want) {
				t.Fatalf("the check was handed other schemas than the lock orders: %v\n%s%s", err, out, errs)
			}
			if got, _ := os.ReadFile(asked); string(got) != c.want {
				t.Errorf("the publisher was asked for %q, and was to be asked for %q", got, c.want)
			}
		})
	}
}
