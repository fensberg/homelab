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

// The trial of Tuppr says no when an upgrade goes as a site could not bear
// (#1520): a machine touched while Tuppr is off, with a database a copy short or
// before our tests have passed, one that started as something else or was left
// without work, a step given before the one before it, a configuration that a
// converge would put back, and a key that stays.
//
// Tuppr, Flux, the machines and the cluster are stand-ins. The files are this
// repository's own, read as the release's.
func TestTheTrialOfTupprRefusesWhatASiteCouldNotBear(t *testing.T) {
	light(t)
	const image, to = "the image that was ordered", "v9.9.9"
	const theRelease = "#!/bin/bash\nexec talosctl \"$@\""
	hash := func(of string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(of))) }
	from := pinned(t, deliveries.TalosVersion)
	variant, _ := repository(t).LocalIn(t, "modules/infrastructure/machine-image", "image_variant").Expr.Value(nil)
	platform, _, _ := strings.Cut(variant.AsString(), "-")
	// What a stand-in says in place of what a well cluster does.
	order := func(name, says string) string {
		return `case "$*" in "get ` + name + ` -o json") ` + says + ` ;; esac`
	}
	nodes := func(does string) string { return `case "$*" in "get nodes -o json") ` + does + ` ;; esac` }
	const one, rest, then = "talosupgrades/first-machine", "talosupgrades/other-machines", "kubernetesupgrades/kubernetes"
	said := func(version, what string) string {
		return `{ tell ` + version + ` "` + what + `"; exit; }`
	}

	for name, c := range map[string]struct {
		kubectl  string // what kubectl does before what a well cluster does
		talosctl string // and talosctl
		refused  string // what it says when it fails; empty, it passes
	}{
		"it all goes as it should":             {"", "", ""},
		"Tuppr is installed switched on":       {`case "$*" in *"get deployment tuppr"*) echo 1; exit ;; esac`, "", "installed switched on"},
		"Flux switches it off again":           {`case "$*" in *"get deployment tuppr"*) echo 0; exit ;; esac`, "", "Flux switched Tuppr off"},
		"Flux gives no order":                  {order(one, "exit 1"), "", "Flux did not order " + one},
		"a machine moves while it is off":      {nodes(`[ -f "$is/on" ] || [ ! -f "$is/talos" ] || echo again >"$is/10.6.0.4.started"`), "", "Tuppr is off, and a machine was touched"},
		"every step is given at once":          {`case "$*" in "get ` + rest + `") exit ;; esac`, "", "ordered before the first is done"},
		"what is there already is moved":       {nodes(`[ ! -s "$is/rest.done" ] || echo again >"$is/10.6.0.4.started"`), "", "every machine runs what was ordered, and one was touched"},
		"the database is not looked at":        {`echo 2 >"$is/database"`, "", "never came to wait for the database"},
		"it goes on with a copy short":         {nodes(`[ "$(cat "$is/database")" = 2 ] || [ ! -f "$is/on" ] || { [ ! -f "$is/late" ] || echo again >"$is/10.6.0.4.started"; touch "$is/late"; }`), "", "a database has a copy short, and a machine was touched"},
		"the first is taken back":              {`case "$*" in *"scale deployment/tuppr --replicas=1") [ "$(cat "$is/one.done")" != ` + to + ` ] || [ -f "$is/passed-` + to + `" ] || echo back >"$is/10.6.0.5.started" ;; esac`, "", "our tests have not passed, and a machine was touched"},
		"the rest go before the tests passed":  {nodes(`[ "$(cat "$is/one.done")" != ` + to + ` ] || [ -f "$is/passed-` + to + `" ] || { [ ! -f "$is/late" ] || echo again >"$is/10.6.0.4.started"; touch "$is/late"; }`), "", "our tests have not passed, and a machine was touched"},
		"the rest are ordered too early":       {order(rest, `[ "$(cat "$is/one.done")" != `+to+` ] || `+said(to, "Pending: soon")), "", "the rest are ordered before our tests passed"},
		"the first never finishes":             {order(one, `[ "$(cat "$is/talos")" != `+to+` ] || [ "$(cat "$is/database")" = 1 ] || `+said(to, "Rebooting: one")), "", one + " was not done in 20 minutes"},
		"Tuppr gives up on the first":          {order(one, `[ "$(cat "$is/talos")" != `+to+` ] || [ "$(cat "$is/database")" = 1 ] || `+said(to, "Failed: one")), "", "Tuppr gave up on " + one},
		"Kubernetes is away for a while":       {order(rest, `[ -f "$is/back" ] || { touch "$is/back"; exit 1; }`), "", ""},
		"nothing was cut off":                  {order(rest, `[ ! -f "$is/passed-`+to+`" ] || `+said(to, "Completed: all")), "", "nothing was cut off"},
		"a machine is lost halfway":            {nodes(`[ ! -f "$is/cut" ] || { echo '{"items": [{"metadata": {"name": "it"}, "spec": {}, "status": {"conditions": [{"type": "Ready", "status": "False"}], "nodeInfo": {}}}]}'; exit; }`), "", "did not come to rest"},
		"a machine is neither one halfway":     {"", `case "$*" in *" version --short") [ ! -f "$is/cut" ] || { echo "Tag: v0.0.1"; exit; } ;; esac`, "runs neither"},
		"a machine is left without work":       {nodes(`[ "$(cat "$is/rest.done")" != ` + to + ` ] || echo true >"$is/10.6.0.3.off"`), "", "was left without work"},
		"the installer was another platform's": {"", `case "$*" in *"read /proc/cmdline") echo "talos.platform=other"; exit ;; esac`, "started as something else"},
		"the configuration names another":      {"", `case "$*" in *"get machineconfig"*) echo "image: factory.talos.dev/other:` + to + `"; exit ;; esac`, "would each undo the other"},
		"Kubernetes is never done":             {order(then, `[ "$(cat "$is/rest.done")" != `+to+` ] || `+said("v1.37.4", "Failed: no such image")), "", "Tuppr gave up on " + then},
		"an API server stays where it was":     {`case "$*" in *"10.6.0.4:6443 version -o json") echo '{"serverVersion": {"gitVersion": "v1.0.0"}}'; exit ;; esac`, "", "the API server of 10.6.0.4 is not"},
		"Kubernetes goes while the rest wait":  {nodes(`has one.done ` + to + ` && [ ! -f "$is/passed-` + to + `" ] && echo v1.37.4 >"$is/then.done"`), "", "Kubernetes moved before its turn"},
		"Kubernetes goes among the machines":   {nodes(`[ -f "$is/cut" ] && echo v1.37.4 >"$is/then.done"`), "", "Kubernetes moved before its turn"},
		"Kubernetes goes just before the end":  {order(rest, `[ -f "$is/cut" ] && [ -f "$is/on" ] && echo v1.37.4 >"$is/then.done"`), "", "Kubernetes moved before its turn"},
		"a machine restarts for Kubernetes":    {nodes(`[ "$(cat "$is/then.done")" != v1.37.4 ] || echo thrice >"$is/10.6.0.4.started"`), "", "a machine started again"},
		"Flux does not say it is done":         {`case "$*" in *"/upgrade-kubernetes --for=condition=Ready"*) exit 1 ;; esac`, "", "Flux does not say that upgrade-kubernetes is done"},
		"its key stays when it is done":        {`case "$*" in *"wait secret/tuppr-talosconfig --for=delete"*) echo "timed out waiting" >&2; exit 1 ;; esac`, "", "has its key with nothing to do"},
		"Tuppr is not on a control plane":      {`case "$*" in *"-n tuppr get pods -o json") echo '{"items": [{"metadata": {"name": "tuppr-1"}, "spec": {"nodeName": "of-10.6.0.5"}}]}'; exit ;; esac`, "", "on a machine that is no control plane"},
		"a job of its uses too much memory":    {`case "$*" in *"-n tuppr get pods -o json") echo '{"items": [{"metadata": {"name": "tuppr-1"}, "spec": {"nodeName": "of-10.6.0.2"}, "status": {"containerStatuses": [{"lastState": {"terminated": {"reason": "OOMKilled"}}}]}}]}'; exit ;; esac`, "", "stopped for using too much memory"},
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
			for _, empty := range []string{"one.done", "rest.done", "database"} {
				if err := os.WriteFile(filepath.Join(is, empty), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(is, "then.done"), []byte("v"+pinned(t, deliveries.KubernetesVersion)+"\n"), 0o600); err != nil {
				t.Fatal(err)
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
				"sudo": `exec "$@"`,
				"kubectl": cluster + `tell() {
	local seen=1
	[ "$2" != unseen ] || seen=0
	jq -n --arg v "$1" --argjson seen "$seen" --arg phase "${2%%: *}" --arg message "${2#*: }" \
		'{metadata: {generation: 1}, spec: {talos: {version: $v}}, status: {observedGeneration: $seen, phase: $phase, message: $message}}'
}
has() { [ "$(cat "$is/$1")" = "$2" ]; }
` + c.kubectl + `
talos="$(cat "$is/talos" 2>/dev/null)" on=false
[ ! -f "$is/on" ] || on=true
case "$*" in
"apply -f -")
	given="$(cat)"
	value() { sed -nE "s/^ +$1: (.*)/\\1/p" <<<"$given" | head -n 1; }
	ready="$(value readyInstances)"
	[ -z "$ready" ] || echo "$ready" >"$is/database"
	[ -z "$(value TALOS_VERSION)" ] || { value TALOS_VERSION >"$is/talos"; value KUBERNETES_VERSION >"$is/kubernetes"; } ;;
*"create configmap tests-passed-"*) touch "$is/passed-${!##tests-passed-}" ;;
*"scale deployment/tuppr --replicas=1") touch "$is/on" ;;
*"scale deployment/tuppr --replicas=0") rm -f "$is/on"; [ ! -f "$is/moving" ] || touch "$is/cut" ;;
*"get deployment tuppr"*) if $on; then echo 1; else echo 0; fi ;;
"get ` + one + ` -o json")
	if has one.done "$talos"; then tell "$talos" "Completed: one"
	elif ! $on; then tell "$talos" unseen
	elif ! has database 2; then tell "$talos" "HealthChecking: waiting for the database"
	else
		has 10.6.0.5 "$talos" || { echo "$talos" >"$is/10.6.0.5"; echo again >"$is/10.6.0.5.started"; }
		echo "$talos" >"$is/one.done"
		tell "$talos" "Completed: one"
	fi ;;
"get ` + rest + `") [ -s "$is/rest.done" ] ;;
"get ` + rest + ` -o json")
	if ! has one.done "$talos" || [ ! -f "$is/passed-$talos" ]; then tell "$(cat "$is/rest.done")" "Completed: all"
	elif has 10.6.0.2 "$talos" || [ -f "$is/cut" ]; then
		has 10.6.0.2 "$talos" || everyone
		echo "$talos" >"$is/rest.done"
		tell "$talos" "Completed: all"
	else touch "$is/moving"; tell "$talos" "Upgrading: 1 nodes"; fi ;;
"get ` + then + ` -o json")
	if has rest.done "$talos"; then sed 's/^/v/' "$is/kubernetes" >"$is/then.done"; tell "$(cat "$is/then.done")" "Completed: all"; else tell v0.0.0 unseen; fi ;;
*" version -o json") echo '{"serverVersion": {"gitVersion": "v1.37.4"}}' ;;
"get nodes -l node-role.kubernetes.io/control-plane -o name") printf 'node/of-10.6.0.%s\n' 2 3 4 ;;
"-n tuppr get pods -o json") echo '{"items": [{"metadata": {"name": "tuppr-1", "ownerReferences": [{"kind": "ReplicaSet"}]}, "spec": {"nodeName": "of-10.6.0.2"}, "status": {"containerStatuses": [{"lastState": {}, "state": {"running": {}}}]}}]}' ;;
*"/proxy/stats/summary") echo '{"pods": [{"podRef": {"name": "tuppr-1"}, "memory": {"workingSetBytes": 31457280}}]}' ;;
"get nodes -o json") kubelet="$(cat "$is/then.done")"; for machine in 10.6.0.2 10.6.0.3 10.6.0.4 10.6.0.5; do
	printf '{"metadata": {"name": "of-%s"}, "spec": {"unschedulable": %s}, "status": {"conditions": [{"type": "Ready", "status": "True"}], "addresses": [{"address": "%s"}], "nodeInfo": {"kubeletVersion": "%s", "osImage": "Talos (%s)", "bootID": "%s"}}}' \
		"$machine" "$(cat "$is/$machine.off")" "$machine" "$kubelet" "$(cat "$is/$machine")" "$(cat "$is/$machine.started")"
done | jq -s '{items: .}' ;;
esac`,
				"talosctl": cluster + `echo "$*" >>` + calls + "\n" + c.talosctl + `
case "$*" in
"cluster create"*) mkdir -p "$(sed -E 's/.*--state ([^ ]+).*/\1/' <<<"$*")"; touch "$(sed -E 's/.*--talosconfig ([^ ]+).*/\1/' <<<"$*")" ;;
*" kubeconfig "*) touch "${!#}" ;;
*" version --short") echo "Tag: $(cat "$is/$4")" ;;
*"read /proc/cmdline") echo "console=ttyS0 talos.platform=` + platform + ` slab_nomerge" ;;
*"get machineconfig"*) sed -n 's/^  image: \(.*\):v.*/image: \1:` + to + `/p' "$is/named" ;;
esac
case "$*" in "cluster create"*) cp "$(grep -oE '[^@ ]+/installer.yaml' <<<"$*")" "$is/named" ;; esac`,
			})
			stdout, stderr, err := repository(t).Invoke(parsed.Run{Env: []string{"PATH=" + path, "SITE=site0", "TO=" + to}}, "bash", "scripts/tasks/trial/tuppr.sh")
			out := string(stdout) + string(stderr)
			if c.refused == "" && err != nil {
				t.Fatalf("it failed: %v\n%s", err, out)
			}
			if c.refused != "" && (err == nil || !strings.Contains(out, c.refused)) {
				t.Errorf("it did not fail saying %q: %v\n%s", c.refused, err, out)
			}
			// The machines are gone however it ends.
			if asked, _ := os.ReadFile(calls); !strings.Contains(string(asked), "cluster destroy") {
				t.Errorf("the machines were left standing:\n%s", asked)
			}
		})
	}
}
