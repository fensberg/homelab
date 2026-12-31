package repo

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab/details/deliveries"
	"homelab/tests/parsed"
)

// The trial of Tuppr says no when Tuppr does what a site could not bear
// (#1520): a machine touched for a version that is not there, one moved before
// our tests have passed, one that started as something else or was left without
// work, a configuration that a converge would put back, and a key that is
// there while nothing is due.
//
// Tuppr, the machines and the cluster are stand-ins. The files are this
// repository's own, read as the release's.
func TestTheTrialOfTupprRefusesWhatASiteCouldNotBear(t *testing.T) {
	light(t)
	const image, to = "the image that was ordered", "v9.9.9"
	const theRelease = "#!/bin/bash\nexec talosctl \"$@\""
	hash := func(of string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(of))) }
	from := pinned(t, deliveries.TalosVersion)
	variant, _ := repository(t).LocalIn(t, "modules/infrastructure/machine-image", "image_variant").Expr.Value(nil)
	platform, _, _ := strings.Cut(variant.AsString(), "-")

	for name, c := range map[string]struct {
		kubectl  string // what kubectl does before what a well cluster does
		talosctl string // and talosctl
		refused  string // what it says when it fails; empty, it passes
	}{
		"Tuppr does as it should":              {"", "", ""},
		"a version that is not there restarts": {`case "$order" in not-there) echo again >"$is/10.6.0.4.started" ;; esac`, "", "and a machine was touched"},
		"a version that is not there is done":  {`case "$*" in "get talosupgrade not-there -o jsonpath={.status.phase}") echo Completed; exit ;; esac`, "", "which is not there"},
		"Tuppr never takes up an order":        {`case "$*" in "get talosupgrade not-there -o jsonpath={.status.phase}") exit ;; esac`, "", "never took up the order"},
		"the order itself is refused":          {`case "$order" in not-there) echo "the webhook denied the request: no such version" >&2; exit 1 ;; esac`, "", ""},
		"the order does not reach Tuppr":       {`case "$order" in not-there) echo "failed calling webhook" >&2; exit 1 ;; esac`, "", "did not reach Tuppr"},
		"Kubernetes is away for a while":       {`case "$*" in "get talosupgrade rest"*) [ ! -f "$is/passed" ] || [ -f "$is/back" ] || { touch "$is/back"; exit 1; } ;; esac`, "", ""},
		"the network closes nothing":           {`case "$*" in "apply -f infrastructure/controllers/closed-talos-api.yaml") exit ;; esac`, "", "and it has to be refused"},
		"the network closes everything":        {`case "$*" in *" run asks-"*) [ ! -f "$is/closed" ] || { echo "Failed TIMEOUT" >"$is/answer"; exit; } ;; esac`, "", "and it has to be open"},
		"a pod cannot say what it reaches":     {`case "$*" in *" run asks-"*) echo "Failed DNS" >"$is/answer"; exit ;; esac`, "", "did not say whether it reaches"},
		"anybody is given a key":               {`case "$*" in "create -f -") exit ;; esac`, "", "a key that main does not declare was not refused"},
		"a stranger becomes Flux":              {`case "$*" in --as=*"create token kustomize-controller"*) exit ;; esac`, "", "was let do this"},
		"something else refuses a stranger":    {`case "$*" in --as=*) echo "no such account" >&2; exit 1 ;; esac`, "", "and not by closed-system"},
		"a cloud controller cannot work":       {`case "$*" in --as=*"token node-controller"*) exit 1 ;; esac`, "", "cannot do its work"},
		"Flux cannot keep itself":              {`case "$*" in *"get deployment notification-controller"*) if [ -f "$is/changed" ]; then echo 17; else echo 10; fi; exit ;; *"patch deployment"*) touch "$is/changed" ;; esac`, "", "did not put back"},
		"Tuppr never takes an order":           {`case "$*" in *--dry-run=server*) echo "no route to host" >&2; exit 1 ;; esac`, "", "Tuppr takes no order"},
		"the rest do not wait at all":          {`case "$order" in rest) everyone ;; esac`, "", "does not run " + from},
		"the rest go before the tests passed":  {`case "$*" in "get talosupgrade rest"*) ;; "get talosupgrade first"*) touch "$is/late" ;; "get nodes"*) [ ! -f "$is/late" ] || { [ ! -f "$is/later" ] || everyone; touch "$is/later"; } ;; esac`, "", "our tests have not passed, and a machine was touched"},
		"the rest wait for something else":     {`case "$*" in "get talosupgrade rest"*) echo "Pending: Pre-pulling"; exit ;; esac`, "", "never came to wait for our tests: Pending: Pre-pulling"},
		"Tuppr is not on a control plane":      {`case "$*" in *"-n tuppr get pods -o json") echo '{"items": [{"metadata": {"name": "tuppr-1"}, "spec": {"nodeName": "of-10.6.0.5"}}]}'; exit ;; esac`, "", "Tuppr is not on a control plane: of-10.6.0.5"},
		"a job of its uses too much memory":    {`case "$*" in *"-n tuppr get pods -o json") echo '{"items": [{"metadata": {"name": "tuppr-1"}, "spec": {"nodeName": "of-10.6.0.2"}, "status": {"containerStatuses": [{"lastState": {"terminated": {"reason": "OOMKilled"}}}]}}]}'; exit ;; esac`, "", "stopped for using too much memory"},
		"a job of its is on a worker":          {`case "$*" in *"-n tuppr get pods -o json") [ ! -f "$is/passed" ] || { echo '{"items": [{"metadata": {"name": "job-1", "ownerReferences": [{"kind": "Job"}]}, "spec": {"nodeName": "of-10.6.0.5"}}]}'; exit; } ;; esac`, "", "on a machine that is no control plane"},
		"a job of its says why it failed":      {`case "$*" in *"-n tuppr get pods -o json") [ ! -f "$is/passed" ] || { echo '{"items": [{"metadata": {"name": "job-1", "ownerReferences": [{"kind": "Job"}]}, "spec": {"nodeName": "of-10.6.0.2"}}]}'; exit; } ;; *"logs job-1 "*) echo "this Talos is not known"; exit ;; "get kubernetesupgrade"*) echo "Failed: a job"; exit ;; esac`, "", "this Talos is not known"},
		"Kubernetes is never done":             {`case "$*" in "get kubernetesupgrade"*) echo "Failed: no such image"; exit ;; esac`, "", "Tuppr gave up on kubernetes"},
		"an API server stays where it was":     {`case "$*" in *"10.6.0.4:6443 version -o json") echo '{"serverVersion": {"gitVersion": "v1.0.0"}}'; exit ;; esac`, "", "the API server of 10.6.0.4 is not"},
		"a machine restarts for Kubernetes":    {`case "$*" in "get kubernetesupgrade"*) echo thrice >"$is/10.6.0.4.started" ;; esac`, "", "a machine started again"},
		"nothing was cut off":                  {`case "$*" in "get talosupgrade rest"*) [ ! -f "$is/passed" ] || { echo "Completed: two"; exit; } ;; esac`, "", "nothing was cut off"},
		"a machine is lost halfway":            {`case "$*" in "get nodes -o json") [ ! -f "$is/cut" ] || { echo '{"items": [{"metadata": {"name": "it"}, "spec": {}, "status": {"conditions": [{"type": "Ready", "status": "False"}], "nodeInfo": {}}}]}'; exit; } ;; esac`, "", "did not come to rest"},
		"a machine is neither one halfway":     {"", `case "$*" in *" version --short") [ ! -f "$is/cut" ] || { echo "Tag: v0.0.1"; exit; } ;; esac`, "runs neither"},
		"a stolen key outlives its authority":  {"", `case "$*" in "--talosconfig "*) exit ;; esac`, "key still opens a machine"},
		"a stolen key is refused by the wire":  {"", `case "$*" in "--talosconfig "*) [ ! -f "$is/replaced" ] || { echo "no route to host" >&2; exit 1; } ;; esac`, "refused for something else"},
		"the authorities are not replaced":     {"", `case "$*" in *" rotate-ca "*) echo "  key: aPrivateKey"; echo "no quorum" >&2; exit 1 ;; esac`, "the authorities were not replaced: no quorum"},
		"the old credential opens the cluster": {`case "$*" in "--kubeconfig "*) exit ;; esac`, "", "old admin credential still opens"},
		"its key is there before it is due":    {`case "$*" in *"wait secret/tuppr-talosconfig --for=delete"*) [ -f "$is/passed" ] || { echo "timed out waiting" >&2; exit 1; } ;; esac`, "", "has its key with nothing to do"},
		"its key stays when it is done":        {`case "$*" in *"wait secret/tuppr-talosconfig --for=delete"*) [ ! -f "$is/passed" ] || { echo "timed out waiting" >&2; exit 1; } ;; esac`, "", "has its key with nothing to do"},
		"it is given no key when it is due":    {`case "$*" in *"get secret tuppr-talosconfig"*) exit 1 ;; esac`, "", "was given no key"},
		"it takes an order with no key":        {`case "$*" in *--dry-run=server*) exit ;; esac`, "", "takes an order while it is put away"},
		"the first never finishes":             {`case "$*" in "get talosupgrade first"*) echo "Rebooting: one"; exit ;; esac`, "", "first was not done in 20 minutes: Rebooting: one"},
		"Tuppr gives up on the first":          {`case "$*" in "get talosupgrade first"*) echo "Failed: one"; exit ;; esac`, "", "Tuppr gave up on first"},
		"a machine is left without work":       {`case "$*" in "create configmap"*) echo true >"$is/10.6.0.3.off" ;; esac`, "", "was left without work"},
		"the installer was another platform's": {"", `case "$*" in *"read /proc/cmdline") echo "talos.platform=other"; exit ;; esac`, "started as something else"},
		"the configuration names another":      {"", `case "$*" in *"get machineconfig"*) echo "image: factory.talos.dev/other:` + to + `"; exit ;; esac`, "would each undo the other"},
	} {
		t.Run(name, func(t *testing.T) {
			is := t.TempDir()
			for _, machine := range []string{"10.6.0.2", "10.6.0.3", "10.6.0.4", "10.6.0.5"} {
				for file, holds := range map[string]string{"": from, ".started": "once", ".off": "false"} {
					if err := os.WriteFile(filepath.Join(is, machine+file), []byte(holds+"\n"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
			calls := filepath.Join(is, "calls")
			cluster := `is=` + is + `
everyone() { for machine in 10.6.0.2 10.6.0.3 10.6.0.4 10.6.0.5; do echo ` + to + ` >"$is/$machine"; echo again >"$is/$machine.started"; done; }
`
			path := fakeTools(t, map[string]string{
				"git": `file="$PWD/${2#*:}"
case "$file" in
*disk-images.json) sed -E 's/"[0-9a-f]{64}"/"` + hash(image) + `"/' "$file" ;;
*deliveries.lock) sed -E '/^# .fetch: talosctl /,/^# .end/ s/sha256:.*/sha256:` + hash(theRelease) + `/' "$file" ;;
*) cat "$file" ;;
esac`,
				"curl": `case "$*" in *talosctl*) said='` + theRelease + `' ;; *) said='` + image + `' ;; esac
while [ "$1" != -o ]; do shift; done; printf %s "$said" >"$2"`,
				"apt-get": "", "qemu-img": "", "sleep": "",
				"helm": "case \"$*\" in *talosServiceAccount.create=true*) touch " + is + "/on ;; *) rm -f " + is + "/on; [ ! -f " + is + "/passed ] || touch " + is + "/cut ;; esac",
				"sudo": `exec "$@"`,
				"kubectl": cluster + `order=
[ "$*" != "apply -f -" ] || order="$(sed -n '/^kind: TalosUpgrade$/,/^spec:/ s/^  name: //p')"
` + c.kubectl + `
case "$order" in first) echo ` + to + ` >"$is/10.6.0.5"; echo again >"$is/10.6.0.5.started" ;; esac
case "$*" in
"apply -f infrastructure/controllers/closed-talos-api.yaml") touch "$is/closed" ;;
*" run asks-"*)
	echo Succeeded >"$is/answer"
	if [ -f "$is/closed" ]; then case "$*" in
	*:50000*) case "$*" in "-n arc-runners "* | "-n kube-system "*approver*) ;; *) echo "Failed TIMEOUT" >"$is/answer" ;; esac ;;
	esac; fi ;;
*"get pod asks-"*) cut -d' ' -f1 "$is/answer" ;;
*" logs asks-"*) cut -d' ' -f2 -s "$is/answer" ;;
--as=*"token node-controller"*) ;;
"--kubeconfig "*old-kubeconfig*) [ ! -f "$is/replaced" ] || { echo "x509: certificate signed by unknown authority" >&2; exit 1; } ;;
--as=*) echo "ValidatingAdmissionPolicy 'closed-system' 'closed-runners' 'closed-tuppr' denied request" >&2; exit 1 ;;
*"get deployment notification-controller"*) echo 10 ;;
"create -f -") echo "denied the request: main declares no such key" >&2; exit 1 ;;
*--dry-run=server*) [ -f "$is/on" ] || { echo "failed calling webhook" >&2; exit 1; } ;;
*"wait secret/tuppr-talosconfig --for=delete"*) [ ! -f "$is/on" ] ;;
*"get secret tuppr-talosconfig"*) [ -f "$is/on" ] ;;
"create configmap tests-passed"*) touch "$is/passed" ;;
"get talosupgrade first"*) echo "Completed: one" ;;
"get kubernetesupgrade kubernetes"*) echo "Completed: all" ;;
*" version -o json") echo '{"serverVersion": {"gitVersion": "v1.37.4"}}' ;;
"get talosupgrade rest"*) if [ -f "$is/cut" ]; then everyone; echo "Completed: two"; elif [ -f "$is/passed" ]; then echo "Upgrading: 1 nodes"; else echo "HealthChecking: Waiting for health checks: tests-passed"; fi ;;
"get talosupgrade"*) echo Pending ;;
"get nodes -l node-role.kubernetes.io/control-plane -o name") printf 'node/of-10.6.0.%s\n' 2 3 4 ;;
"-n tuppr get pods -o json") echo '{"items": [{"metadata": {"name": "tuppr-1", "ownerReferences": [{"kind": "ReplicaSet"}]}, "spec": {"nodeName": "of-10.6.0.2"}, "status": {"containerStatuses": [{"lastState": {}, "state": {"running": {}}}]}}]}' ;;
*"/proxy/stats/summary") echo '{"pods": [{"podRef": {"name": "tuppr-1"}, "memory": {"workingSetBytes": 31457280}}]}' ;;
*"get --raw /metrics") printf 'etcd_request_duration_seconds_sum{operation="get"} 1.5\netcd_request_duration_seconds_count{operation="get"} 300\n' ;;
"get nodes -o json") for machine in 10.6.0.2 10.6.0.3 10.6.0.4 10.6.0.5; do
	printf '{"metadata": {"name": "of-%s"}, "spec": {"unschedulable": %s}, "status": {"conditions": [{"type": "Ready", "status": "True"}], "addresses": [{"address": "%s"}], "nodeInfo": {"kubeletVersion": "v1.37.4", "osImage": "Talos (%s)", "bootID": "%s"}}}' \
		"$machine" "$(cat "$is/$machine.off")" "$machine" "$(cat "$is/$machine")" "$(cat "$is/$machine.started")"
done | jq -s '{items: .}' ;;
esac`,
				"talosctl": cluster + `echo "$*" >>` + calls + "\n" + c.talosctl + `
case "$*" in
"--talosconfig "*" config new "*) ;;
"--talosconfig "*) [ ! -f "$is/replaced" ] || { echo "x509: certificate signed by unknown authority" >&2; exit 1; } ;;
*" rotate-ca "*) echo "  key: aPrivateKey" | tee /dev/stderr; touch "$is/replaced" ;;
"cluster create"*) mkdir -p "$(sed -E 's/.*--state ([^ ]+).*/\1/' <<<"$*")"; touch "$(sed -E 's/.*--talosconfig ([^ ]+).*/\1/' <<<"$*")" ;;
*" kubeconfig "*) touch "${!#}" ;;
*" version --short") echo "Tag: $(cat "$is/$4")" ;;
*"read /proc/cmdline") echo "console=ttyS0 talos.platform=` + platform + ` slab_nomerge" ;;
*"get machineconfig"*) sed -n 's/^  image: \(.*\):v.*/image: \1:` + to + `/p' "$is/named" ;;
esac
case "$*" in "cluster create"*) cp "$(grep -oE '[^@ ]+/installer.yaml' <<<"$*")" "$is/named" ;; esac`,
			})
			stdout, stderr, err := repository(t).Invoke(parsed.Run{Env: []string{"PATH=" + path, "SITE=site0", "TO=" + to}}, "bash", "scripts/tasks/trial/tuppr.sh")
			said := string(stdout) + string(stderr)
			if c.refused == "" && err != nil {
				t.Fatalf("it failed: %v\n%s", err, said)
			}
			if c.refused != "" && (err == nil || !strings.Contains(said, c.refused)) {
				t.Errorf("it did not fail saying %q: %v\n%s", c.refused, err, said)
			}
			if strings.Contains(said, "aPrivateKey") {
				t.Errorf("a private key is in the log:\n%s", said)
			}
			// The machines are gone however it ends.
			if asked, _ := os.ReadFile(calls); !strings.Contains(string(asked), "cluster destroy") {
				t.Errorf("the machines were left standing:\n%s", asked)
			}
		})
	}
}
