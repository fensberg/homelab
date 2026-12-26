package repo

import (
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"homelab/contractor/config"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"homelab/details/applications"
	"homelab/details/asbuilt"
	"homelab/details/capacity"
	"homelab/details/flux"
	"homelab/tests/parsed"
)

// The machine roll, run for real against a cluster that holds no machines.
//
// WHY. The roll takes a site's machines down one at a time, at night, with
// nobody watching. Every refusal it makes before touching anything is the
// whole of what keeps a bad night from becoming an outage, and none of them
// would be missed by a run that went well: a roll that skipped the etcd check
// rolls a healthy site exactly as before. So each refusal is run against a
// site that should trip it, and the roll is held to touching nothing.
//
// HOW, without an estate. The cluster is Kubernetes' own store and API server
// under kwokctl, the same as the engineer's trial, with no kubelet and no
// controllers: a node is Ready, and on a version, because the test says so.
// talosctl is a stand-in that records what it was asked and, asked to
// upgrade, moves the node's reported version as a machine would. The clock is
// a stand-in for `date`, and GitHub, Prometheus and Alertmanager are one
// local server that answers as each case says. Everything else - the play,
// kubernetes.core's drain, the eviction API, the events - is real.
//
// The play is copied into a scratch tree beside an application of the test's
// own, so what it reads of applications is this test's and not the estate's.
//
// covers: ansible:management/roll/talos-upgrade.yml

// rollMachine is one node as the case sets it up.
type rollMachine struct {
	name, address, version string
	ready, controlPlane    bool
	untrusted              bool
}

// rollCase is a site, and how the outside world answers about it.
type rollCase struct {
	machines     []rollMachine
	want         map[string]string // the machine-image ConfigMap
	runner       string            // the node the job runs on
	hour         string
	etcd         string // what `talosctl etcd members` prints
	instances    int    // the database's, all of them ready
	alerts       string // Prometheus's result array
	backup       bool   // a workload declares a backup and has a pod
	noApps       bool   // nowhere the applications are kept is there to read
	noneGiven    bool   // the applications are kept, and there are none
	zone         string // the site's timezone in the config template
	upgradeFails bool
	tierFails    bool     // the integration tier does not pass
	replace      []string // the workers a converge says to replace, by key
	attached     string   // a node a volume stays attached to
	guarded      string   // a node with a pod whose disruption budget refuses its eviction at first
	drainTimeout string   // how long a drain waits on a budget; empty is the play's own
	keeps        int      // how many workers, from 200, the site's config keeps
	retireOnly   bool     // run as it is before a converge
	noPools      bool     // the site's config says nothing of its workers
	sigstoreDown bool     // Sigstore does not answer
}

func baseRollCase() rollCase {
	return rollCase{
		machines: []rollMachine{
			{"cp-100", "10.0.0.100", "v1.13.9", true, true, false},
			{"wk-200", "10.0.0.200", "v1.13.9", true, false, false},
			{"wk-201", "10.0.0.201", "v1.13.9", true, false, false},
			{"wk-202", "10.0.0.202", "v1.13.11", true, false, false},
			// The converge rebuilds a zone's machine, so the roll leaves it be.
			{"dmz-100", "10.0.10.100", "v1.13.9", true, false, true},
		},
		want: map[string]string{
			asbuilt.TalosVersionKey: "v1.13.11",
			"talos_upgrades_from":   "v1.13",
			"kubernetes_version":    "1.36.3",
			"installer_image":       "factory.example/installer/abc:v1.13.11",
		},
		runner: "wk-202",
		keeps:  3,
		hour:   "03",
		// Not the estate's own, so a zone written into the play would show.
		zone: "Pacific/Auckland",
		etcd: "NODE         ID                 HOSTNAME   PEER URLS                 CLIENT URLS               LEARNER\n" +
			"10.0.0.100   0123456789abcdef   cp-100     https://10.0.0.100:2380   https://10.0.0.100:2379   false\n",
		instances: 2,
		alerts:    `[]`,
	}
}

// rollWorld is what the outside answered and was asked.
type rollWorld struct {
	mu         sync.Mutex
	c          rollCase
	dispatched int
	silenced   int
	unsilenced int
	// askedSigstore is how often the play asked whether Sigstore answers.
	askedSigstore int
}

func (w *rollWorld) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	w.mu.Lock()
	defer w.mu.Unlock()
	_, _ = io.Copy(io.Discard, r.Body)
	// As the real ones answer: a client that reads a body only when it is
	// said to be JSON must be told so.
	rw.Header().Set("Content-Type", "application/json")
	// GitHub's paths are read by their last parts: the workflow's runs and
	// dispatches, and a run.
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	last, before := parts[len(parts)-1], ""
	if len(parts) > 1 {
		before = parts[len(parts)-2]
	}
	switch {
	case r.URL.Path == "/api/v1/query":
		fmt.Fprintf(rw, `{"status": "success", "data": {"resultType": "vector", "result": %s}}`, w.c.alerts)
	// Alertmanager takes a silence only as JSON that says it is JSON, and
	// refuses anything else as kubectl's raw requests are refused, which
	// say no content type (2026-12-03).
	case r.URL.Path == "/api/v2/silences" && r.Method == http.MethodPost && r.Header.Get("Content-Type") != "application/json":
		rw.WriteHeader(http.StatusUnsupportedMediaType)
	case r.URL.Path == "/api/v2/silences" && r.Method == http.MethodPost:
		w.silenced++
		fmt.Fprintf(rw, `{"silenceID": "s-%d"}`, w.silenced)
	case before == "silence" && r.Method == http.MethodDelete:
		w.unsilenced++
	case last == "timestamp.json":
		w.askedSigstore++
		if w.c.sigstoreDown {
			rw.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		fmt.Fprint(rw, `{"signed": {"_type": "timestamp"}}`)
	case last == "dispatches":
		w.dispatched++
		rw.WriteHeader(http.StatusNoContent)
	case last == "runs":
		fmt.Fprint(rw, `{"workflow_runs": [{"id": 9}]}`)
	case before == "runs":
		conclusion := "success"
		if w.c.tierFails {
			conclusion = "failure"
		}
		fmt.Fprintf(rw, `{"status": "completed", "conclusion": "%s", "html_url": "https://example.invalid/run/9"}`, conclusion)
	default:
		http.NotFound(rw, r)
	}
}

// rollSite is one cluster, reset between cases.
type rollSite struct {
	dir, kubeconfig string
	env             []string
}

// rollKinds are the kinds the roll reads that a bare API server does not
// have: Flux's layers and the database's operator. Each is defined to hold
// anything; its plural is its kind's, as Kubernetes makes them.
var rollKinds = []struct{ group, version, kind string }{
	{"kustomize.toolkit.fluxcd.io", "v1", flux.Kustomization},
	{"helm.toolkit.fluxcd.io", "v2", "HelmRelease"},
	{"postgresql.cnpg.io", "v1", "Cluster"},
}

func resourceOf(group, kind string) string { return strings.ToLower(kind) + "s." + group }

// rollSlots is how many of the roll's tests run at once, each with a
// cluster of its own. Side by side, because each spends most of its time in
// Ansible starting one task after another; no more than this, because each
// holds a store and an API server, and a runner has a few cores.
var rollSlots = make(chan struct{}, 3)

// rollIsHeavy is why each of the roll's tests waits for the pull request.
const rollIsHeavy = "starts a cluster and runs ansible-playbook against it"

func startRollSite(t *testing.T) *rollSite {
	t.Helper()
	t.Parallel()
	rollSlots <- struct{}{}
	t.Cleanup(func() { <-rollSlots })
	for _, program := range []string{capacity.TrialStarter, capacity.TrialStore, capacity.APIServer, rollAsker, "ansible-playbook"} {
		if _, err := exec.LookPath(program); err != nil {
			t.Fatalf("%s is not on PATH; take delivery of it with scripts/take-delivery.sh", program)
		}
	}
	trial, err := capacity.StartTrial(capacity.APIServer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(trial.Stop)
	s := &rollSite{dir: trial.Dir, kubeconfig: trial.Kubeconfig, env: trial.Env}
	wait := []string{"wait", "--for=condition=Established", "--timeout=60s"}
	for _, k := range rollKinds {
		s.apply(t, fmt.Sprintf(`{"apiVersion": "apiextensions.k8s.io/v1", "kind": "CustomResourceDefinition",
			"metadata": {"name": "%s"},
			"spec": {"group": "%s", "scope": "Namespaced",
				"names": {"plural": "%ss", "singular": "%s", "kind": "%s"},
				"versions": [{"name": "%s", "served": true, "storage": true,
					"schema": {"openAPIV3Schema": {"type": "object", "x-kubernetes-preserve-unknown-fields": true}}}]}}`,
			resourceOf(k.group, k.kind), k.group, strings.ToLower(k.kind), strings.ToLower(k.kind), k.kind, k.version))
		wait = append(wait, "crd/"+resourceOf(k.group, k.kind))
	}
	s.kubectl(t, wait...)
	return s
}

// rollAsker is what the test asks the cluster with.
const rollAsker = "kubectl"

func (s *rollSite) kubectl(t *testing.T, args ...string) string {
	t.Helper()
	out, err := s.try(args...)
	if err != nil {
		t.Fatalf("kubectl %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

// try asks the cluster and gives the error rather than failing the test: for
// asking whether something is there.
func (s *rollSite) try(args ...string) (string, error) {
	cmd := exec.Command(rollAsker, args...)
	cmd.Env = append(os.Environ(), s.env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (s *rollSite) apply(t *testing.T, object string) {
	t.Helper()
	f := filepath.Join(s.dir, "object.json")
	if err := os.WriteFile(f, []byte(object), 0o644); err != nil {
		t.Fatal(err)
	}
	s.kubectl(t, "create", "-f", f)
}

// prepare empties the cluster and builds the case's site in it.
func (s *rollSite) prepare(t *testing.T, c rollCase) {
	t.Helper()
	s.kubectl(t, "delete", "nodes", "--all", "--wait=false")
	s.kubectl(t, "delete", "configmap", "machine-image", "-n", "kube-system", "--ignore-not-found")
	s.kubectl(t, "delete", resourceOf(rollKinds[2].group, rollKinds[2].kind), "--all", "-A")
	s.kubectl(t, "delete", "pods", "--all", "-A", "--force", "--grace-period=0")
	s.kubectl(t, "delete", "events", "--all", "-n", "default")
	s.kubectl(t, "delete", "volumeattachments", "--all")
	s.kubectl(t, "delete", "poddisruptionbudgets", "--all", "-A")

	for _, m := range c.machines {
		labels := map[string]string{capacity.HostnameLabel: m.name}
		if m.controlPlane {
			labels[capacity.ControlPlaneLabel] = ""
		}
		if m.untrusted {
			labels[capacity.UntrustedZone] = "dmz"
		}
		l, err := json.Marshal(labels)
		if err != nil {
			t.Fatal(err)
		}
		s.apply(t, fmt.Sprintf(`{"apiVersion": "v1", "kind": "Node", "metadata": {"name": "%s", "labels": %s}}`, m.name, l))
		ready := "True"
		if !m.ready {
			ready = "False"
		}
		s.kubectl(t, "patch", "node", m.name, "--subresource=status", "--type=merge", "-p",
			fmt.Sprintf(`{"status": {"addresses": [{"type": "InternalIP", "address": "%s"}],
				"conditions": [{"type": "Ready", "status": "%s", "reason": "Given", "message": "given",
					"lastHeartbeatTime": "2026-01-01T00:00:00Z", "lastTransitionTime": "2026-01-01T00:00:00Z"}],
				"nodeInfo": {"osImage": "Talos (%s)", "machineID": "m", "systemUUID": "u", "bootID": "b",
					"kernelVersion": "6", "containerRuntimeVersion": "containerd://2", "kubeletVersion": "v1.36.3",
					"kubeProxyVersion": "", "operatingSystem": "linux", "architecture": "amd64"}}}`, m.address, ready, m.version))
	}
	if c.attached != "" {
		s.apply(t, fmt.Sprintf(`{"apiVersion": "storage.k8s.io/v1", "kind": "VolumeAttachment", "metadata": {"name": "held"},
			"spec": {"attacher": "csi.example.invalid", "nodeName": "%s", "source": {"persistentVolumeName": "held"}}}`, c.attached))
	}
	if c.guarded != "" {
		// The account a pod runs as when it names none, which a controller
		// would have made.
		_, _ = s.try("create", "serviceaccount", "default", "-n", "default")
		s.apply(t, fmt.Sprintf(`{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "guarded", "namespace": "default", "labels": {"app": "guarded"},
			"ownerReferences": [{"apiVersion": "apps/v1", "kind": "ReplicaSet", "name": "guarded", "uid": "00000000-0000-0000-0000-000000000001", "controller": true}]},
			"spec": {"nodeName": "%s", "containers": [{"name": "c", "image": "example.invalid/c"}]}}`, c.guarded))
		// Running and ready, as the database's instance was: a budget lets a
		// pod that is not ready be evicted whatever it allows.
		s.kubectl(t, "patch", "pod", "guarded", "-n", "default", "--subresource=status", "--type=merge", "-p",
			`{"status": {"phase": "Running", "conditions": [{"type": "Ready", "status": "True"}]}}`)
		s.apply(t, `{"apiVersion": "policy/v1", "kind": "PodDisruptionBudget", "metadata": {"name": "guarded", "namespace": "default"},
			"spec": {"minAvailable": 1, "selector": {"matchLabels": {"app": "guarded"}}}}`)
		s.kubectl(t, "patch", "pdb", "guarded", "-n", "default", "--subresource=status", "--type=merge", "-p",
			`{"status": {"observedGeneration": 1, "disruptionsAllowed": 0, "currentHealthy": 1, "desiredHealthy": 1, "expectedPods": 1}}`)
	}
	data, err := json.Marshal(c.want)
	if err != nil {
		t.Fatal(err)
	}
	s.apply(t, fmt.Sprintf(`{"apiVersion": "v1", "kind": "ConfigMap", "metadata": {"name": "machine-image", "namespace": "kube-system"}, "data": %s}`, data))
	s.apply(t, fmt.Sprintf(`{"apiVersion": "postgresql.cnpg.io/v1", "kind": "Cluster", "metadata": {"name": "state", "namespace": "default"},
		"spec": {"instances": %d}, "status": {"readyInstances": %d}}`, c.instances, c.instances))
	if c.backup {
		// Made once and kept: a bare API server has no controller to finish
		// deleting a namespace, so one deleted between cases never goes.
		if strings.TrimSpace(s.kubectl(t, "get", "namespace", "given", "--ignore-not-found", "-o", "name")) == "" {
			s.apply(t, `{"apiVersion": "v1", "kind": "Namespace", "metadata": {"name": "given"}}`)
			// Nor one to give it the account every pod is admitted under.
			s.apply(t, `{"apiVersion": "v1", "kind": "ServiceAccount", "metadata": {"name": "default", "namespace": "given"}}`)
		}
		s.apply(t, `{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "given-0", "namespace": "given", "labels": {"app": "given"}},
			"spec": {"nodeName": "wk-202", "containers": [{"name": "saver", "image": "example.invalid/saver"}]}}`)
		s.kubectl(t, "patch", "pod", "given-0", "-n", "given", "--subresource=status", "--type=merge", "-p",
			`{"status": {"phase": "Running"}}`)
	}
}

// rollResult is what one run of the play did.
type rollResult struct {
	out, output string
	err         error
	talos       []string
	world       *rollWorld
	// contractor is each converge the roll ran, and whether the node it
	// replaced was still there when it ran.
	contractor []string
}

// upgraded is each address the roll upgraded, in order.
func (r rollResult) upgraded() []string {
	var out []string
	for _, c := range r.talos {
		if strings.Contains(c, " upgrade ") {
			out = append(out, strings.Fields(c)[3])
		}
	}
	return out
}

func (s *rollSite) roll(t *testing.T, c rollCase) rollResult {
	t.Helper()
	s.prepare(t, c)
	world := &rollWorld{c: c}
	// GitHub, over TLS as the real one is, with a certificate the play is
	// told to trust.
	github := httptest.NewTLSServer(world)
	defer github.Close()
	ca := filepath.Join(t.TempDir(), "github-ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: github.Certificate().Raw}), 0o644); err != nil {
		t.Fatal(err)
	}
	// Prometheus and Alertmanager, which the play reaches through the
	// cluster's API server. A bare API server has no network to proxy into,
	// so kubectl is stood in for those requests alone: one naming either
	// service's proxy is answered here, and anything else is the real one's.
	monitoring := httptest.NewServer(world)
	defer monitoring.Close()
	realKubectl, err := exec.LookPath(rollAsker)
	if err != nil {
		t.Fatal(err)
	}

	tree, play := copyRollPlay(t)
	declaration := `{}`
	if c.backup {
		declaration = `{"before_teardown": {"what": "the data", "selector": "app=given", "container": "saver", "command": ["save", "now"]}}`
	}
	switch {
	case c.noApps:
	case c.noneGiven:
		tree.Write(t, path.Join(applications.Dir, "README.md"), "none yet\n")
	default:
		tree.Write(t, path.Join(applications.Dir, "given", applications.Declaration), declaration)
	}

	// The site's entry in the config template, which is where the play
	// reads the clock the site keeps.
	site := map[string]any{"timezone": c.zone}
	if c.zone == "" {
		site = map[string]any{}
	}
	if !c.noPools {
		site["worker_pools"] = map[string]any{"workers": map[string]any{"hypervisor": "node0", "first": 200, "count": c.keeps, "num_cores": 6, "memory_mib": 8192}}
	}
	template, err := json.Marshal(map[string]any{"sites": map[string]any{"north": site}})
	if err != nil {
		t.Fatal(err)
	}
	tree.Write(t, config.TemplateRel, string(template))

	scratch := t.TempDir()
	bin := filepath.Join(scratch, "bin")
	work := filepath.Join(scratch, "work")
	for _, d := range []string{bin, work} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	calls := filepath.Join(scratch, "talos-calls")
	etcd := filepath.Join(scratch, "etcd-members")
	if err := os.WriteFile(etcd, []byte(c.etcd), 0o644); err != nil {
		t.Fatal(err)
	}
	fails := ""
	if c.upgradeFails {
		fails = "exit 1"
	}
	// The machines by the last number of their address, for the stand-in
	// contractor to build one again as the node it was.
	converges := filepath.Join(scratch, "contractor-calls")
	machinesByKey := filepath.Join(scratch, "machines")
	var lines []string
	for _, m := range c.machines {
		lines = append(lines, m.address[strings.LastIndex(m.address, ".")+1:]+" "+m.name+" "+m.address)
	}
	if err := os.WriteFile(machinesByKey, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stubs := map[string]string{
		// The converge, asked to build a worker again: it says whether the
		// node it was is still there, and brings the machine back as a new
		// node of that name, Ready on the version the site wants.
		"contractor": `#!/usr/bin/env bash
key=""; while [ $# -gt 0 ]; do [ "$1" = -replace ] && key="$2"; shift; done
read -r _ name address < <(grep "^$key " ` + machinesByKey + `)
export KUBECONFIG=` + s.kubeconfig + `
there=absent; kubectl get node "$name" >/dev/null 2>&1 && there=present
echo "replace $key $there" >>` + converges + `
kubectl create -f - >/dev/null <<NODE
{"apiVersion": "v1", "kind": "Node", "metadata": {"name": "$name", "labels": {"kubernetes.io/hostname": "$name"}}}
NODE
kubectl patch node "$name" --subresource=status --type=merge -p "{\"status\": {\"addresses\": [{\"type\": \"InternalIP\", \"address\": \"$address\"}],
  \"conditions\": [{\"type\": \"Ready\", \"status\": \"True\", \"reason\": \"Built\", \"message\": \"built\", \"lastHeartbeatTime\": \"2026-01-01T00:00:00Z\", \"lastTransitionTime\": \"2026-01-01T00:00:00Z\"}],
  \"nodeInfo\": {\"osImage\": \"Talos (` + c.want[asbuilt.TalosVersionKey] + `)\", \"machineID\": \"m2\", \"systemUUID\": \"u2\", \"bootID\": \"b2\", \"kernelVersion\": \"6\", \"containerRuntimeVersion\": \"containerd://2\", \"kubeletVersion\": \"v1.36.3\", \"kubeProxyVersion\": \"\", \"operatingSystem\": \"linux\", \"architecture\": \"amd64\"}}}" >/dev/null
`,
		// The hour, when asked on the site's clock; asked on any other, an
		// hour no window holds.
		"date": "#!/bin/sh\n[ \"$TZ\" = \"" + c.zone + "\" ] && echo " + c.hour + " || echo 12\n",
		// kubectl: a raw request through either monitoring service's proxy
		// goes to this test's server, saying no content type, as kubectl's
		// raw requests say none; amtool run in Alertmanager's pod asks this
		// test's server as amtool asks Alertmanager; anything else goes to
		// the real kubectl.
		"kubectl": `#!/usr/bin/env bash
if [ "$1" = exec ]; then
  pod=""; while [ "$1" != -- ]; do case "$1" in statefulset/*) pod="$1" ;; esac; shift; done; shift
  [ "$pod" = statefulset/alertmanager-kube-prometheus-stack-alertmanager ] && [ "$1" = amtool ] || { echo "error: only amtool in Alertmanager's pod is run here: $pod $1" >&2; exit 1; }
  shift; verb="$1 $2"; shift 2; matchers=""; ids=()
  for a in "$@"; do
    case "$a" in
      --alertmanager.url=http://localhost:9093|--author=*|--duration=*|--comment=*) ;;
      -*) echo "amtool: error: unknown flag $a" >&2; exit 1 ;;
      *=~\"*\"|*=\"*\") matchers="$matchers{\"name\": \"${a%%=*}\"}," ;;
      *) ids+=("$a") ;;
    esac
  done
  case "$verb" in
    "silence add")
      [ -n "$matchers" ] && [ ${#ids[@]} = 0 ] || { echo "amtool: error: no quoted matcher" >&2; exit 1; }
      curl -fsS -X POST -H 'Content-Type: application/json' --data-binary "{\"matchers\": [${matchers%,}]}" "` + monitoring.URL + `/api/v2/silences" | sed -E 's/.*"silenceID": *"([^"]*)".*/\1/' ;;
    "silence expire") exec curl -fsS -X DELETE "` + monitoring.URL + `/api/v2/silence/${ids[0]}" ;;
    *) echo "amtool: error: $verb" >&2; exit 1 ;;
  esac
  exit
fi
if [ "$2" = --raw ]; then
  path="$3"
  case "$path" in
    /api/v1/namespaces/monitoring/services/http:kube-prometheus-stack-prometheus:9090/proxy/*) path="${path#*/proxy}" ;;
    /api/v1/namespaces/monitoring/services/http:kube-prometheus-stack-alertmanager:9093/proxy/*) path="${path#*/proxy}" ;;
    *) echo "Error from server (NotFound): $path" >&2; exit 1 ;;
  esac
  case "$1" in
    get) exec curl -fsS "` + monitoring.URL + `$path" ;;
    create) exec curl -fsS -X POST -H 'Content-Type:' --data-binary "@$5" "` + monitoring.URL + `$path" ;;
    delete) exec curl -fsS -X DELETE "` + monitoring.URL + `$path" ;;
  esac
fi
exec ` + realKubectl + ` "$@"
`,
		// talosctl --talosconfig <file> --nodes <address> <command> ...
		"talosctl": `#!/usr/bin/env bash
echo "$*" >>` + calls + `
address="$4"; shift 4
case "$1 ${2:-}" in
  "kubeconfig --force") cp "` + s.kubeconfig + `" "$3" ;;
  "etcd members") cat ` + etcd + ` ;;
  upgrade*)
    ` + fails + `
    image=""; while [ $# -gt 0 ]; do [ "$1" = --image ] && image="$2"; shift; done
    node=$(KUBECONFIG=` + s.kubeconfig + ` kubectl get nodes -o jsonpath="{range .items[?(@.status.addresses[0].address=='$address')]}{.metadata.name}{end}")
    KUBECONFIG=` + s.kubeconfig + ` kubectl patch node "$node" --subresource=status --type=merge \
      -p "{\"status\": {\"nodeInfo\": {\"osImage\": \"Talos (${image##*:})\"}}}" >/dev/null ;;
esac
`,
	}
	for name, body := range stubs {
		parsed.WriteProgram(t, filepath.Join(bin, name), body)
	}
	output := filepath.Join(scratch, "github-output")
	access := base64.StdEncoding.EncodeToString([]byte("context: north\ncontexts:\n  north:\n    endpoints: [10.0.0.100]\n    nodes: [10.0.0.100]\n"))

	// Where the roll asks, which is this test's server.
	replace := "[]"
	if len(c.replace) > 0 {
		b, err := json.Marshal(c.replace)
		if err != nil {
			t.Fatal(err)
		}
		replace = string(b)
	}
	stdout, stderr, err := tree.Invoke(parsed.Run{Dir: play, Env: []string{
		"ROLL_REPLACE_WORKERS=" + replace,
		fmt.Sprintf("ROLL_RETIRE_ONLY=%t", c.retireOnly),
		"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"),
		"ROLL_WORKDIR=" + work,
		"TALOS_ACCESS=" + access,
		"RUNNER_NODE_NAME=" + c.runner,
		"GITHUB_REPOSITORY=example/estate",
		"GITHUB_TOKEN=stand-in",
		"GITHUB_OUTPUT=" + output,
		"SITE=north",
		"ANSIBLE_CONFIG=" + filepath.Join(scratch, "none.cfg"),
		"ANSIBLE_LOCAL_TEMP=" + filepath.Join(scratch, "ansible"),
		"ANSIBLE_REMOTE_TEMP=" + filepath.Join(scratch, "ansible", "remote"),
		"ANSIBLE_NOCOLOR=1",
		"ANSIBLE_LOCALHOST_WARNING=False",
		"ANSIBLE_INVENTORY_UNPARSED_WARNING=False",
	}}, "ansible-playbook", append([]string{"talos-upgrade.yml",
		"-e", "github_host=" + strings.TrimPrefix(github.URL, "https://"), "-e", "github_ca=" + ca,
		"-e", "sigstore_signers=" + github.URL + "/timestamp.json", "-e", "sigstore_ca=" + ca,
		"-e", "volume_detach_tries=2", "-e", "volume_detach_delay=0"}, drainTimeout(c)...)...)
	out := append(stdout, stderr...)
	body, _ := os.ReadFile(calls)
	gh, _ := os.ReadFile(output)
	var talos []string
	for _, l := range strings.Split(strings.TrimSpace(string(body)), "\n") {
		if l != "" {
			talos = append(talos, l)
		}
	}
	var replaced []string
	if body, err := os.ReadFile(converges); err == nil {
		for _, l := range strings.Split(strings.TrimSpace(string(body)), "\n") {
			if l != "" {
				replaced = append(replaced, l)
			}
		}
	}
	return rollResult{string(out), string(gh), err, talos, world, replaced}
}

// drainTimeout is the play's drain timeout as the case sets it, or nothing.
func drainTimeout(c rollCase) []string {
	if c.drainTimeout == "" {
		return nil
	}
	return []string{"-e", "drain_timeout=" + c.drainTimeout}
}

// outputValue is the last value the run gave an output of this name, as
// the workflow reads it.
func outputValue(output, name string) string {
	value := ""
	for _, l := range strings.Split(output, "\n") {
		if v, ok := strings.CutPrefix(l, name+"="); ok {
			value = v
		}
	}
	return value
}

// copyRollPlay is a scratch copy of the directory the roll's play is in, found
// by its name wherever it is, and that directory's place in the copy.
func copyRollPlay(t *testing.T) (*parsed.Tree, string) {
	t.Helper()
	tree := repository(t)
	var dir string
	for _, rel := range tree.Files(t) {
		if path.Base(rel) == "talos-upgrade.yml" {
			if dir != "" {
				t.Fatalf("two files are called talos-upgrade.yml, so which is the roll is not decided: %s and %s", dir, rel)
			}
			dir = path.Dir(rel)
		}
	}
	if dir == "" {
		t.Fatal("no file is called talos-upgrade.yml, so there is no roll to run")
	}
	var files []string
	for _, rel := range tree.Files(t) {
		if strings.HasPrefix(rel, dir+"/") {
			files = append(files, rel)
		}
	}
	return tree.CopyOf(t, files...), dir
}

// nodeState is each node's version and whether it is cordoned.
func (s *rollSite) nodeState(t *testing.T) map[string]string {
	t.Helper()
	out := s.kubectl(t, "get", "nodes", "-o",
		`jsonpath={range .items[*]}{.metadata.name}={.status.nodeInfo.osImage}/{.spec.unschedulable}{"\n"}{end}`)
	state := map[string]string{}
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		name, rest, _ := strings.Cut(l, "=")
		state[name] = rest
	}
	return state
}

func TestTheRollMovesEveryMachineInOrderAndHoldsTheSiteToItsHealth(t *testing.T) {
	extraHeavy(t, rollIsHeavy)
	s := startRollSite(t)
	r := s.roll(t, baseRollCase())
	if r.err != nil {
		t.Fatalf("the roll failed on a site fit to be rolled: %v\n%s", r.err, r.out)
	}
	// Workers before control planes, the first worker the canary; the
	// runner's machine is already there.
	if got, want := strings.Join(r.upgraded(), " "), "10.0.0.200 10.0.0.201 10.0.0.100"; got != want {
		t.Errorf("the roll upgraded %q, want %q", got, want)
	}
	var defragged []string
	for _, c := range r.talos {
		if strings.HasSuffix(c, " etcd defrag") {
			defragged = append(defragged, strings.Fields(c)[3])
		}
		if strings.Contains(c, " upgrade ") && !strings.Contains(c, "--image factory.example/installer/abc:v1.13.11") {
			t.Errorf("a machine was upgraded to something other than the cluster's installer image: %s", c)
		}
	}
	if strings.Join(defragged, " ") != "10.0.0.100" {
		t.Errorf("etcd was defragmented on %v, want only the control plane", defragged)
	}
	for name, state := range s.nodeState(t) {
		want := "Talos (v1.13.11)/"
		if name == "dmz-100" {
			want = "Talos (v1.13.9)/"
		}
		if state != want {
			t.Errorf("%s ended as %q, want %q", name, state, want)
		}
	}
	// The integration tier with the canary in the site, and once at the end.
	if r.world.dispatched != 2 {
		t.Errorf("the integration tier was run %d times, want 2: on the canary and after the roll", r.world.dispatched)
	}
	// A roll past its last machine is on none, so a stop after it names
	// none (#1001).
	if got := outputValue(r.output, "machine"); got != "" {
		t.Errorf("the roll moved every machine and still said it was on %q, so a stop after them would name a machine as left cordoned: %q", got, r.output)
	}
	if r.world.silenced != 6 || r.world.unsilenced != 6 {
		t.Errorf("%d silences were made and %d lifted, want two for each of three machines, all lifted", r.world.silenced, r.world.unsilenced)
	}
	events := s.kubectl(t, "get", "events", "-n", "default", "-o", `jsonpath={range .items[*]}{.involvedObject.name}:{.reason}{"\n"}{end}`)
	for _, m := range []string{"wk-200", "wk-201", "cp-100"} {
		for _, reason := range []string{"MachineRollStarted", "MachineRollFinished"} {
			if !strings.Contains(events, m+":"+reason) {
				t.Errorf("no %s event on %s:\n%s", reason, m, events)
			}
		}
	}
}

func TestTheRollHandsItsOwnMachineToTheNextJob(t *testing.T) {
	extraHeavy(t, rollIsHeavy)
	s := startRollSite(t)
	c := baseRollCase()
	c.runner = "wk-201"
	r := s.roll(t, c)
	if r.err != nil {
		t.Fatalf("the roll failed: %v\n%s", r.err, r.out)
	}
	if got, want := strings.Join(r.upgraded(), " "), "10.0.0.200 10.0.0.100"; got != want {
		t.Errorf("the roll upgraded %q, want %q and its own machine left to the next job", got, want)
	}
	if state := s.nodeState(t)["wk-201"]; state != "Talos (v1.13.9)/true" {
		t.Errorf("the machine the job ran on ended as %q, want cordoned and not upgraded", state)
	}
	if !strings.Contains(r.output, "handed_over=true") {
		t.Errorf("the run did not say it handed over, so no second job finishes it: %q", r.output)
	}
	if r.world.dispatched != 1 {
		t.Errorf("the integration tier was run %d times, want once, on the canary: the site is not whole until the next job", r.world.dispatched)
	}
}

func TestAMachineThatWillNotUpgradeStopsTheRollAndStaysCordoned(t *testing.T) {
	heavy(t, rollIsHeavy)
	s := startRollSite(t)
	c := baseRollCase()
	c.upgradeFails = true
	r := s.roll(t, c)
	if r.err == nil {
		t.Fatalf("a machine that would not upgrade did not stop the roll:\n%s", r.out)
	}
	if got := strings.Join(r.upgraded(), " "); got != "10.0.0.200" {
		t.Errorf("the roll tried %q after a machine failed, want it to stop at the first", got)
	}
	if state := s.nodeState(t)["wk-200"]; !strings.HasSuffix(state, "/true") {
		t.Errorf("the machine that failed ended as %q, want it left cordoned", state)
	}
	if !strings.Contains(r.output, "touched=true") || !strings.Contains(r.output, "machine=wk-200") {
		t.Errorf("the run did not say it had touched wk-200, so the workflow would answer it as a refusal: %q", r.output)
	}
	if !strings.Contains(r.output, "cordoned=true") {
		t.Errorf("the run did not say it left wk-200 cordoned, so the workflow would report a broken machine as given back: %q", r.output)
	}
}

// The first worker is the only machine that meets a new version before the
// rest do, so a version the integration tier fails on stops there.
func TestAVersionTheCanaryFailsItsTestsOnReachesNoOtherMachine(t *testing.T) {
	heavy(t, rollIsHeavy)
	s := startRollSite(t)
	c := baseRollCase()
	c.tierFails = true
	r := s.roll(t, c)
	if r.err == nil {
		t.Fatalf("the integration tier failed with the canary in the site and did not stop the roll:\n%s", r.out)
	}
	if got := strings.Join(r.upgraded(), " "); got != "10.0.0.200" {
		t.Errorf("the roll upgraded %q, want the canary and nothing after it", got)
	}
	if !strings.Contains(r.out, "did not pass against the site") {
		t.Errorf("the roll did not say the integration tier is what stopped it:\n%s", r.out)
	}
	if state := s.nodeState(t)["wk-200"]; !strings.HasSuffix(state, "/true") {
		t.Errorf("the canary ended as %q, want it cordoned, which is what the run reports", state)
	}
	if !strings.Contains(r.output, "machine=wk-200") || !strings.Contains(r.output, "cordoned=true") {
		t.Errorf("the run did not say it left wk-200 cordoned: %q", r.output)
	}
}

// A roll whose drain is refused stops, and gives the machine its work back:
// nothing on it was changed, and a cordon left on a healthy machine fails
// every converge after it (#980, wk-201 on 2026-12-03).
func TestARollWhoseDrainIsRefusedGivesTheMachineBack(t *testing.T) {
	heavy(t, rollIsHeavy)
	s := startRollSite(t)
	c := allOnTheVersion()
	c.hour = "12"
	c.replace = []string{"200"}
	// A budget that never allows the eviction, and a drain that waits on it
	// only briefly.
	c.guarded = "wk-200"
	c.drainTimeout = "3s"
	r := s.roll(t, c)
	if r.err == nil {
		t.Fatalf("a drain the disruption budget refused did not stop the roll:\n%s", r.out)
	}
	if len(r.contractor) > 0 {
		t.Errorf("a worker whose drain was refused was replaced: %v", r.contractor)
	}
	if state := s.nodeState(t)["wk-200"]; strings.HasSuffix(state, "/true") {
		t.Errorf("wk-200 ended as %q, left cordoned although its drain was refused and nothing on it changed", state)
	}
	if !strings.Contains(r.output, "touched=true") || !strings.Contains(r.output, "cordoned=false") {
		t.Errorf("the run did not say it gave wk-200 back, so the workflow would report it left cordoned: %q", r.output)
	}
	if !strings.Contains(r.out, "gave it its work back") {
		t.Errorf("the roll did not say it gave wk-200 its work back:\n%s", r.out)
	}
}

// A machine that starts while Sigstore is down starts no runner until it is
// back, so none is restarted then: not upgraded and not built again. It was
// drained and nothing on it changed, so it has its work back (epoch 18).
func TestARollRestartsNoMachineWhileSigstoreIsDown(t *testing.T) {
	heavy(t, rollIsHeavy)
	s := startRollSite(t)
	for name, c := range map[string]rollCase{
		"an upgrade":    baseRollCase(),
		"a replacement": func() rollCase { c := allOnTheVersion(); c.replace = []string{"200"}; return c }(),
	} {
		t.Run(name, func(t *testing.T) {
			c.sigstoreDown = true
			r := s.roll(t, c)
			if r.err == nil || !strings.Contains(r.out, "Sigstore does not answer") {
				t.Fatalf("the roll was not refused as that: %v\n%s", r.err, r.out)
			}
			if up := r.upgraded(); len(up) > 0 || len(r.contractor) > 0 {
				t.Errorf("a machine was restarted while Sigstore was down: upgraded %v, replaced %v", up, r.contractor)
			}
			if state := s.nodeState(t)["wk-200"]; strings.HasSuffix(state, "/true") {
				t.Errorf("wk-200 ended as %q, left cordoned although nothing on it changed", state)
			}
			if !strings.Contains(r.output, "cordoned=false") {
				t.Errorf("the run did not say it gave wk-200 back: %q", r.output)
			}
			if r.world.askedSigstore != 1 {
				t.Errorf("Sigstore was asked %d times, want once: a refusal is not retried", r.world.askedSigstore)
			}
		})
	}
}

// Every way a site can be unfit to roll, and the roll touches nothing.
func TestTheRollRefusesASiteNotFitToBeRolledAndTouchesNothing(t *testing.T) {
	extraHeavy(t, rollIsHeavy)
	s := startRollSite(t)
	for name, tc := range map[string]struct {
		change func(*rollCase)
		says   string
	}{
		"a node not Ready": {func(c *rollCase) { c.machines[2].ready = false }, "Not Ready: wk-201"},
		"a minor version skipped": {func(c *rollCase) {
			for i := range c.machines[:3] {
				c.machines[i].version = "v1.11.4"
			}
		}, "will not move from"},
		"a minor version moved backwards": {func(c *rollCase) { c.machines[1].version = "v1.14.0" }, "will not move from"},
		"a minor version moved without saying so": {func(c *rollCase) {
			c.want[asbuilt.TalosVersionKey], c.want["installer_image"] = "v1.14.0", "factory.example/installer/abc:v1.14.0"
			c.want["talos_upgrades_from"] = "v1.14"
			c.machines[3].version, c.machines[4].version = "v1.14.0", "v1.14.0"
		}, "will not move from"},
		"a bump that says it crosses two minor versions": {func(c *rollCase) {
			c.want[asbuilt.TalosVersionKey], c.want["installer_image"] = "v1.15.0", "factory.example/installer/abc:v1.15.0"
			c.machines[3].version, c.machines[4].version = "v1.15.0", "v1.15.0"
		}, "must be that version's own minor, or the one"},
		"an etcd member that does not vote": {func(c *rollCase) { c.etcd = strings.Replace(c.etcd, "   false\n", "   true\n", 1) }, "not voting"},
		"an etcd member missing": {func(c *rollCase) {
			c.machines = append(c.machines, rollMachine{"cp-101", "10.0.0.101", "v1.13.11", true, true, false})
		}, "for 2 control planes"},
		"a database of one instance":                    {func(c *rollCase) { c.instances = 1 }, "fewer than two"},
		"a site that does not say which clock it keeps": {func(c *rollCase) { c.zone = "" }, "has no timezone"},
		"nowhere the applications are kept":             {func(c *rollCase) { c.noApps = true }, "modules/applications was not found"},
		"a backup that cannot be taken":                 {func(c *rollCase) { c.backup = true }, "Have every workload take a backup before the first machine goes"},
	} {
		t.Run(name, func(t *testing.T) {
			c := baseRollCase()
			tc.change(&c)
			r := s.roll(t, c)
			if r.err == nil {
				t.Fatalf("the roll went ahead:\n%s", r.out)
			}
			if !strings.Contains(r.out, tc.says) {
				t.Errorf("the refusal does not say %q:\n%s", tc.says, r.out)
			}
			if up := r.upgraded(); len(up) > 0 {
				t.Errorf("machines were upgraded before the refusal: %v", up)
			}
			if strings.Contains(r.output, "touched=true") {
				t.Error("a refusal said it had touched a machine, so the workflow would offer a revert of a roll that never began")
			}
			for node, state := range s.nodeState(t) {
				if strings.HasSuffix(state, "/true") {
					t.Errorf("%s was cordoned before the refusal", node)
				}
			}
		})
	}
}

// A run outside the window, and a run with nothing behind, change nothing
// and are not failures: the timer fires every hour.
func TestTheRollDoesNothingOutsideTheWindowOrWithNothingBehind(t *testing.T) {
	heavy(t, rollIsHeavy)
	s := startRollSite(t)
	outside := baseRollCase()
	outside.hour = "07"
	r := s.roll(t, outside)
	if r.err != nil || len(r.talos) != 0 {
		t.Errorf("outside the window the roll failed (%v) or asked Talos %v:\n%s", r.err, r.talos, r.out)
	}

	current := baseRollCase()
	for i := range current.machines {
		// A zone's machine behind is the converge's to rebuild, and is
		// nothing for the roll to do.
		if !current.machines[i].untrusted {
			current.machines[i].version = "v1.13.11"
		}
	}
	r = s.roll(t, current)
	if r.err != nil || len(r.upgraded()) != 0 || r.world.dispatched != 0 {
		t.Errorf("with nothing behind the roll failed (%v), upgraded %v or ran the integration tier %d times:\n%s",
			r.err, r.upgraded(), r.world.dispatched, r.out)
	}
}

// A bump across a minor version that says so moves the machines forward.
func TestARollAcrossAMinorVersionThatSaysSoGoesAhead(t *testing.T) {
	heavy(t, rollIsHeavy)
	s := startRollSite(t)
	c := baseRollCase()
	c.want[asbuilt.TalosVersionKey], c.want["installer_image"] = "v1.14.0", "factory.example/installer/abc:v1.14.0"
	c.machines[3].version, c.machines[4].version = "v1.14.0", "v1.14.0"
	r := s.roll(t, c)
	if r.err != nil {
		t.Fatalf("a declared minor bump was refused: %v\n%s", r.err, r.out)
	}
	if got := strings.Join(r.upgraded(), " "); got != "10.0.0.200 10.0.0.201 10.0.0.100" {
		t.Errorf("the roll upgraded %q", got)
	}
}

// A site may run no application: the place they are kept is there and holds
// none. The roll takes no backup, because there is nothing to back up, and
// goes ahead.
func TestARollOfASiteThatRunsNoApplicationGoesAhead(t *testing.T) {
	heavy(t, rollIsHeavy)
	s := startRollSite(t)
	c := baseRollCase()
	c.noneGiven = true
	r := s.roll(t, c)
	if r.err != nil {
		t.Fatalf("a site with no application was refused a roll: %v\n%s", r.err, r.out)
	}
	if len(r.upgraded()) == 0 {
		t.Errorf("nothing was upgraded:\n%s", r.out)
	}
}

// allOnTheVersion is the base site with every machine on the version it
// should run, so nothing is behind but what a converge names.
func allOnTheVersion() rollCase {
	c := baseRollCase()
	for i := range c.machines {
		c.machines[i].version = c.want[asbuilt.TalosVersionKey]
	}
	return c
}

// Workers a converge says are behind their pool are replaced one at a time,
// each drained and its node gone before it is built again, straight after
// the converge and so outside the window; nothing is upgraded, and each
// comes back Ready and taking work (epoch 05, "Replacing a worker that is
// behind its pool").
func TestARollReplacesEachWorkerBehindItsPoolOneAtATime(t *testing.T) {
	heavy(t, rollIsHeavy)
	s := startRollSite(t)
	c := allOnTheVersion()
	c.hour = "12"
	c.replace = []string{"200", "201"}
	r := s.roll(t, c)
	if r.err != nil {
		t.Fatalf("the roll did not replace the workers: %v\n%s", r.err, r.out)
	}
	if got := strings.Join(r.contractor, ", "); got != "replace 200 absent, replace 201 absent" {
		t.Errorf("the converges were %q, want each worker replaced once, in order, after its node was drained and gone", got)
	}
	if up := r.upgraded(); len(up) > 0 {
		t.Errorf("machines were upgraded when only replacements were asked for: %v", up)
	}
	state := s.nodeState(t)
	for _, n := range []string{"wk-200", "wk-201"} {
		if !strings.HasSuffix(state[n], "/") && !strings.HasSuffix(state[n], "/false") {
			t.Errorf("%s did not come back taking work: %q", n, state[n])
		}
	}
}

// A worker is not taken down while work that cannot wait would have nowhere
// to run, and nothing is touched.
func TestARollRefusesToReplaceAWorkerWhileWorkThatCannotWaitWouldNotFit(t *testing.T) {
	heavy(t, rollIsHeavy)
	s := startRollSite(t)
	c := allOnTheVersion()
	c.replace = []string{"200"}
	c.alerts = `[{"metric": {"alertname": "MustRunWorkDoesNotFitWithAWorkerGone"}, "value": [0, "1"]}]`
	r := s.roll(t, c)
	if r.err == nil || !strings.Contains(r.out, "MustRunWorkDoesNotFitWithAWorkerGone is firing") {
		t.Fatalf("the roll was not refused as that: %v\n%s", r.err, r.out)
	}
	if len(r.contractor) > 0 {
		t.Errorf("a worker was replaced: %v", r.contractor)
	}
	for node, state := range s.nodeState(t) {
		if strings.HasSuffix(state, "/true") {
			t.Errorf("%s was cordoned before the refusal", node)
		}
	}
}

// A worker whose volume stays attached after its drain is not replaced, and
// stays cordoned: a machine destroyed with a disk attached takes the disk.
func TestARollDoesNotReplaceAWorkerWhoseVolumeStaysAttached(t *testing.T) {
	heavy(t, rollIsHeavy)
	s := startRollSite(t)
	c := allOnTheVersion()
	c.replace = []string{"200"}
	c.attached = "wk-200"
	r := s.roll(t, c)
	if r.err == nil || !strings.Contains(r.out, "still has a volume attached") {
		t.Fatalf("the roll was not stopped as that: %v\n%s", r.err, r.out)
	}
	if len(r.contractor) > 0 {
		t.Errorf("a worker with a volume attached was replaced: %v", r.contractor)
	}
	if state := s.nodeState(t)["wk-200"]; !strings.HasSuffix(state, "/true") {
		t.Errorf("wk-200 did not stay cordoned: %q", state)
	}
}

// Only a worker of the site is replaced: a key no worker has, or a control
// plane's, is refused before anything is touched.
func TestARollRefusesToReplaceWhatIsNotAWorkerOfTheSite(t *testing.T) {
	heavy(t, rollIsHeavy)
	s := startRollSite(t)
	for _, key := range []string{"250", "100"} {
		t.Run(key, func(t *testing.T) {
			c := allOnTheVersion()
			c.replace = []string{key}
			r := s.roll(t, c)
			if r.err == nil || !strings.Contains(r.out, "no worker of the site has that address") {
				t.Fatalf("%s was not refused as that: %v\n%s", key, r.err, r.out)
			}
			if len(r.contractor) > 0 {
				t.Errorf("something was replaced: %v", r.contractor)
			}
		})
	}
}

// One roll: a worker behind its pool is replaced, and machines behind on the
// version are upgraded, in the same run. The replaced one is not upgraded too.
func TestARollUpgradesAndReplacesInOneRun(t *testing.T) {
	extraHeavy(t, rollIsHeavy)
	s := startRollSite(t)
	c := baseRollCase()
	c.replace = []string{"201"}
	r := s.roll(t, c)
	if r.err != nil {
		t.Fatalf("the roll failed: %v\n%s", r.err, r.out)
	}
	if got := strings.Join(r.upgraded(), " "); got != "10.0.0.200 10.0.0.100" {
		t.Errorf("the roll upgraded %q, want the worker and the control plane behind on the version, and not the one replaced", got)
	}
	if got := strings.Join(r.contractor, ", "); got != "replace 201 absent" {
		t.Errorf("the converges were %q, want wk-201 replaced once", got)
	}
}

// shutDown is each address the roll shut down, in order.
func (r rollResult) shutDown() []string {
	var out []string
	for _, c := range r.talos {
		if strings.HasSuffix(c, " shutdown --wait") {
			out = append(out, strings.Fields(c)[3])
		}
	}
	return out
}

// Before a converge, the workers the site's config no longer has are
// retired one at a time: drained, shut down and their nodes removed, so the
// converge deletes machines already empty. Outside the window, since a merge
// started it; and nothing is upgraded or replaced.
func TestARollBeforeAConvergeRetiresTheWorkersTheConfigNoLongerHas(t *testing.T) {
	heavy(t, rollIsHeavy)
	s := startRollSite(t)
	c := allOnTheVersion()
	c.hour = "12"
	c.runner = "wk-200"
	c.keeps = 1
	c.retireOnly = true
	r := s.roll(t, c)
	if r.err != nil {
		t.Fatalf("the roll did not retire the workers: %v\n%s", r.err, r.out)
	}
	if got := strings.Join(r.shutDown(), " "); got != "10.0.0.201 10.0.0.202" {
		t.Errorf("the roll shut down %q, want the two workers the config no longer has, in order", got)
	}
	state := s.nodeState(t)
	for _, n := range []string{"wk-201", "wk-202"} {
		if _, there := state[n]; there {
			t.Errorf("%s's node is still registered after it was retired", n)
		}
	}
	if len(r.contractor) > 0 || len(r.upgraded()) > 0 {
		t.Errorf("a roll before a converge did more than retire: %v %v", r.contractor, r.upgraded())
	}
}

// Before a converge the roll retires and does nothing else, and otherwise it
// retires nothing: a worker the config dropped is the converge's to delete,
// once the roll before it has drained it.
func TestARollRetiresOnlyBeforeAConverge(t *testing.T) {
	heavy(t, rollIsHeavy)
	s := startRollSite(t)
	c := baseRollCase()
	c.retireOnly = true
	r := s.roll(t, c)
	if r.err != nil || len(r.upgraded()) > 0 || len(r.shutDown()) > 0 {
		t.Errorf("a roll before a converge with nothing to retire did something: %v %v %v\n%s", r.err, r.upgraded(), r.shutDown(), r.out)
	}
	c = allOnTheVersion()
	c.keeps = 2
	c.runner = "wk-200"
	r = s.roll(t, c)
	if r.err != nil || len(r.shutDown()) > 0 {
		t.Errorf("a roll that is not before a converge retired a worker: %v %v\n%s", r.err, r.shutDown(), r.out)
	}
}

// A site whose config does not say which workers it keeps is refused, not
// read as keeping none; and no worker is retired while work that cannot
// wait would have nowhere to run.
func TestARollRefusesToRetireWhatItCannotTellOrCannotSpare(t *testing.T) {
	heavy(t, rollIsHeavy)
	s := startRollSite(t)
	c := allOnTheVersion()
	c.retireOnly = true
	c.noPools = true
	r := s.roll(t, c)
	if r.err == nil || !strings.Contains(r.out, "has no worker_pools") {
		t.Fatalf("a site that does not say which workers it keeps was not refused as that: %v\n%s", r.err, r.out)
	}
	c = allOnTheVersion()
	c.retireOnly = true
	c.keeps = 2
	c.runner = "wk-200"
	c.alerts = `[{"metric": {"alertname": "MustRunWorkDoesNotFitWithAWorkerGone"}, "value": [0, "1"]}]`
	r = s.roll(t, c)
	if r.err == nil || !strings.Contains(r.out, "MustRunWorkDoesNotFitWithAWorkerGone is firing") {
		t.Fatalf("a retirement while the must-run alert fires was not refused: %v\n%s", r.err, r.out)
	}
	if len(r.shutDown()) > 0 {
		t.Errorf("a worker was shut down: %v", r.shutDown())
	}
}

// A drain a disruption budget holds up is waited on until the budget allows
// it, as kubectl's own drain waits, and not stopped at the first refusal: an
// eviction refused by a budget means "not now". On 2026-12-03 the roll
// stopped on wk-201 the moment the state database's budget refused, and left
// the machine cordoned.
//
// There is no disruption controller and no kubelet here, so the test stands
// in for both: the budget allows one disruption a few seconds after the
// machine is cordoned, and a pod being deleted is removed.
func TestARollWaitsForADisruptionBudgetToAllowTheDrain(t *testing.T) {
	heavy(t, rollIsHeavy)
	s := startRollSite(t)
	c := allOnTheVersion()
	c.hour = "12"
	c.replace = []string{"200"}
	c.guarded = "wk-200"
	done := make(chan struct{})
	defer close(done)
	go func() {
		var cordoned time.Time
		allowed := false
		for {
			select {
			case <-done:
				return
			case <-time.After(500 * time.Millisecond):
			}
			if out, err := s.try("get", "node", "wk-200", "-o", "jsonpath={.spec.unschedulable}"); err == nil && out == "true" && cordoned.IsZero() {
				cordoned = time.Now()
			}
			if !allowed && !cordoned.IsZero() && time.Since(cordoned) > 7*time.Second {
				if _, err := s.try("patch", "pdb", "guarded", "-n", "default", "--subresource=status", "--type=merge", "-p",
					`{"status": {"observedGeneration": 1, "disruptionsAllowed": 1, "currentHealthy": 2, "desiredHealthy": 1, "expectedPods": 1}}`); err == nil {
					allowed = true
				}
			}
			if out, err := s.try("get", "pod", "guarded", "-n", "default", "-o", "jsonpath={.metadata.deletionTimestamp}"); err == nil && out != "" {
				_, _ = s.try("delete", "pod", "guarded", "-n", "default", "--force", "--grace-period=0")
			}
		}
	}()
	r := s.roll(t, c)
	if r.err != nil {
		t.Fatalf("the roll did not wait for the disruption budget to allow the drain: %v\n%s", r.err, r.out)
	}
	if got := strings.Join(r.contractor, ", "); got != "replace 200 absent" {
		t.Errorf("the converges were %q, want wk-200 replaced once its drain was allowed", got)
	}
}

// Retiring a site's spare workers runs the same playbook as the upgrade,
// told to retire and nothing more, with the site's own talosconfig from its
// own vault handed in by op and never written down; the file op reads is
// removed after. A site must be named.
func TestRetiringWorkersOnlyRetiresWithTheSitesOwnVault(t *testing.T) {
	light(t)
	logs := t.TempDir()
	root := repository(t).CopyOf(t, "scripts/tasks/scale-down.sh")
	path := fakeTools(t, map[string]string{
		"op": `while [ "$1" != -- ]; do [ "$1" = --env-file ] && { cp "$2" "` + logs + `/vault.env"; echo "$2" > "` + logs + `/env-file"; }; shift; done
shift
exec "$@"
`,
		"ansible-playbook": `echo "$* retire=$ROLL_RETIRE_ONLY workdir=$([ -d "$ROLL_WORKDIR" ] && echo there)" >> "` + logs + `/ansible"`,
	})
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(logs, name))
		return string(b)
	}
	if out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: []string{"PATH=" + path, "SITE=site3"}}, "bash", "scripts/tasks/scale-down.sh"); err != nil {
		t.Fatalf("%v\n%s%s", err, out, errs)
	}
	if got := read("ansible"); got != "management/roll/talos-upgrade.yml retire=true workdir=there\n" {
		t.Errorf("the playbook was run as %q", got)
	}
	if got := read("vault.env"); got != "TALOS_ACCESS=op://site3/talos/talosconfig\n" {
		t.Errorf("op was handed %q", got)
	}
	if _, err := os.Stat(strings.TrimSpace(read("env-file"))); err == nil {
		t.Error("the file op read was left behind")
	}
	if _, _, err := root.Invoke(parsed.Run{Bare: true, Env: []string{"PATH=" + path}}, "bash", "scripts/tasks/scale-down.sh"); err == nil {
		t.Error("with no site named, workers were retired")
	}
}
