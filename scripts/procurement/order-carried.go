// What a version carries with it: the versions its publisher built it with,
// and which versions of something else it runs.
//
// Talos names the etcd it runs and the oldest and newest Kubernetes it can.
// kubectl has kustomize inside it. The chart the Gateway API's definitions are
// rendered from is of one Gateway API. Each says so in its own source, so the
// order reads it there when the version moves, and nobody copies it by hand.
//
// policy/conftest/rules/carried_versions refuses a pin that differs from what
// is written here, and a Kubernetes our Talos does not run.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"homelab/details/deliveries"
	"homelab/details/drafter"
	"homelab/details/envfile"
)

const (
	talosSource   = "https://raw.githubusercontent.com/siderolabs/talos/"
	kubectlSource = "https://raw.githubusercontent.com/kubernetes/kubectl/"
	gatewayCharts = "https://traefik.github.io/charts"
	gatewaySays   = "gateway.networking.k8s.io/bundle-version"
)

// readFunc is the text of the file at an address.
type readFunc func(url string) (string, error)

// orderCarried writes what each version that has moved carries, and pins what
// follows it in versions.env. It comes before the lock, which is made from
// those pins.
func orderCarried(root string, read readFunc, render renderFunc) error {
	record, err := carriedIn(root)
	if err != nil {
		return err
	}
	file := filepath.Join(root, versionsPath)
	body, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	pins, written := envfile.Parse(string(body)), string(body)
	carries := map[string]func(string) (deliveries.Carried, error){
		deliveries.TalosVersion:       func(v string) (deliveries.Carried, error) { return talosCarries(v, read) },
		deliveries.KubectlVersion:     func(v string) (deliveries.Carried, error) { return kubectlCarries(v, read) },
		deliveries.GatewayDefinitions: func(v string) (deliveries.Carried, error) { return definitionsCarry(v, render) },
	}
	for key, of := range carries {
		if record.Versions[key].At == pins[key] {
			continue
		}
		carried, err := of(pins[key])
		if err != nil {
			return fmt.Errorf("what %s=%s carries: %w", key, pins[key], err)
		}
		carried.At = pins[key]
		record.Versions[key] = carried
		for follower, version := range carried.Carries {
			line := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(follower) + `=.*$`)
			if !line.MatchString(written) {
				return fmt.Errorf("%s does not pin %s, which %s carries", versionsPath, follower, key)
			}
			written = line.ReplaceAllLiteralString(written, follower+"="+version)
		}
		fmt.Printf("%s: %s=%s carries %v\n", deliveries.CarriedPath, key, pins[key], carried.Carries)
	}
	record.Comment = "GENERATED - do not edit. What each version carries, as its publisher says. Written by task order-deliveries"
	said, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	return errors.Join(os.WriteFile(file, []byte(written), 0o644),
		os.WriteFile(filepath.Join(root, deliveries.CarriedPath), append(said, '\n'), 0o644))
}

// carriedIn is what was written of each version last, and nothing where
// nothing has been.
func carriedIn(root string) (deliveries.CarriedFile, error) {
	record := deliveries.CarriedFile{Versions: map[string]deliveries.Carried{}}
	body, err := os.ReadFile(filepath.Join(root, deliveries.CarriedPath))
	if errors.Is(err, fs.ErrNotExist) {
		return record, nil
	}
	if err != nil {
		return record, err
	}
	if err := json.Unmarshal(body, &record); err != nil {
		return record, fmt.Errorf("%s: %w", deliveries.CarriedPath, err)
	}
	if record.Versions == nil {
		return record, fmt.Errorf("%s says nothing of any version", deliveries.CarriedPath)
	}
	return record, nil
}

var minorOf = regexp.MustCompile(`^v?(\d+)\.(\d+)\.\d+$`)

// talosCarries is the etcd a Talos runs, and the Kubernetes it can.
func talosCarries(version string, read readFunc) (deliveries.Carried, error) {
	var none deliveries.Carried
	m := minorOf.FindStringSubmatch(version)
	if m == nil {
		return none, fmt.Errorf("%q is not a version", version)
	}
	of := talosSource + version + "/pkg/machinery/"
	etcd, err := saidIn(read, of+"constants/constants.go", `DefaultEtcdVersion = "v([0-9.]+)"`)
	if err != nil {
		return none, err
	}
	series := "talos" + m[1] + m[2]
	runs := of + "compatibility/" + series + "/" + series + ".go"
	oldest, err := saidIn(read, runs, `MinimumKubernetesVersion = semver\.MustParse\("(\d+\.\d+)\.\d+"\)`)
	if err != nil {
		return none, err
	}
	newest, err := saidIn(read, runs, `MaximumKubernetesVersion = semver\.MustParse\("(\d+\.\d+)\.\d+"\)`)
	if err != nil {
		return none, err
	}
	return deliveries.Carried{
		Carries: map[string]string{deliveries.EtcdVersion: etcd},
		Runs:    map[string]deliveries.Range{deliveries.KubernetesVersion: {Oldest: oldest, Newest: newest}},
	}, nil
}

// kubectlCarries is the kustomize inside a kubectl. Its source is published
// as v0.X.Y for the kubectl that is v1.X.Y.
func kubectlCarries(version string, read readFunc) (deliveries.Carried, error) {
	rest, ok := strings.CutPrefix(version, "v1.")
	if !ok {
		return deliveries.Carried{}, fmt.Errorf("%q is not a version of kubectl as v1.X.Y", version)
	}
	kustomize, err := saidIn(read, kubectlSource+"v0."+rest+"/go.mod", `(?m)^\s*sigs\.k8s\.io/kustomize/kustomize/v\d+ v([0-9.]+)$`)
	return deliveries.Carried{Carries: map[string]string{deliveries.KustomizeVersion: kustomize}}, err
}

// definitionsCarry is the Gateway API a version of the chart defines, which
// every definition in it says.
func definitionsCarry(version string, render renderFunc) (deliveries.Carried, error) {
	var none deliveries.Carried
	out, err := render(helmRelease{Name: "gateway-api", Namespace: "kube-system", Chart: "traefik-crds", Version: version,
		Repository: gatewayCharts, Values: map[string]any{"traefik": false, "gatewayAPI": true}})
	if err != nil {
		return none, err
	}
	docs, err := drafter.Documents([]byte(out))
	if err != nil {
		return none, err
	}
	var said []string
	for _, doc := range docs {
		metadata, _ := doc["metadata"].(map[string]any)
		annotations, _ := metadata["annotations"].(map[string]any)
		if v, ok := annotations[gatewaySays].(string); ok && !slices.Contains(said, v) {
			said = append(said, v)
		}
	}
	if len(said) != 1 {
		return none, fmt.Errorf("its definitions say they are of %d versions of the Gateway API, and not of one: %v", len(said), said)
	}
	return deliveries.Carried{Carries: map[string]string{deliveries.GatewayVersion: strings.TrimPrefix(said[0], "v")}}, nil
}

// saidIn is what a publisher's file says, by the one place it says it.
func saidIn(read readFunc, url, where string) (string, error) {
	body, err := read(url)
	if err != nil {
		return "", fmt.Errorf("%s: %w", url, err)
	}
	found := regexp.MustCompile(where).FindAllStringSubmatch(body, -1)
	if len(found) != 1 {
		return "", fmt.Errorf("%s says %s in %d places, and not in one, so it is written another way now", url, where, len(found))
	}
	return found[0][1], nil
}

// readText is the text of a file on the web.
func readText(url string) (string, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("the server answered %s", resp.Status)
	}
	body, err := io.ReadAll(resp.Body)
	return string(body), err
}

// withinWhatRuns is a rule for each version another one limits: Renovate
// proposes none outside what the one we have runs. A minor is named and not
// compared, because that is how Renovate takes a pattern.
func withinWhatRuns(record deliveries.CarriedFile, known map[string]string) ([]packageRule, error) {
	rules := []packageRule{}
	for by, carried := range record.Versions {
		for key, runs := range carried.Runs {
			oldest, newest := strings.Split(runs.Oldest, "."), strings.Split(runs.Newest, ".")
			if known[key] == "" || len(oldest) != 2 || len(newest) != 2 || oldest[0] != newest[0] {
				return nil, fmt.Errorf("%s: %s runs %s from %q to %q, which is no range of one major version of something %s pins",
					deliveries.CarriedPath, by, key, runs.Oldest, runs.Newest, versionsPath)
			}
			from, err := strconv.Atoi(oldest[1])
			to, err2 := strconv.Atoi(newest[1])
			if err := errors.Join(err, err2); err != nil || from > to {
				return nil, fmt.Errorf("%s: %s runs %s from %q to %q, which is no range", deliveries.CarriedPath, by, key, runs.Oldest, runs.Newest)
			}
			var minors []string
			for minor := from; minor <= to; minor++ {
				minors = append(minors, strconv.Itoa(minor))
			}
			rules = append(rules, packageRule{
				Description:     fmt.Sprintf("What %s %s runs, from %s", by, carried.At, deliveries.CarriedPath),
				RuleFiles:       deliveries.RuleFiles{MatchFileNames: []string{versionsPath}},
				MatchDepNames:   []string{known[key]},
				AllowedVersions: "/^v?" + oldest[0] + `\.(?:` + strings.Join(minors, "|") + `)\./`,
			})
		}
	}
	return rules, nil
}
