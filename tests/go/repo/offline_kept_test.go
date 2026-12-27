package repo

import (
	"errors"
	"maps"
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

// What main's one writer keeps is held to its lock as it is about to be saved
// (#1304): every check after it reads what is there, and Go does not notice a
// module changed after it was unpacked. Each kind is held by content and by
// name, so a file no lock names is not kept either.
func TestWhatIsKeptIsWhatTheLocksName(t *testing.T) {
	light(t)
	const (
		sum      = "h1:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU="
		noted    = "go/cache/download/github.com/!some!one/thing/@v/v1.2.3.ziphash"
		provider = "providers/registry.example.com/owner/one/terraform-provider-one_1.2.3_linux_amd64.zip"
		schema   = "schemas/kinds/v1/one.json"
		verified = "all modules verified"
		local    = "homelab/details v0.0.0: missing ziphash: open hash: no such file or directory"
	)
	as := map[string]string{
		"go/cache/download/github.com/!some!one/thing/@v/v1.2.3.zip": "a module",
		noted:    sum,
		provider: "a provider",
		"providers/registry.example.com/owner/one/index.json": "{}",
		"providers/registry.example.com/owner/one/1.2.3.json": "{}",
		schema: "a schema",
	}
	for name, c := range map[string]struct {
		changed map[string]string
		verify  string
		want    string
	}{
		"as the locks name it":               {nil, verified, ""},
		"beside modules of our own":          {nil, local, ""},
		"a module changed once it was there": {nil, local + `\ngithub.com/SomeOne/thing v1.2.3: dir has been modified`, "does not vouch for the modules"},
		"a module nothing was said of":       {nil, "", "does not vouch for the modules"},
		"a module with another hash":         {map[string]string{noted: "h1:another"}, verified, "the Go modules are not what the locks name"},
		"a module no lock names": {map[string]string{
			"go/cache/download/github.com/other/@v/v1.0.0.zip":     "x",
			"go/cache/download/github.com/other/@v/v1.0.0.ziphash": sum,
		}, verified, "the Go modules are not what the locks name"},
		"a provider changed":       {map[string]string{provider: "another"}, verified, "the providers are not what the locks name"},
		"a provider no lock names": {map[string]string{"providers/registry.example.com/owner/two/two.zip": "a provider"}, verified, "the providers are not what the locks name"},
		"a schema changed":         {map[string]string{schema: "another"}, verified, "the schemas are not what the locks name"},
		"a schema no lock names":   {map[string]string{"schemas/kinds/v1/gone.json": "a schema"}, verified, "the schemas are not what the locks name"},
		"no schema at all":         {map[string]string{schema: ""}, verified, "None was found"},
	} {
		t.Run(name, func(t *testing.T) {
			offline := t.TempDir()
			files := maps.Clone(as)
			maps.Copy(files, c.changed)
			for at, body := range files {
				at = filepath.Join(offline, at)
				if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
					t.Fatal(err)
				}
				if body == "" {
					continue
				}
				if err := os.WriteFile(at, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			root := repository(t).CopyOf(t, "scripts/retry.sh")
			root.Write(t, "a/go.sum", "github.com/SomeOne/thing v1.2.3 "+sum+"\n")
			root.Write(t, "b/.terraform.lock.hcl", "provider \"registry.example.com/owner/one\" {\n  version     = \"1.2.3\"\n  hashes = [\n    \"zh:"+
				sha256Hex([]byte("a provider"))+"\",\n  ]\n}\n")
			root.Write(t, "scripts/deliveries.lock", "# [schema: kinds KINDS_VERSION=1]\nhttps://raw.githubusercontent.com/owner/kinds/v1/one.json --hash=sha256:"+
				sha256Hex([]byte("a schema"))+"\n# [end]\n")
			root.Commit(t, "three locks")
			path := fakeTools(t, map[string]string{"docker": offlineDocker, "go": "printf '%b' '" + c.verify + "'\nexit 1\n"})
			out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: []string{"PATH=" + path, "GIT_CONFIG_GLOBAL=/dev/null",
				"IMAGE=image", "OFFLINE=" + offline}}, "bash", "-c", "export GITHUB_WORKSPACE=\"$PWD\"\n"+holdStep(t))
			if c.want == "" {
				if err != nil {
					t.Fatalf("what the locks name was not kept: %v\n%s%s", err, out, errs)
				}
				return
			}
			if err == nil || !strings.Contains(string(out), "::error::nothing is kept: ") || !strings.Contains(string(out), c.want) {
				t.Errorf("it was to be refused, saying %q: %v\n%s%s", c.want, err, out, errs)
			}
		})
	}
}

// holdStep is the step that holds what is kept, and where it stands: before
// anything is saved, with nothing after it but the saving and the asking
// whether each part is there.
func holdStep(t *testing.T) string {
	t.Helper()
	var action struct {
		Runs struct {
			Steps []struct {
				ID   string            `yaml:"id"`
				If   string            `yaml:"if"`
				Run  string            `yaml:"run"`
				Uses string            `yaml:"uses"`
				With map[string]string `yaml:"with"`
			} `yaml:"steps"`
		} `yaml:"runs"`
	}
	repository(t).YAMLInto(t, workflowPath("offline/action.yml"), &action)
	held, script := false, ""
	saved, confirmed := map[string]bool{}, map[string]bool{}
	for _, s := range action.Runs.Steps {
		part := s.With["path"] + " " + s.With["key"]
		switch {
		case s.ID == "held":
			held, script = s.If == "${{ inputs.keep == 'true' }}", s.Run
		case strings.HasSuffix(s.Uses, "/cache-save"):
			if !held {
				t.Errorf("%s is saved before it is held to its lock", part)
			}
			saved[part] = true
		case held && s.With["required"] == "true":
			confirmed[part] = true
		case held && s.Run != "":
			t.Errorf("a program runs between the hold and the saving, and could change what is saved: %s", s.Run)
		}
	}
	if len(saved) == 0 || !maps.Equal(saved, confirmed) {
		t.Errorf("saved %v and confirmed %v, which are to be the same parts: a save that failed only warns", saved, confirmed)
	}
	return script
}
