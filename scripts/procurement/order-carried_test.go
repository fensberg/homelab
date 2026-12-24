package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"homelab/details/deliveries"
)

const (
	aTalos       = "v1.9.7"
	aKubectl     = "v1.9.3"
	someCharts   = "1.2.0"
	talosPins    = deliveries.TalosVersion + "=" + aTalos + "\n" + deliveries.EtcdVersion + "=3.0.0\nKUBERNETES_VERSION=1.9.1\n"
	otherPins    = deliveries.KubectlVersion + "=" + aKubectl + "\nKUSTOMIZE_VERSION=5.0.0\nTRAEFIK_CRDS_VERSION=" + someCharts + "\nGATEWAY_API_VERSION=1.0.0\n"
	aDefinition  = "kind: CustomResourceDefinition\nmetadata:\n  annotations:\n    " + gatewaySays + ": v1.5.1\n"
	aCompatible  = "var MinimumKubernetesVersion = semver.MustParse(\"1.8.0\")\nvar MaximumKubernetesVersion = semver.MustParse(\"1.10.99\")\n"
	theConstants = "\tDefaultEtcdVersion = \"v3.7.4\"\n"
	aGoMod       = "require (\n\tsigs.k8s.io/kustomize/kustomize/v5 v5.8.1\n\tsigs.k8s.io/kustomize/api v0.21.1 // indirect\n)\n"
)

// publishers is each file as its publisher has it, by its address.
func publishers() map[string]string {
	return map[string]string{
		talosSource + aTalos + "/pkg/machinery/constants/constants.go":           theConstants,
		talosSource + aTalos + "/pkg/machinery/compatibility/talos19/talos19.go": aCompatible,
		kubectlSource + "v0.9.3/go.mod":                                          aGoMod,
	}
}

func publishes(files map[string]string, asked *[]string) readFunc {
	return func(url string) (string, error) {
		*asked = append(*asked, url)
		body, ok := files[url]
		if !ok {
			return "", errors.New("no such file")
		}
		return body, nil
	}
}

func rendersTo(body string) renderFunc {
	return func(helmRelease) (string, error) { return body, nil }
}

func pinsAt(t *testing.T, versions string) string {
	t.Helper()
	root := t.TempDir()
	if err := errors.Join(os.MkdirAll(filepath.Join(root, filepath.Dir(versionsPath)), 0o755),
		os.WriteFile(filepath.Join(root, versionsPath), []byte(versions), 0o644)); err != nil {
		t.Fatal(err)
	}
	return root
}

// What follows a version is pinned with it, from what its publisher says of
// that version, and what has not moved is not asked about again.
func TestWhatAVersionCarriesIsPinnedWithIt(t *testing.T) {
	root := pinsAt(t, "# why\n"+talosPins+otherPins)
	var asked []string
	if err := orderCarried(root, publishes(publishers(), &asked), rendersTo(aDefinition+"---\n"+aDefinition)); err != nil {
		t.Fatal(err)
	}
	body, _ := os.ReadFile(filepath.Join(root, versionsPath))
	want := "# why\n" + strings.NewReplacer("ETCD_VERSION=3.0.0", "ETCD_VERSION=3.7.4", "KUSTOMIZE_VERSION=5.0.0", "KUSTOMIZE_VERSION=5.8.1",
		"GATEWAY_API_VERSION=1.0.0", "GATEWAY_API_VERSION=1.5.1").Replace(talosPins+otherPins)
	if string(body) != want {
		t.Errorf("pins\n%s\nwant\n%s", body, want)
	}
	record, err := carriedIn(root)
	if err != nil || record.Versions[deliveries.TalosVersion].At != aTalos ||
		record.Versions[deliveries.TalosVersion].Runs[deliveries.KubernetesVersion] != (deliveries.Range{Oldest: "1.8", Newest: "1.10"}) {
		t.Errorf("wrote %+v (%v)", record, err)
	}
	asked = nil
	if err := orderCarried(root, publishes(nil, &asked), rendersTo("")); err != nil || len(asked) != 0 {
		t.Errorf("nothing moved, and it asked for %v (%v)", asked, err)
	}
}

// Every follower security's guard counts as moved is one the order pins, by
// the version it names. Read off what the order wrote, so neither can gain
// one alone.
func TestWhatFollowsIsWhatTheOrderPins(t *testing.T) {
	root := pinsAt(t, talosPins+otherPins)
	var asked []string
	if err := orderCarried(root, publishes(publishers(), &asked), rendersTo(aDefinition)); err != nil {
		t.Fatal(err)
	}
	record, err := carriedIn(root)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for by, carried := range record.Versions {
		for key := range carried.Carries {
			if deliveries.Follows[key] != by {
				t.Errorf("%s is pinned with %s, and is said to follow %q", key, by, deliveries.Follows[key])
			}
			found++
		}
	}
	if found != len(deliveries.Follows) {
		t.Errorf("the order pins %d, and %d are said to follow another", found, len(deliveries.Follows))
	}
}

// A publisher that says it another way, or not at all, stops the order: a
// version written from a guess would be believed.
func TestWhatAPublisherDoesNotSayStopsTheOrder(t *testing.T) {
	constants := talosSource + aTalos + "/pkg/machinery/constants/constants.go"
	runs := talosSource + aTalos + "/pkg/machinery/compatibility/talos19/talos19.go"
	for name, c := range map[string]struct {
		file, says, versions, renders, want string
	}{
		"no etcd":                         {constants, "nothing", talosPins + otherPins, aDefinition, "in 0 places"},
		"two etcds":                       {constants, theConstants + theConstants, talosPins + otherPins, aDefinition, "in 2 places"},
		"no oldest Kubernetes":            {runs, strings.Split(aCompatible, "\n")[1], talosPins + otherPins, aDefinition, "MinimumKubernetesVersion"},
		"no newest Kubernetes":            {runs, strings.Split(aCompatible, "\n")[0], talosPins + otherPins, aDefinition, "MaximumKubernetesVersion"},
		"no kustomize":                    {kubectlSource + "v0.9.3/go.mod", "", talosPins + otherPins, aDefinition, "kustomize"},
		"a Talos that is no version":      {"", "", strings.Replace(talosPins, aTalos, "latest", 1) + otherPins, aDefinition, `"latest" is not a version`},
		"a kubectl of another major":      {"", "", talosPins + strings.Replace(otherPins, aKubectl, "v2.0.0", 1), aDefinition, "is not a version of kubectl"},
		"definitions that say nothing":    {"", "", talosPins + otherPins, "kind: Other\n", "of 0 versions"},
		"definitions of two versions":     {"", "", talosPins + otherPins, aDefinition + "---\n" + strings.Replace(aDefinition, "1.5.1", "1.6.0", 1), "of 2 versions"},
		"a follower that is pinned by no": {"", "", strings.Replace(talosPins, "ETCD_VERSION=3.0.0\n", "", 1) + otherPins, aDefinition, "does not pin ETCD_VERSION"},
	} {
		t.Run(name, func(t *testing.T) {
			files := publishers()
			if c.file != "" {
				files[c.file] = c.says
			}
			root := pinsAt(t, c.versions)
			var asked []string
			err := orderCarried(root, publishes(files, &asked), rendersTo(c.renders))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("want a refusal saying %q, got %v", c.want, err)
			}
			if body, _ := os.ReadFile(filepath.Join(root, versionsPath)); string(body) != c.versions {
				t.Errorf("it stopped, and wrote\n%s", body)
			}
		})
	}
	refuses := func(helmRelease) (string, error) { return "", errors.New("no such chart") }
	if _, err := definitionsCarry(someCharts, refuses); err == nil {
		t.Error("a chart that did not render was read")
	}
	for _, body := range []string{"{", `{"versions": null}`} {
		root := pinsAt(t, talosPins)
		if err := os.WriteFile(filepath.Join(root, deliveries.CarriedPath), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := orderCarried(root, publishes(nil, new([]string)), rendersTo("")); err == nil {
			t.Errorf("%s was read as what each version carries", body)
		}
	}
}

// Renovate is held to what our Talos runs by a pattern it reads, tried here on
// versions either side of each end. 1.10 is newer than 1.9 and sorts before it.
func TestRenovateProposesOnlyWhatOurTalosRuns(t *testing.T) {
	const name = "somebody/kubernetes"
	record := func(oldest, newest string) deliveries.CarriedFile {
		return deliveries.CarriedFile{Versions: map[string]deliveries.Carried{deliveries.TalosVersion: {At: aTalos,
			Runs: map[string]deliveries.Range{deliveries.KubernetesVersion: {Oldest: oldest, Newest: newest}}}}}
	}
	known := map[string]string{deliveries.KubernetesVersion: name}
	rules, err := withinWhatRuns(record("1.8", "1.10"), known)
	if err != nil || len(rules) != 1 || rules[0].MatchDepNames[0] != name {
		t.Fatalf("rules are %+v (%v)", rules, err)
	}
	pattern := regexp.MustCompile(strings.Trim(rules[0].AllowedVersions, "/"))
	for version, allowed := range map[string]bool{"1.7.9": false, "1.8.0": true, "v1.9.4": true, "1.10.1": true, "1.11.0": false, "1.100.0": false, "2.9.0": false} {
		if pattern.MatchString(version) != allowed {
			t.Errorf("%s allows %s: %v, want %v", rules[0].AllowedVersions, version, !allowed, allowed)
		}
	}
	// It says nothing of what kind of update, or of a group: those are the
	// settings' to say.
	if body, _ := json.Marshal(rules); strings.Contains(string(body), "UpdateTypes") || strings.Contains(string(body), "force") {
		t.Errorf("the rule says more than it means: %s", body)
	}
	for _, c := range []struct {
		record deliveries.CarriedFile
		known  map[string]string
	}{
		{record("1.8", "2.1"), known}, {record("1.8", "1"), known}, {record("1.8", "1.x"), known}, {record("1.10", "1.8"), known}, {record("1.8", "1.10"), nil},
	} {
		if rules, err := withinWhatRuns(c.record, c.known); err == nil {
			t.Errorf("%+v was read as a range: %+v", c.record, rules)
		}
	}
}

// The same rules reach Renovate from the repository as it is.
func TestTheBoundReachesRenovate(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	trials, jobs := filepath.Join(dir, "trials"), filepath.Join(dir, "jobs")
	if err := errors.Join(os.WriteFile(trials, []byte("[]"), 0o644), os.WriteFile(jobs, []byte("{}"), 0o644)); err != nil {
		t.Fatal(err)
	}
	rules, err := setAside(trials, jobs, nil, nil)
	if err != nil || !strings.Contains(rules, `"allowedVersions"`) || !strings.Contains(rules, "kubernetes/kubernetes") {
		t.Errorf("rules are %s (%v), want Kubernetes held to what our Talos runs", rules, err)
	}
}

// A publisher's page for a file it does not have is not the file: read as one,
// it would be searched for a version.
func TestAPublishedFileIsReadAndAnErrorPageIsNot(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/constants.go" {
			http.Error(w, theConstants, http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(theConstants))
	}))
	defer srv.Close()

	if got, err := readText(srv.URL + "/constants.go"); err != nil || got != theConstants {
		t.Errorf("read %q, %v; want the file as it is published", got, err)
	}
	if got, err := readText(srv.URL + "/moved.go"); err == nil {
		t.Errorf("a file that is not there read as %q, want an error", got)
	}
}
