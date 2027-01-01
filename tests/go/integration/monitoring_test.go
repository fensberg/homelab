//go:build integration

package integration_test

import (
	"encoding/json"
	"fmt"
	"homelab/details/capacity"
	"homelab/details/repopath"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gruntwork-io/terratest/modules/k8s"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"homelab/tests/harness"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// The monitoring stack, asked of the cluster rather than of the manifest.
//
// WHY THIS TIER. Everything the stack is configured with arrives as Helm
// values, and a value at a path the chart does not read is accepted in
// silence - no error, no event. The manifest then says the images are pinned
// by digest and the pods are off the control plane, and neither is true of
// what is running. tests/go/repo can only read the ask; this reads what
// arrived, which is the same question TestDeployedEstateMatchesTheCode asks of
// OpenTofu.
//
// WHAT IT DELIBERATELY DOES NOT ASSERT. Whether any particular alert is
// firing, or how much memory Prometheus is using. Those are the estate's live
// state rather than something this repository declared, which makes them a
// monitor's business - and this epoch is building the monitor.
//
// covers: integration:kube-prometheus-stack

const monitoringNamespace = "monitoring"

// Every container of the stack runs an image pinned by digest.
//
// The digests are set through six different value paths, three of them in
// subcharts, and two of those spell the key differently - `sha` in one,
// `digest` in another. Rendering the chart caught two that were silently
// wrong before this ever ran; this catches the next one, on the cluster.
func TestTheMonitoringStackRunsTheImagesItWasPinnedTo(t *testing.T) {
	t.Parallel()
	opts := k8s.NewKubectlOptions("", kubeconfig(t), monitoringNamespace)

	pods, err := k8s.ListPodsE(t, opts, metav1.ListOptions{})
	require.NoError(t, err, "listing pods in the monitoring namespace")
	require.NotEmpty(t, pods,
		"no pods in %s: has Flux reconciled the kube-prometheus-stack HelmRelease?", monitoringNamespace)

	checked := 0
	for _, pod := range pods {
		containers := append(append([]corev1.Container{}, pod.Spec.Containers...), pod.Spec.InitContainers...)
		for _, c := range containers {
			checked++
			assert.Contains(t, c.Image, "@sha256:",
				"pod %s container %s runs %s, which is a tag rather than a digest.\n\n"+
					"A tag is a mutable pointer: the same name is different software later, and "+
					"git records nothing when it moves. The value that was supposed to pin this "+
					"one is in kube-prometheus-stack.yaml, and a value at a path the chart does "+
					"not read is accepted in silence.", pod.Name, c.Name, c.Image)
		}
	}
	require.NotZero(t, checked, "no containers found, so this asserted nothing")
}

// The stack keeps off the machines holding etcd quorum - except the exporter
// that has to be everywhere.
//
// This is the property the manifest's node affinity asks for, and the one that
// silently does not arrive when a chart moves the key. node-exporter is the
// deliberate exception: a node's memory headroom is what this epoch watches,
// and a control plane nobody measures is the tightest machine in the estate.
func TestOnlyTheNodeExporterOfTheStackRunsOnAControlPlane(t *testing.T) {
	t.Parallel()
	p := readPlacement(t)
	opts := k8s.NewKubectlOptions("", kubeconfig(t), monitoringNamespace)

	pods, err := k8s.ListPodsE(t, opts, metav1.ListOptions{})
	require.NoError(t, err, "listing pods in the monitoring namespace")
	require.NotEmpty(t, pods, "no pods in %s, so this asserted nothing", monitoringNamespace)

	sawExporterOnControlPlane := false
	for _, pod := range pods {
		if pod.Spec.NodeName == "" || p.role[pod.Spec.NodeName] != "control-plane" {
			continue
		}
		if isNodeExporter(pod) {
			sawExporterOnControlPlane = true
			continue
		}
		assert.Fail(t, "a monitoring pod is on a control plane",
			p.redact("%s is running on %s. Monitoring a control plane from a pod on it is how "+
				"a memory spike takes the thing that would have reported it - and this estate's "+
				"control planes are 4 GiB machines holding etcd quorum."),
			pod.Name, pod.Spec.NodeName)
	}
	assert.True(t, sawExporterOnControlPlane,
		"no node-exporter pod is running on a control plane, so the nodes this epoch most "+
			"needs to watch are reporting nothing. Its DaemonSet tolerations are in "+
			"kube-prometheus-stack.yaml.")
}

// The CloudNativePG PodMonitor is actually being scraped.
//
// cloudnative-pg.yaml sets podMonitorEnabled, which creates a PodMonitor in
// the database's own namespace. Prometheus ignores objects outside its own
// release unless the four *SelectorNilUsesHelmValues values are false - so
// this is exactly the arrangement that looks configured and collects nothing.
func TestPrometheusScrapesTheStateDatabase(t *testing.T) {
	t.Parallel()
	opts := k8s.NewKubectlOptions("", kubeconfig(t), monitoringNamespace)

	out, err := k8s.RunKubectlAndGetOutputE(t, opts,
		"get", "prometheus", "-o", "jsonpath={.items[*].spec.podMonitorNamespaceSelector}")
	require.NoError(t, err, "reading the Prometheus resource the operator built")
	assert.Equal(t, "{}", strings.TrimSpace(out),
		"Prometheus selects PodMonitors from %q rather than from every namespace.\n\n"+
			"An empty selector means all namespaces. Anything else and the state database's "+
			"PodMonitor - two namespaces away - is created, accepted and never scraped, which "+
			"looks exactly like a working monitor until somebody asks for the data.",
		strings.TrimSpace(out))
}

// The control plane is scraped, not just the workloads.
//
// Talos binds the scheduler and the controller-manager to localhost and leaves
// etcd's metrics listener off, so a cluster can look thoroughly monitored
// while nothing watches the components that schedule the work or hold its
// state. The manifests declaring the fix live in two tiers and are held
// together by tests/go/repo; this asks the only question that proves it
// arrived, which is whether Prometheus has a live target for each.
//
// A target that exists and is down is the failure this catches: the machine
// configuration was not applied, the port is closed, or the scrape is refused.
func TestPrometheusScrapesTheControlPlane(t *testing.T) {
	opts := k8s.NewKubectlOptions("", kubeconfig(t), monitoringNamespace)
	tunnel := k8s.NewTunnel(opts, k8s.ResourceTypeService, "kube-prometheus-stack-prometheus", 0, 9090)
	defer tunnel.Close()
	tunnel.ForwardPort(t)

	for _, job := range []string{capacity.Scheduler, capacity.ControllerManager, "kube-etcd"} {
		t.Run(job, func(t *testing.T) {
			up := instantQuery(t, tunnel.Endpoint(), fmt.Sprintf(`sum(up{job=%q})`, job))
			if up > 0 {
				return
			}

			// Prometheus's own record of why, not a guess. This message used to
			// offer two possible causes while the real one sat one request away,
			// which sent the investigation to somebody running commands by hand.
			failures, total := scrapeFailures(t, tunnel.Endpoint(), job)
			if total == 0 {
				t.Fatalf("Prometheus has no target at all for %s.\n\n"+
					"Nothing was discovered, so this is a missing ServiceMonitor or an empty "+
					"endpoint list rather than a scrape that fails - see kube-prometheus-stack.yaml.", job)
			}
			t.Fatalf("Prometheus has %d target(s) for %s and none is healthy. What Prometheus recorded:\n\n  %s\n\n"+
				"The control plane is the part of this cluster nothing else reports on: no leader "+
				"election, no work-queue depth, no etcd health.",
				total, job, strings.Join(failures, "\n  "))
		})
	}
}

// The host under the machines is measured (docs/epochs/04-observability.md,
// acceptance criterion 1). Its exporter is installed by the hypervisor
// playbook, which a converge does not run, so the manifests can all be right
// and the target still be down: this is the only check that sees it.
//
// And a target that is up proves a scrape, not a measurement. The site's
// capacity is derived from what the host says its memory is, so that series
// is asked for by name.
func TestPrometheusScrapesTheHost(t *testing.T) {
	opts := k8s.NewKubectlOptions("", kubeconfig(t), monitoringNamespace)
	tunnel := k8s.NewTunnel(opts, k8s.ResourceTypeService, "kube-prometheus-stack-prometheus", 0, 9090)
	defer tunnel.Close()
	tunnel.ForwardPort(t)

	const job = "hypervisor"
	if up := instantQuery(t, tunnel.Endpoint(), fmt.Sprintf(`sum(up{job=%q})`, job)); up == 0 {
		failures, total := scrapeFailures(t, tunnel.Endpoint(), job)
		if total == 0 {
			t.Fatalf("Prometheus has no target at all for the host.\n\n" +
				"The operator leaves out a scrape whose Secret it cannot read, so either the scrape's " +
				"definition never reconciled or the host-metrics Secret is not in the monitoring " +
				"namespace - which the platform writes at the site's pinned release.")
		}
		t.Fatalf("Prometheus has %d target(s) for the host and none is healthy. What Prometheus recorded:\n\n  %s\n\n"+
			"The exporter is installed by the hypervisor phase, which a converge does not run:\n\n"+
			"    contractor build-site -site <site> -phase hypervisor",
			total, strings.Join(failures, "\n  "))
	}
	if memory := instantQuery(t, tunnel.Endpoint(), fmt.Sprintf(`max(node_memory_MemTotal_bytes{job=%q})`, job)); memory == 0 {
		t.Fatal("the host's exporter is scraped and reports no total memory, so a site's capacity cannot be read from it.")
	}
}

// scrapeFailures asks Prometheus which of a job's targets are failing and why.
func scrapeFailures(t *testing.T, endpoint, job string) ([]string, int) {
	t.Helper()
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Get("http://" + endpoint + "/api/v1/targets?state=active")
	require.NoError(t, err, "asking Prometheus for its targets")
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err, "reading Prometheus's target list")

	failures, total, err := harness.ScrapeFailures(body, job)
	require.NoError(t, err)
	return failures, total
}

// probedAddresses is what a job's targets hand their exporter, by instance.
func probedAddresses(t *testing.T, endpoint, job string) map[string]string {
	t.Helper()
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Get("http://" + endpoint + "/api/v1/targets?state=active")
	require.NoError(t, err, "asking Prometheus for its targets")
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err, "reading Prometheus's target list")
	addresses, err := harness.ProbedAddresses(body, job)
	require.NoError(t, err)
	return addresses
}

// neverRan asks GitHub what the site asks it about a workflow, and says
// whether the answer is that it has never run on its schedule.
func neverRan(t *testing.T, workflow, address string) bool {
	t.Helper()
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Get(address)
	require.NoError(t, err, "asking GitHub whether %s has run on its schedule", workflow)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err, "reading GitHub's answer about %s", workflow)
	never, err := harness.NeverRan(body)
	require.NoError(t, err, "GitHub answered %s about %s", resp.Status, workflow)
	return never
}

// instantQuery runs one PromQL query and returns the single scalar it expects,
// or zero when the query matched nothing - which for `up` means no target.
func instantQuery(t *testing.T, endpoint, query string) float64 {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, "http://"+endpoint+"/api/v1/query", nil)
	require.NoError(t, err)
	q := req.URL.Query()
	q.Set("query", query)
	req.URL.RawQuery = q.Encode()

	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	require.NoError(t, err, "querying Prometheus")
	defer resp.Body.Close()

	var answer struct {
		Status string `json:"status"`
		Data   struct {
			Result []struct {
				Value []any `json:"value"`
			} `json:"result"`
		} `json:"data"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&answer), "decoding Prometheus's answer")
	require.Equal(t, "success", answer.Status, "Prometheus refused the query %q", query)
	if len(answer.Data.Result) == 0 {
		return 0
	}
	v, err := strconv.ParseFloat(fmt.Sprint(answer.Data.Result[0].Value[1]), 64)
	require.NoError(t, err, "reading the value Prometheus returned")
	return v
}

// The site's history is on a volume that outlives the machine it is
// attached to.
//
// The manifest asks for that class, and asking is not enough: a claim cannot
// change class once it exists, so a site whose Prometheus already had a
// claim on a worker's own disk keeps that claim, and its history goes on
// leaving with each worker, until the old claim is removed and a new one is
// made. Nothing in the manifest shows which of the two a site is on. The
// claim does.
func TestTheSitesHistoryIsOnAVolumeThatOutlivesAMachine(t *testing.T) {
	t.Parallel()
	opts := k8s.NewKubectlOptions("", kubeconfig(t), monitoringNamespace)

	// Every claim in the namespace, by name, and Prometheus's picked out
	// here: the operator names a claim for the Prometheus it belongs to, and
	// which labels it copies onto one has changed between its versions.
	listed, err := k8s.RunKubectlAndGetOutputE(t, opts, "get", "pvc",
		"-o", `jsonpath={range .items[*]}{.metadata.name}{"="}{.spec.storageClassName}{"\n"}{end}`)
	require.NoError(t, err, "listing the claims in the monitoring namespace")
	found := 0
	for _, line := range strings.Fields(listed) {
		name, class, _ := strings.Cut(line, "=")
		if !strings.HasPrefix(name, "prometheus-") {
			continue
		}
		found++
		assert.Equal(t, historyClass, class,
			"Prometheus keeps its history on a %s volume. The manifest asks for %s, and a claim that already existed does not move: "+
				"remove the old claim and its pod, and the next one is made on the right class. The history on the old one is lost, once",
			class, historyClass)
	}
	require.NotZero(t, found, "Prometheus has no claim, so its history is kept nowhere that survives its pod")
}

// historyClass is the class a volume has to be on to outlive a machine.
const historyClass = "outlives-a-machine"

// How full the site is has an answer, and the answer is being kept.
//
// The rules that work it out are written in a query language nothing here
// can run before they reach a cluster: a rule that names a metric the
// cluster does not have, or joins on a label that is not there, is accepted
// and records nothing, for ever. So this asks Prometheus whether each of the
// site's own rules evaluated, and whether the figures they exist to produce
// are there.
func TestTheSitesFillIsRecorded(t *testing.T) {
	opts := k8s.NewKubectlOptions("", kubeconfig(t), monitoringNamespace)
	tunnel := k8s.NewTunnel(opts, k8s.ResourceTypeService, "kube-prometheus-stack-prometheus", 0, 9090)
	defer tunnel.Close()
	tunnel.ForwardPort(t)

	resp, err := (&http.Client{Timeout: 20 * time.Second}).Get("http://" + tunnel.Endpoint() + "/api/v1/rules")
	require.NoError(t, err, "asking Prometheus for its rules")
	defer resp.Body.Close()
	var answer struct {
		Data struct {
			Groups []struct {
				Name  string `json:"name"`
				Rules []struct {
					Name      string `json:"name"`
					Health    string `json:"health"`
					LastError string `json:"lastError"`
				} `json:"rules"`
			} `json:"groups"`
		} `json:"data"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&answer), "reading Prometheus's rules")
	ours := 0
	for _, group := range answer.Data.Groups {
		if !strings.HasPrefix(group.Name, "capacity.") {
			continue
		}
		for _, rule := range group.Rules {
			ours++
			assert.Equal(t, "ok", rule.Health, "the rule %s in %s did not evaluate: %s", rule.Name, group.Name, rule.LastError)
		}
	}
	require.NotZero(t, ours, "Prometheus holds none of the site's capacity rules. Has Flux reconciled them?")

	holds := instantQuery(t, tunnel.Endpoint(), "site:workers_allocatable_memory_bytes")
	gone := instantQuery(t, tunnel.Endpoint(), "site:workers_allocatable_memory_bytes:one_gone")
	reserved := instantQuery(t, tunnel.Endpoint(), "site:must_run_reserved_memory_bytes")
	assert.Positive(t, holds, "what the workers hold was recorded as nothing, so the rule matched no worker")
	assert.Positive(t, reserved, "what must-run work reserves on the workers was recorded as nothing, so the rule matched no pod")
	assert.Less(t, gone, holds, "what the workers hold with one gone is not less than what they hold")
	assert.Positive(t, instantQuery(t, tunnel.Endpoint(), "count(namespace:idle_reserved_memory_bytes)"),
		"no namespace's idle reservation is being recorded, and that series is the pattern capacity is to be lent by")
}

// The cluster knows how the latest scheduled run of every workflow ended.
//
// A scheduled workflow that is failing is said by an alert, and the alert is
// only as good as the question behind it: an exporter that is running and
// was refused by GitHub, or allowed out to nowhere by its network policy,
// answers nothing and raises nothing. So Prometheus is asked for what the
// alert reads - one series for each workflow the scrape names - and for the
// rules themselves having evaluated.
//
// covers: integration:scheduled-workflows
func TestTheClusterKnowsHowEveryScheduledWorkflowLastEnded(t *testing.T) {
	opts := k8s.NewKubectlOptions("", kubeconfig(t), monitoringNamespace)
	tunnel := k8s.NewTunnel(opts, k8s.ResourceTypeService, "kube-prometheus-stack-prometheus", 0, 9090)
	defer tunnel.Close()
	tunnel.ForwardPort(t)

	const job = "scheduled-workflows"
	_, asked := scrapeFailures(t, tunnel.Endpoint(), job)
	require.NotZero(t, asked, "Prometheus has no target for the scheduled workflows. Has Flux reconciled the scrape?")

	// Asked about every twenty-five minutes, so looked back on for longer than
	// that: a series asked about that rarely is absent between answers.
	//
	// Prometheus spreads a job's first questions across those twenty-five
	// minutes, so for that long after the scrape first reconciles it has not yet
	// asked about some of them. That is not an answer either way, and it is
	// said as what it is and not as a workflow nobody can read.
	reached := instantQuery(t, tunnel.Endpoint(), fmt.Sprintf(`count(last_over_time(up{job=%q}[65m]))`, job))
	if int(reached) < asked {
		t.Fatalf("Prometheus has asked about %d of the %d scheduled workflows so far, so this cannot say yet whether it "+
			"knows how each last ended. It asks about each every twenty-five minutes and spreads the first round "+
			"across that long; run this again half an hour after the scrape reconciled.", int(reached), asked)
	}
	// Each workflow by name. One with no latest run is a fault, unless GitHub
	// says it has never run on its schedule: a schedule merged today has no
	// run until its first night, and that failed this for a day (2026-12-22).
	// Asked of GitHub in the site's own words, and only for a gap.
	addresses := probedAddresses(t, tunnel.Endpoint(), job)
	require.Len(t, addresses, asked, "two of the scheduled workflows are asked about under one name")
	known := 0
	for workflow, address := range addresses {
		if instantQuery(t, tunnel.Endpoint(), fmt.Sprintf(`count(last_over_time(scheduled_workflow_run_number{instance=%q}[65m]))`, workflow)) > 0 {
			known++
			continue
		}
		if instantQuery(t, tunnel.Endpoint(), fmt.Sprintf(`min(last_over_time(up{job=%q, instance=%q}[65m]))`, job, workflow)) == 0 {
			t.Errorf("GitHub refused or did not answer the site's question about %s, so a failure of it would not be said", workflow)
			continue
		}
		if neverRan(t, workflow, address) {
			t.Logf("%s has never run on its schedule, so there is no latest run for the site to know", workflow)
			continue
		}
		t.Errorf("%s has run on its schedule, GitHub answers for it, and Prometheus does not know how it last ended: "+
			"what the exporter reads from the answer has stopped matching it", workflow)
	}
	assert.NotZero(t, known, "Prometheus knows how none of the scheduled workflows last ended")

	resp, err := (&http.Client{Timeout: 20 * time.Second}).Get("http://" + tunnel.Endpoint() + "/api/v1/rules")
	require.NoError(t, err, "asking Prometheus for its rules")
	defer resp.Body.Close()
	var answer struct {
		Data struct {
			Groups []struct {
				Name  string `json:"name"`
				Rules []struct {
					Name      string `json:"name"`
					Health    string `json:"health"`
					LastError string `json:"lastError"`
				} `json:"rules"`
			} `json:"groups"`
		} `json:"data"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&answer), "reading Prometheus's rules")
	ours := 0
	for _, group := range answer.Data.Groups {
		if group.Name != job {
			continue
		}
		for _, rule := range group.Rules {
			ours++
			assert.Equal(t, "ok", rule.Health, "the rule %s did not evaluate: %s", rule.Name, rule.LastError)
		}
	}
	require.NotZero(t, ours, "Prometheus holds no rule about the scheduled workflows. Has Flux reconciled them?")
}

// The site is ringing the watchman, and the watchman is taking the rings.
//
// The route, the address and the secret each look right in their own file,
// and all three can be right while no ring arrives: the secret the cluster
// holds is not the one the watchman was given, or the address is not
// reachable from the site. From outside, a ring cannot be tried without
// being heard as the site's own. From inside it does not need trying:
// Alertmanager counts what it sent to each kind of receiver and what failed,
// and the watchman is the only webhook it has.
func TestTheSiteRingsTheWatchmanAndIsHeard(t *testing.T) {
	opts := k8s.NewKubectlOptions("", kubeconfig(t), monitoringNamespace)
	tunnel := k8s.NewTunnel(opts, k8s.ResourceTypeService, "kube-prometheus-stack-prometheus", 0, 9090)
	defer tunnel.Close()
	tunnel.ForwardPort(t)

	const window = "30m"
	sent := instantQuery(t, tunnel.Endpoint(),
		fmt.Sprintf(`sum(increase(alertmanager_notifications_total{integration="webhook"}[%s]))`, window))
	failed := instantQuery(t, tunnel.Endpoint(),
		fmt.Sprintf(`sum(increase(alertmanager_notifications_failed_total{integration="webhook"}[%s]))`, window))

	// It rings every ten minutes, so half an hour holds three; two allows
	// for where the window happens to start.
	if sent < 2 {
		t.Fatalf("Alertmanager has rung the watchman %.0f time(s) in the last %s, and it should ring every ten minutes. "+
			"If the route reached this site less than %s ago, this cannot say yet; otherwise nothing is being sent, "+
			"and the watchman will say the site has gone quiet, or never knew it was there.", sent, window, window)
	}
	if failed > 0 {
		t.Fatalf("Alertmanager rang the watchman %.0f time(s) in the last %s and %.0f were not taken. "+
			"A ring is refused when the secret this site holds is not the one the watchman was given for it, "+
			"and fails outright when the address cannot be reached from here. Alertmanager's own log says which.",
			sent, window, failed)
	}
}

// Every alert about the host has something to read.
//
// An alert over a series that is not there never fires and never errors: it
// is quiet in exactly the way a healthy host is. The rules were written from
// the names the host's exporter publishes, and a name is not a series with
// the labels a rule selects by. So each rule's own evidence is asked for,
// and the rules themselves for having evaluated.
func TestEveryAlertAboutTheHostHasSomethingToRead(t *testing.T) {
	opts := k8s.NewKubectlOptions("", kubeconfig(t), monitoringNamespace)
	tunnel := k8s.NewTunnel(opts, k8s.ResourceTypeService, "kube-prometheus-stack-prometheus", 0, 9090)
	defer tunnel.Close()
	tunnel.ForwardPort(t)

	for _, reads := range []struct{ alert, query, without string }{
		{"HostPoolWillBeFullWithinAMonth", `count(host:pool_available_bytes)`,
			"no pool's remaining room is recorded, so nothing will say a pool is filling"},
		{"HostPoolIsNotHealthy", `count(node_zfs_zpool_state{job="hypervisor", state="online"})`,
			"no pool reports whether it is online, so a pool that has lost a disk would say nothing"},
		{"HostMemoryHasErrorsItCouldNotCorrect", `count(node_edac_uncorrectable_errors_total{job="hypervisor"})`,
			"the host reports no count of memory errors"},
		{"HostPartIsAtItsCriticalTemperature", `count(node_hwmon_temp_celsius{job="hypervisor"} and on (chip, sensor) (node_hwmon_temp_crit_celsius{job="hypervisor"} > 0))`,
			"no sensor reports both a temperature and the figure its maker calls critical"},
		{"HostClockIsNotBeingCorrected", `count(node_timex_sync_status{job="hypervisor"})`,
			"the host does not report whether its clock is being corrected"},
	} {
		if n := instantQuery(t, tunnel.Endpoint(), reads.query); n == 0 {
			t.Errorf("%s has nothing to read: %s. It would be quiet whatever the host was doing.", reads.alert, reads.without)
		}
	}

	resp, err := (&http.Client{Timeout: 20 * time.Second}).Get("http://" + tunnel.Endpoint() + "/api/v1/rules")
	require.NoError(t, err, "asking Prometheus for its rules")
	defer resp.Body.Close()
	var answer struct {
		Data struct {
			Groups []struct {
				Name  string `json:"name"`
				Rules []struct {
					Name      string `json:"name"`
					Health    string `json:"health"`
					LastError string `json:"lastError"`
				} `json:"rules"`
			} `json:"groups"`
		} `json:"data"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&answer), "reading Prometheus's rules")
	ours := 0
	for _, group := range answer.Data.Groups {
		if group.Name != "host" && group.Name != "host.recorded" {
			continue
		}
		for _, rule := range group.Rules {
			ours++
			assert.Equal(t, "ok", rule.Health, "the rule %s did not evaluate: %s", rule.Name, rule.LastError)
		}
	}
	require.NotZero(t, ours, "Prometheus holds no rule about the host. Has Flux reconciled them?")
}

// Every panel of every dashboard asks Prometheus something it can answer.
//
// tests/go/repo holds a dashboard to reaching Grafana and to saying what each
// picture is for. It cannot see whether a picture has anything in it: a
// query for a series nobody collects is a valid query, and draws an empty
// panel that looks like a quiet site. So each is asked here, of the site's
// own Prometheus. One that only has an answer while something is wrong says
// so in what it asks - it ends in a comparison, or falls back to nothing -
// and is held to being a query Prometheus accepts and no more.
func TestEveryDashboardPanelHasSomethingToShow(t *testing.T) {
	opts := k8s.NewKubectlOptions("", kubeconfig(t), monitoringNamespace)
	tunnel := k8s.NewTunnel(opts, k8s.ResourceTypeService, "kube-prometheus-stack-prometheus", 0, 9090)
	defer tunnel.Close()
	tunnel.ForwardPort(t)

	root := repopath.RootOrFail(t)
	asked := 0
	// The whole repository, for what is a dashboard by what it holds: the test
	// walked one directory, and found none once they moved out of it (#1166).
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
				return fs.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".json" {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var board struct {
			Panels []struct {
				Title   string
				Targets []struct{ Expr string }
			}
		}
		if json.Unmarshal(body, &board) != nil || len(board.Panels) == 0 {
			return nil
		}
		for _, panel := range board.Panels {
			for _, target := range panel.Targets {
				asked++
				// Accepted at all: instantQuery fails the test on a query
				// Prometheus refuses.
				n := instantQuery(t, tunnel.Endpoint(), "count("+target.Expr+")")
				onlyWhenWrong := strings.Contains(target.Expr, "> 0") || strings.Contains(target.Expr, "or vector(0)")
				if n == 0 && !onlyWhenWrong {
					t.Errorf("%s: the panel %q has nothing to show for %q. A series nobody collects draws an empty picture, which reads as a quiet site.",
						filepath.Base(path), panel.Title, target.Expr)
				}
			}
		}
		return nil
	})
	require.NoError(t, err)
	require.NotZero(t, asked, "no dashboard panel was found to ask about, so this checked nothing")
}
