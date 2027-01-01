package phases

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"

	"homelab/contractor/config"
	"homelab/contractor/internal/run"
	"homelab/details/applications"
	"homelab/details/flux"
)

// Health waits for the cluster to actually converge, and fails the run if it
// does not.
//
// The first full ignition of this project reported success over a state
// database running two of its three instances. Every phase had done its job:
// the VMs came up, Talos bootstrapped, Flux reconciled, Postgres answered on
// its port and the state migrated into it. Nobody asked whether the cluster
// was healthy, so nobody found out for days.
//
// A port that answers is the weakest evidence available - it is true from the
// moment one instance is up. This phase asks the questions that would have
// caught it: are all the nodes Ready and schedulable, is every per-node
// workload actually running on every node, did everything Flux manages
// reconcile, and does the database have the instances it was asked for.
//
// The per-node question was added after a scale-up. "The machines exist and
// Kubernetes calls them Ready" and "the machines are usable" are different
// claims, and every check here proved only the first: a node can be Ready,
// cordoned, and running nothing at all. DaemonSets are the cheap way to tell
// the difference, because adding a node raises every DaemonSet's desired count
// - so a machine that cannot run the CNI, kube-proxy or the storage
// provisioner shows up here as a shortfall rather than as a mystery weeks
// later. Nothing else in this phase covers them: the Flux check reads
// Kustomizations and HelmReleases, the database check reads CloudNativePG.
//
// It sits before Migrate deliberately. Moving state into a database is the
// point of no return for this run; doing it into a degraded one is how the
// state describing the cluster ends up on a replica that is not there.
func Health(ctx *run.Context) error {
	run.WritePhase("Health", "Wait for the cluster to converge, and refuse to continue if it does not.")

	kubeconfig, cleanup, err := writeKubeconfig(ctx)
	if err != nil {
		return err
	}
	defer cleanup()

	requestFluxReconcile(ctx, kubeconfig, time.Now())

	for _, c := range healthChecks {
		if err := waitFor(ctx, kubeconfig, c.name, c.timeout, c.check); err != nil {
			return err
		}
	}

	run.Ok("cluster is healthy: nodes ready and schedulable, per-node workloads running on every node, the core reconciled, database at full instance count, every etcd member voting")
	reportWork(ctx, kubeconfig)
	return nil
}

// requestFluxReconcile asks every Flux source and consumer to reconcile now,
// which is what `flux reconcile` does: it sets reconcile.fluxcd.io/requestedAt.
//
// Without it, the Flux check below can spend its whole timeout watching a
// failure that no longer applies. Flux reconciles the moment a change merges,
// usually before the converge that the change needs has run. A merge that adds
// a substitution variable and its first use fails on the missing variable,
// then waits out its interval - an hour for the root - and the Secret the
// Cluster phase just wrote does not wake it. That is how #513's converge failed:
// RELEASE_REPOSITORY was written, and the health gate watched the stale
// "variable not set" for fifteen minutes.
//
// Not fatal. On a cluster still being built the CRDs may not exist yet, and
// then there is nothing to ask - the check that follows waits either way.
func requestFluxReconcile(ctx *run.Context, kubeconfig string, now time.Time) {
	stamp := "reconcile.fluxcd.io/requestedAt=" + now.UTC().Format(time.RFC3339Nano)
	for _, kind := range fluxReconcilable {
		if _, err := kubectl(ctx, kubeconfig, "annotate", "--overwrite", "--all", "-A", kind, stamp); err != nil {
			run.Info(fmt.Sprintf("could not ask Flux to reconcile %s yet: %v", kind, err))
		}
	}
}

// Sources first, so a consumer reconciling on the request reads the newest
// artifact rather than the one it already had.
//
// Short names, as checkFlux uses: only Flux defines these kinds here.
var fluxReconcilable = []string{
	"gitrepositories",
	"ocirepositories",
	"helmrepositories",
	"kustomizations",
	"helmreleases",
}

// A check returns nil when healthy, or an error describing what is not.
type healthCheck func(ctx *run.Context, kubeconfig string) error

// The checks, as data rather than as a run of if-statements.
//
// A deleted call in a sequence of near-identical blocks is three green lines
// and a smaller file; a deleted entry here is a list that no longer matches
// what health_checks_test.go says this phase asks. That test is the reason for
// the shape - it is not possible to unit-test the phase itself, because every
// check shells out to kubectl.
var healthChecks = []struct {
	name    string
	timeout time.Duration
	check   healthCheck
}{
	{"nodes", 5 * time.Minute, checkNodes},
	{"Flux reconciliation", 15 * time.Minute, checkFlux},
	{"the state database", 15 * time.Minute, checkDatabase},
	{"per-node workloads", 10 * time.Minute, checkDaemonSets},
	// Last, and with a short timeout relative to the rest. By the time the
	// nodes are Ready and Flux has reconciled, etcd has long since settled -
	// a member that is still a learner minutes later is a defect rather than
	// a cluster still starting. See health_etcd.go for why this is asked at
	// all when data.talos_cluster_health already gates the apply.
	{"etcd membership", 5 * time.Minute, checkEtcd},
}

// rerunAdvice says what to do next, and it has to be true for this run.
//
// It used to promise that the cluster was still running and to re-run from
// Health, and the next lines of the same run tore the cluster down (#579):
// only -keep-on-failure keeps it, so only then is re-running from here
// possible.
func rerunAdvice(ctx *run.Context) string {
	if ctx.KeepOnFailure {
		return fmt.Sprintf(`The cluster and its local state are kept. Look at what is listed
above, then re-run from here:

    ./toolshed/contractor build-site -site %s -from health`, ctx.Site)
	}
	return fmt.Sprintf(`This run now tears the cluster down, so nothing is left orphaned.
To inspect it instead, build again with the cluster kept:

    ./toolshed/contractor build-site -site %s -%s`, ctx.Site, run.KeepOnFailureFlag)
}

// waitFor polls until the check passes or the deadline expires, reporting what
// is still outstanding as it goes. Flux takes minutes on a cold cluster -
// pulling images, establishing CRDs, waiting on its own dependency ordering -
// so the timeouts are generous and the failure, when it comes, names what
// never arrived rather than saying "timed out".
func waitFor(ctx *run.Context, kubeconfig, what string, timeout time.Duration, check healthCheck) error {
	return waitUntil(ctx, kubeconfig, what, timeout, check,
		"This phase refuses to continue rather than migrating state into a degraded\ncluster. "+rerunAdvice(ctx))
}

// waitUntil is waitFor with what to say when the wait is given up on, for a
// wait that is not the health phase's and whose way out is not its.
func waitUntil(ctx *run.Context, kubeconfig, what string, timeout time.Duration, check healthCheck, givenUp string) error {
	run.Info("waiting for " + what + " ...")
	started := time.Now()
	deadline := started.Add(timeout)
	var last error
	var said string
	var saidAt time.Time
	for {
		last = check(ctx, kubeconfig)
		if last == nil {
			run.Ok(what + ": ready")
			return nil
		}

		// Not everything is worth waiting on. A tool that is not installed is
		// not installed on the third attempt either, and retrying it burns the
		// whole timeout and then buries the cause under a message naming the
		// subsystem it never reached. Report it as what it is - the question
		// was not asked - and stop.
		var missing *Unavailable
		if errors.As(last, &missing) {
			return fmt.Errorf(`%s could not be checked: %s is %s.

This is NOT a verdict about the cluster. Nothing was measured, so nothing is
known - the estate may be perfectly well. Install %s where this runs, then
%s`,
				what, missing.Tool, missing.Why, missing.Tool, rerunAdvice(ctx))
		}

		if time.Now().After(deadline) {
			return fmt.Errorf(`%s did not become healthy within %s.

%v

%s`, what, timeout, last, givenUp)
		}
		// Say it when it changes, and once a minute otherwise.
		//
		// This used to print every fifteen seconds whether anything had moved
		// or not, so a wedged phase and a progressing one produced the same
		// wall of identical lines - and neither said how long it had been
		// waiting or when it would give up. The operator's words, watching it:
		// "It doesn't tell me how long but the polling looks identical every
		// increment" (#458).
		if summary := summariseWait(last); summary != said || time.Since(saidAt) >= time.Minute {
			run.Info(fmt.Sprintf("  still waiting (%s of %s): %s",
				time.Since(started).Round(time.Second), timeout, summary))
			said, saidAt = summary, time.Now()
		}

		// Never sleep past the deadline. Waiting fifteen seconds to discover
		// that two remained is fifteen seconds of a metered runner spent
		// learning nothing, and it makes a short timeout behave like a long
		// one.
		pause := 15 * time.Second
		if left := time.Until(deadline); left < pause {
			pause = left
		}
		if pause > 0 {
			time.Sleep(pause)
		}
	}
}

// summariseWait turns a multi-line check failure into one progress line that
// still says which things are outstanding.
//
// It used to print only the first line, which for the Flux check was
// "4 Flux resource(s) not reconciled:" - a colon promising a list that had
// just been cut off. Worse, the count moves in both directions as Flux
// discovers more resources to reconcile, so a run that is progressing normally
// reads as one going backwards. The names are what make that legible.
func summariseWait(err error) string {
	lines := strings.Split(err.Error(), "\n")
	head := strings.TrimSuffix(strings.TrimSpace(lines[0]), ":")

	var items []string
	for _, l := range lines[1:] {
		l = strings.TrimSpace(l)
		// The long-form errors carry an explanation after a blank line; the
		// itemised ones do not. Stop at the first gap either way.
		if l == "" {
			break
		}
		items = append(items, l)
	}
	if len(items) == 0 {
		return head
	}

	// Causes before consequences. Flux reports a Kustomization waiting on an
	// unready dependency in the same list as the thing that is actually
	// failing, and the waiters are usually the majority - so the one item
	// worth reading was the one being cut off. If everything is a waiter,
	// they are all there is to say.
	causes := make([]string, 0, len(items))
	for _, it := range items {
		if !dependencyWaiter.MatchString(it) {
			causes = append(causes, it)
		}
	}
	waiting := len(items) - len(causes)
	if len(causes) == 0 {
		causes, waiting = items, 0
	}

	// Whole items, never a word cut in half: the first few in full, and a
	// count for the rest.
	const show = 3
	shown := causes
	rest := 0
	if len(shown) > show {
		shown, rest = causes[:show], len(causes)-show
	}
	line := head + ": " + strings.Join(shown, "; ")
	if rest > 0 {
		line += fmt.Sprintf(" (+%d more)", rest)
	}
	if waiting > 0 {
		line += fmt.Sprintf(" (+%d waiting on them)", waiting)
	}
	return line
}

// A Flux resource whose only complaint is that something it depends on has
// not finished. It is a consequence of another item in the same list.
var dependencyWaiter = regexp.MustCompile(`dependency '[^']+' is not ready|Source artifact not found`)

// --- the checks -------------------------------------------------------------

func checkNodes(ctx *run.Context, kubeconfig string) error {
	out, err := kubectl(ctx, kubeconfig, "get", "nodes", "-o", "json")
	if err != nil {
		return err
	}
	want, err := expectedNodeCount(ctx)
	if err != nil {
		return err
	}
	// A machine that was renamed joins again under its new name and leaves
	// the node it was behind it: nothing takes a node out of the cluster
	// but being asked to. That one extra node would fail the count below
	// for a cluster with every machine it should have. So what a rename
	// left is removed first - and only that, by the narrowest reading
	// there is of "left by a rename" (formerNames).
	cfg, err := config.LoadRendered(ctx.ConfigRendered)
	if err != nil {
		return err
	}
	net, err := config.ResolveSiteNetwork(cfg, ctx.Site)
	if err != nil {
		return err
	}
	left, err := formerNames(out, net.AllMachineNames())
	if err != nil {
		return err
	}
	if len(left) > 0 {
		run.Info(fmt.Sprintf("removing %d node(s) a renamed machine left behind", len(left)))
		for _, node := range left {
			if _, err := kubectl(ctx, kubeconfig, "delete", "node", node); err != nil {
				return err
			}
		}
		if out, err = kubectl(ctx, kubeconfig, "get", "nodes", "-o", "json"); err != nil {
			return err
		}
	}
	return nodeVerdict(out, want)
}

// formerNodesPause is how long apart the looks for a renamed machine's new
// node are, and formerNodesLooks how many are taken.
var (
	formerNodesPause = 10 * time.Second
	formerNodesLooks = 18
)

// clearFormerNodes removes the node a renamed machine left behind, before
// anything asks whether every node is Ready.
//
// A machine given a new name joins again under it a little after it is
// told, so there is a while in which the cluster has the old node and not
// yet the new. This waits that while out, and only when there is something
// to wait for: a node the config does not name standing at one of the
// site's own addresses. A converge that renamed nothing returns at once. If the new node never
// comes, nothing is removed and the question that follows fails as it would
// have, saying which node is not Ready.
func clearFormerNodes(ctx *run.Context) error {
	cfg, err := config.LoadRendered(ctx.ConfigRendered)
	if err != nil {
		return err
	}
	net, err := config.ResolveSiteNetwork(cfg, ctx.Site)
	if err != nil {
		return err
	}
	kubeconfig, cleanup, err := writeKubeconfig(ctx.In(ctx.Cluster))
	if err != nil {
		return err
	}
	defer cleanup()
	names := net.AllMachineNames()
	for look := 0; look < formerNodesLooks; look++ {
		if look > 0 {
			time.Sleep(formerNodesPause)
		}
		out, err := kubectl(ctx, kubeconfig, "get", "nodes", "-o", "json")
		if err != nil {
			return err
		}
		left, renaming, err := afterARename(out, names, net.AllMachineIPs())
		if err != nil {
			return err
		}
		if len(left) > 0 {
			run.Info(fmt.Sprintf("removing %d node(s) a renamed machine left behind", len(left)))
			for _, node := range left {
				if _, err := kubectl(ctx, kubeconfig, "delete", "node", node); err != nil {
					return err
				}
			}
			return nil
		}
		if renaming == 0 {
			return nil
		}
	}
	return nil
}

// afterARename reads a node list for what a rename leaves: the nodes that
// are a machine's old name, and how many machines are part-way through one -
// a node the config does not name, at one of the site's own addresses, where
// the node the config does name has not joined yet. Only that is waited for.
// A machine that is simply new has no old node, and waiting on it here would
// hold every converge that adds a machine for nothing: whether it is Ready
// is the next question's to ask.
func afterARename(nodes []byte, names, addresses []string) (left []string, renaming int, err error) {
	left, err = formerNames(nodes, names)
	if err != nil {
		return nil, 0, err
	}
	var list map[string]any
	if err := json.Unmarshal(nodes, &list); err != nil {
		return nil, 0, err
	}
	named, ours := map[string]bool{}, map[string]bool{}
	for _, n := range names {
		named[n] = true
	}
	for _, a := range addresses {
		ours[a] = true
	}
	current, unnamed := map[string]bool{}, map[string]bool{}
	items, _ := list["items"].([]any)
	for _, item := range items {
		node, _ := item.(map[string]any)
		metadata, _ := node["metadata"].(map[string]any)
		status, _ := node["status"].(map[string]any)
		name, _ := metadata["name"].(string)
		found, _ := status["addresses"].([]any)
		for _, a := range found {
			address, _ := a.(map[string]any)
			ip, _ := address["address"].(string)
			if address["type"] != "InternalIP" || !ours[ip] {
				continue
			}
			if named[name] {
				current[ip] = true
			} else {
				unnamed[ip] = true
			}
		}
	}
	for ip := range unnamed {
		if !current[ip] {
			renaming++
		}
	}
	return left, renaming, nil
}

// formerNames is every node that is a machine's old name: a node the config
// does not name, at an address where a node the config does name also
// stands.
//
// Both halves are required, and that is what keeps this from being a way to
// delete nodes. A node the config does not name and that shares its address
// with nothing is a machine nobody declared, or one being taken away in
// order, and is not touched: the count that follows says so and stops. Two
// nodes at one address, one of them the name the config gives the machine
// there, can only be that machine before and after it was renamed, and the
// one it no longer answers to is the one that goes.
func formerNames(nodes []byte, names []string) ([]string, error) {
	var list map[string]any
	if err := json.Unmarshal(nodes, &list); err != nil {
		return nil, fmt.Errorf("the node list is not what was asked for: %w", err)
	}
	named := map[string]bool{}
	for _, n := range names {
		named[n] = true
	}
	at := map[string][]string{}
	items, _ := list["items"].([]any)
	for _, item := range items {
		node, _ := item.(map[string]any)
		metadata, _ := node["metadata"].(map[string]any)
		status, _ := node["status"].(map[string]any)
		name, _ := metadata["name"].(string)
		addresses, _ := status["addresses"].([]any)
		for _, a := range addresses {
			address, _ := a.(map[string]any)
			if ip, _ := address["address"].(string); address["type"] == "InternalIP" && name != "" {
				at[ip] = append(at[ip], name)
			}
		}
	}
	var out []string
	for _, here := range at {
		current := false
		for _, n := range here {
			current = current || named[n]
		}
		if !current {
			continue
		}
		for _, n := range here {
			if !named[n] {
				out = append(out, n)
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

// nodeVerdict is every question this phase asks of the node list, in one pure
// function.
//
// Separated from the fetch on purpose. When these lived inline in checkNodes,
// deleting the cordon check broke nothing: the parser it called still had its
// own passing tests, so the assertion could be removed and every test stayed
// green. A pure function that returns the verdict is one a test can hold to
// all three answers at once.
func nodeVerdict(out []byte, want int) error {
	unready, err := notReady(out)
	if err != nil {
		return err
	}
	if len(unready) > 0 {
		return fmt.Errorf("%d node(s) not Ready:\n  %s", len(unready), strings.Join(unready, "\n  "))
	}

	// Counting matters as much as the readiness verdict: three Ready nodes out
	// of a config asking for five is every node healthy and two missing, and
	// "no node is unready" is true in both cases.
	var list struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(out, &list); err != nil {
		return err
	}
	if len(list.Items) != want {
		return fmt.Errorf("%d node(s) joined, expected %d", len(list.Items), want)
	}

	// Ready and unschedulable at the same time is an ordinary state - it is
	// what a cordon produces - and it is invisible to the Ready condition,
	// which stays True throughout. A scale-up that lands two cordoned nodes
	// adds two machines the cluster will never place anything on, and reports
	// five healthy nodes while doing it.
	cordoned, err := unschedulable(out)
	if err != nil {
		return err
	}
	if len(cordoned) > 0 {
		return fmt.Errorf("%d node(s) Ready but not schedulable:\n  %s", len(cordoned), strings.Join(cordoned, "\n  "))
	}
	return nil
}

// checkDaemonSets asks whether every per-node workload is running on every
// node it is wanted on.
//
// This is the closest cheap answer to "is that machine usable". A DaemonSet's
// desiredNumberScheduled is what the scheduler wants after taints, tolerations
// and node selectors are taken into account, so comparing it against
// numberReady is meaningful whatever the DaemonSet targets - and it moves the
// moment a node is added.
//
// On this estate that is `kube-system/kube-flannel` and
// `kube-system/kube-proxy`, both of which read 5 of 5 after the scale-up to
// five nodes - measured, not assumed. The storage provisioner is deliberately
// not in that list: OpenEBS Local PV ships its provisioner as a Deployment
// rather than a DaemonSet, so this check says nothing about whether a new node
// can serve a volume. An earlier version of this comment claimed it did.
//
// A new machine that cannot run the CNI or kube-proxy is a new machine nothing
// can use, which is what makes this the cheap answer worth having. It is not
// the complete one.
func checkDaemonSets(ctx *run.Context, kubeconfig string) error {
	out, err := kubectl(ctx, kubeconfig, "get", "daemonsets", "-A", "-o", "json")
	if err != nil {
		return err
	}
	short, err := daemonSetShortfalls(out)
	if err != nil {
		return err
	}
	if len(short) > 0 {
		return fmt.Errorf("%d per-node workload(s) not running everywhere they are wanted:\n  %s",
			len(short), strings.Join(short, "\n  "))
	}
	return nil
}

func expectedNodeCount(ctx *run.Context) (int, error) {
	cfg, err := config.LoadRendered(ctx.ConfigRendered)
	if err != nil {
		return 0, err
	}
	if _, ok := cfg.Sites[ctx.Site]; !ok {
		return 0, fmt.Errorf("unknown site '%s'", ctx.Site)
	}

	// Every machine class, not just the control plane.
	//
	// This returned ControlPlaneCount, and the comparison at the call site is
	// strict equality, so the first converge to build workers reported
	// "5 node(s) joined, expected 3" and halted a cluster that was entirely
	// healthy. The gate was not wrong to refuse - it is fail-closed and it
	// correctly said the cluster did not match what it had been told to expect.
	// It had simply been told something that stopped being true the moment a
	// second machine class existed.
	//
	// Derived from the resolved network rather than by adding two config
	// fields, so a third class cannot be added without this following.
	net, err := config.ResolveSiteNetwork(cfg, ctx.Site)
	if err != nil {
		return 0, err
	}
	return len(net.AllMachineIPs()), nil
}

// fluxKinds is everything Flux reconciles that the cluster's health waits on:
// the consumers, and the sources they read.
//
// Sources as well as consumers (#579). A GitRepository that cannot fetch shows
// on its Kustomization only as "Source artifact not found", a consequence with
// no cause in it, and the source's own Ready message - which says why it could
// not fetch - was never read. The first build of site0 on its own ranges spent
// fifteen minutes on that line and was torn down knowing nothing more.
const fluxKinds = "kustomizations,helmreleases,gitrepositories,ocirepositories,helmrepositories"

func checkFlux(ctx *run.Context, kubeconfig string) error {
	out, err := kubectl(ctx, kubeconfig, "get", fluxKinds, "-A", "-o", "json")
	if err != nil {
		return err
	}
	core, _, err := coreAndWork(ctx, out)
	if err != nil {
		return err
	}
	unready := notReadyAmong(core)
	if len(unready) > 0 {
		return fmt.Errorf("%d Flux resource(s) not reconciled:\n  %s", len(unready), strings.Join(unready, "\n  "))
	}

	// An empty list is not health. It means the CRDs are installed and Flux
	// has not created anything yet, which reads identically to "everything is
	// fine" if you only count failures.
	// Counted by kind: a source on its own is not a reconciled cluster. And
	// counted among the core: a site's work reconciling is not the site.
	consumers := 0
	for _, it := range core {
		if it.Kind == flux.Kustomization || it.Kind == flux.HelmRelease {
			consumers++
		}
	}
	if consumers == 0 {
		return fmt.Errorf("no Kustomizations or HelmReleases exist yet")
	}
	return nil
}

// coreAndWork splits what Flux reconciles into the core the site is made of
// and the work the site was given (#581).
//
// THE BUILD IS THE CORE. A site is its machines, its network, its GitOps
// source and what the build hands its state to. The applications it runs are
// work assigned to it once it stands, and they held the build up: site0's
// rebuild waited on a game server's release. Work that is not ready is
// reported and is never a gate, so an application that cannot start does not
// halt a build or tear a site down.
//
// Told apart by what the site's own file declares (applications.SiteWork),
// not by what anything is named. Whatever that does not hold is the core, so
// an object nobody declared holds the build rather than slipping past it.
//
// A STEP OF AN UPGRADE IS NEITHER THE CORE'S TO WAIT FOR (flux.Upgrades). What
// ends one is switched on after the converge, so it is reported with the work.
// One that is held has nothing to report.
func coreAndWork(ctx *run.Context, body []byte) (core, work []fluxItem, err error) {
	var list struct {
		Items []fluxItem `json:"items"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, nil, fmt.Errorf("parsing kubectl output: %w", err)
	}
	given, err := applications.SiteWork(ctx.RepoRoot, ctx.Site)
	if err != nil {
		return nil, nil, fmt.Errorf("reading what work %s was given: %w", ctx.Site, err)
	}
	for _, it := range list.Items {
		if it.Kind == flux.Kustomization && it.Metadata.Labels[flux.PartOf] == flux.Upgrades {
			if !it.Spec.Suspend {
				work = append(work, it)
			}
			continue
		}
		if given.Holds(it.Kind, it.Metadata.Namespace, it.Metadata.Name) {
			work = append(work, it)
			continue
		}
		core = append(core, it)
	}
	return core, work, nil
}

// reportWork says, once the core stands, which of the site's work is not
// running yet. It reports and never refuses: nothing here can fail a build.
func reportWork(ctx *run.Context, kubeconfig string) {
	pieces, waiting, err := workWaiting(ctx, kubeconfig)
	switch {
	case err != nil:
		run.Warn("could not ask how the site's work is doing. The core is healthy, and this does not hold the build")
	case pieces == 0:
	case len(waiting) == 0:
		run.Ok("the site's work is running")
	default:
		run.Warn(fmt.Sprintf("%d piece(s) of the site's work are not running yet. The core is healthy, and this does not hold the build:\n      %s", len(waiting), strings.Join(waiting, "\n      ")))
	}
}

// workWaiting is how many pieces of work the site's cluster holds, and which
// of them are not ready.
func workWaiting(ctx *run.Context, kubeconfig string) (pieces int, waiting []string, err error) {
	out, err := kubectl(ctx, kubeconfig, "get", fluxKinds, "-A", "-o", "json")
	if err != nil {
		return 0, nil, err
	}
	_, work, err := coreAndWork(ctx, out)
	if err != nil {
		return 0, nil, err
	}
	return len(work), notReadyAmong(work), nil
}

func checkDatabase(ctx *run.Context, kubeconfig string) error {
	out, err := kubectl(ctx, kubeconfig, "get", "clusters.postgresql.cnpg.io", "-A", "-o", "json")
	if err != nil {
		return err
	}
	ready, want, err := databaseInstances(out)
	if err != nil {
		return err
	}
	if ready != want {
		return fmt.Errorf(`the state database has %d of %d instances ready.

This is the exact failure the first ignition of this project shipped over. A
degraded CloudNativePG cluster still answers on its port, so every other signal
in the run stays green. If an instance is stuck Pending, storage is the usual
reason - check that the OpenEBS hostpath volume actually mounted on every
node`, ready, want)
	}
	return nil
}

// --- parsing ----------------------------------------------------------------

// notReady returns a human-readable line for every item in a Kubernetes list
// whose Ready condition is not True.
//
// An item with no Ready condition counts as not ready. Reading "no verdict" as
// "fine" is how a gate passes before the thing it gates on has begun.
func notReady(body []byte) ([]string, error) {
	var list struct {
		Items []fluxItem `json:"items"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, fmt.Errorf("parsing kubectl output: %w", err)
	}
	return notReadyAmong(list.Items), nil
}

// fluxItem is one object Flux reconciles, as kubectl lists it: what it is,
// and whether it says it is ready.
type fluxItem struct {
	Kind     string `json:"kind"`
	Metadata struct {
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
		Labels    map[string]string
	} `json:"metadata"`
	Spec struct {
		Type    string `json:"type"`
		Suspend bool   `json:"suspend"`
	} `json:"spec"`
	Status struct {
		Conditions []struct {
			Type    string `json:"type"`
			Status  string `json:"status"`
			Message string `json:"message"`
			Reason  string `json:"reason"`
		} `json:"conditions"`
	} `json:"status"`
}

// notReadyAmong names each of these whose Ready condition is not True.
func notReadyAmong(items []fluxItem) []string {
	var out []string
	for _, item := range items {
		// An OCI HelmRepository is never reconciled, by Flux's design: it is
		// only an address the HelmRelease pulls from, so it never gets a Ready
		// condition at all. Waiting for one held site0's build at Health until
		// its timeout while everything it served was installed. Whether the
		// chart could be pulled is its HelmRelease's condition, which is read.
		if item.Kind == flux.HelmRepository && item.Spec.Type == "oci" {
			continue
		}
		name := item.Metadata.Name
		if item.Metadata.Namespace != "" {
			name = item.Metadata.Namespace + "/" + name
		}
		if item.Kind != "" {
			name = item.Kind + " " + name
		}

		found := false
		for _, c := range item.Status.Conditions {
			if c.Type != "Ready" {
				continue
			}
			found = true
			if c.Status != "True" {
				detail := c.Message
				if detail == "" {
					detail = c.Reason
				}
				if detail == "" {
					detail = "not ready"
				}
				out = append(out, name+": "+detail)
			}
		}
		if !found {
			out = append(out, name+": no Ready condition yet")
		}
	}
	return out
}

// unschedulable names every node carrying spec.unschedulable, which is what a
// cordon sets and what nothing else in this phase reads.
func unschedulable(body []byte) ([]string, error) {
	var list struct {
		Items []struct {
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
			Spec struct {
				Unschedulable bool `json:"unschedulable"`
			} `json:"spec"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, fmt.Errorf("parsing kubectl output: %w", err)
	}
	var out []string
	for _, n := range list.Items {
		if n.Spec.Unschedulable {
			out = append(out, n.Metadata.Name+": cordoned, so nothing will be scheduled on it")
		}
	}
	return out, nil
}

// daemonSetShortfalls names every DaemonSet with fewer pods ready than the
// scheduler wants placed.
//
// Absent status fields are zero rather than "as many as we wanted", so a
// DaemonSet whose status has not been written yet reads as a shortfall - which
// is correct, because it has not been shown to be running anywhere. An empty
// list is an error for the same reason the Flux check treats one that way:
// this cluster runs a CNI and a kube-proxy as DaemonSets, so none at all means
// the query was wrong or the cluster is not up, and neither is health.
func daemonSetShortfalls(body []byte) ([]string, error) {
	var list struct {
		Items []struct {
			Metadata struct {
				Name      string `json:"name"`
				Namespace string `json:"namespace"`
			} `json:"metadata"`
			Status struct {
				DesiredNumberScheduled int `json:"desiredNumberScheduled"`
				NumberReady            int `json:"numberReady"`
			} `json:"status"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, fmt.Errorf("parsing kubectl output: %w", err)
	}
	if len(list.Items) == 0 {
		return nil, fmt.Errorf("no DaemonSets exist at all - this cluster runs its CNI and kube-proxy that way, so an empty list is a wrong answer rather than a healthy one")
	}
	var out []string
	for _, d := range list.Items {
		if d.Status.NumberReady < d.Status.DesiredNumberScheduled {
			out = append(out, fmt.Sprintf("%s/%s: %d of %d ready",
				d.Metadata.Namespace, d.Metadata.Name,
				d.Status.NumberReady, d.Status.DesiredNumberScheduled))
		}
	}
	return out, nil
}

// databaseInstances reports how many CloudNativePG instances are ready against
// how many were asked for. Absent status fields are zero, never "as many as we
// wanted", and no Cluster at all is an error rather than a vacuous pass.
func databaseInstances(body []byte) (ready, want int, err error) {
	var list struct {
		Items []struct {
			Spec struct {
				Instances int `json:"instances"`
			} `json:"spec"`
			Status struct {
				ReadyInstances int `json:"readyInstances"`
			} `json:"status"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return 0, 0, fmt.Errorf("parsing kubectl output: %w", err)
	}
	if len(list.Items) == 0 {
		return 0, 0, fmt.Errorf("no CloudNativePG Cluster exists yet - Flux has not created the state database")
	}
	for _, c := range list.Items {
		ready += c.Status.ReadyInstances
		want += c.Spec.Instances
	}
	return ready, want, nil
}

// --- talking to the cluster -------------------------------------------------

// writeKubeconfig materialises the kubeconfig for the lifetime of one phase.
//
// kubectl, unlike the kubernetes and talos providers used everywhere else
// here, cannot authenticate from in-memory values - it needs a file. So this
// is a 0600 file that is removed when the caller is done, never a kubeconfig
// left in the home directory. Sterilize would not catch that one, because it
// is not in the workspace.
func writeKubeconfig(ctx *run.Context) (path string, cleanup func(), err error) {
	return writeAccess(ctx, "kubeconfig")
}

// writeAccess is writeKubeconfig for either of the cluster root's two: the
// output named, in a file of its own until cleanup.
func writeAccess(ctx *run.Context, output string) (path string, cleanup func(), err error) {
	raw, err := run.TofuOutputRaw(ctx, output)
	if err != nil {
		return "", func() {}, fmt.Errorf("could not read the %s output. Has the Cluster phase run? (%w)", output, err)
	}
	f, err := os.CreateTemp("", "ignite-"+output+"-*")
	if err != nil {
		return "", func() {}, err
	}
	path = f.Name()
	cleanup = func() { _ = os.Remove(path) }

	if err := f.Chmod(0o600); err != nil {
		f.Close()
		cleanup()
		return "", func() {}, err
	}
	if _, err := f.WriteString(raw); err != nil {
		f.Close()
		cleanup()
		return "", func() {}, err
	}
	if err := f.Close(); err != nil {
		cleanup()
		return "", func() {}, err
	}
	return path, cleanup, nil
}

func kubectl(ctx *run.Context, kubeconfig string, args ...string) ([]byte, error) {
	out, err := run.CmdOutputEnv(ctx.Dir, []string{"KUBECONFIG=" + kubeconfig}, "kubectl", args...)
	if err != nil {
		return nil, fmt.Errorf("kubectl %s: %w", strings.Join(args, " "), err)
	}
	return []byte(out), nil
}

// WriteKubeconfigTo materialises the kubeconfig at a chosen path, for a human
// who wants to look at the cluster.
//
// Deliberately separate from writeKubeconfig above: that one exists for the
// lifetime of a single check and removes itself. This one persists, which is
// the whole point, and is therefore a workspace file that Sterilize owns.
func WriteKubeconfigTo(ctx *run.Context, dest string) error {
	return writeRenderedCredential(ctx, dest, "kubeconfig", looksLikeKubeconfig)
}

// writeRenderedCredential reads one sensitive tofu output and writes it to
// dest, then removes everything it needed to get there except the file it was
// asked for.
func writeRenderedCredential(
	ctx *run.Context,
	dest string,
	output string,
	looksRight func(string) bool,
) error {
	// Reach the state before reading an output out of it.
	//
	// This used to go straight to `tofu output`, which worked only while a run
	// was in flight. Every other time - which is every time anybody actually
	// wants a credential - Sterilize has already removed backend_pg.tf and
	// tofu's backend record, so there is no state to read.
	//
	// Local state means a run is mid-flight and already holds the
	// authoritative copy, so leave it alone; otherwise the state is where the
	// successful path put it.
	//
	// What already exists is recorded here, and the cleanup below removes only
	// what this call created. Reusing sterilizeTargets wholesale was wrong in
	// one specific and expensive way: that list contains the local state file,
	// which this function never creates and which - by the test three lines
	// above - means another run is mid-flight and holds the authoritative
	// copy. So reading a kubeconfig during a teardown deleted the state that
	// teardown was working from. The read path already knew not to touch it;
	// the cleanup path did not know it existed.
	preexisting := map[string]bool{}
	for _, t := range sterilizeTargets(ctx) {
		if _, err := os.Stat(t); err == nil {
			preexisting[t] = true
		}
	}

	if _, err := os.Stat(ctx.LocalState); err != nil {
		if err := Render(ctx); err != nil {
			return fmt.Errorf("could not render the config, so there is nothing to authenticate with: %w", err)
		}
		if err := TakeOver(ctx); err != nil {
			return err
		}
	}

	raw, err := run.TofuOutputRaw(ctx, output)
	if err != nil {
		return fmt.Errorf("could not read the %s output. Has the Cluster phase run? (%w)", output, err)
	}

	// Anything of the wrong shape means the output was not what was asked for
	// - a diagnostic, an empty backend, a truncated read - and writing it
	// produces a file that fails much later, inside the tool, with an error
	// naming nothing useful.
	if !looksRight(raw) {
		return fmt.Errorf(`the %s output did not come back as a %s.

What arrived was %d byte(s) that do not parse as one. That usually means the
state could not be reached, so tofu answered with something other than the
value asked for. Check that the cluster is up and that this site's state
database is reachable`, output, output, len(raw))
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(dest, []byte(raw), 0o600); err != nil {
		return err
	}
	// Clean up everything this needed except the thing it was asked for.
	// Attaching writes backend_pg.tf and tofu's backend record, and this verb
	// returns before the sterilize a phase sequence would end with. Left
	// behind, that record makes the next `tofu init -backend=false` fail on
	// encrypted state, which breaks `task validate:infrastructure` and the pre-push hook.
	for _, t := range sterilizeTargets(ctx) {
		if t == dest || preexisting[t] {
			continue
		}
		if err := run.RemoveIfExists(t); err != nil {
			return err
		}
	}
	return forgetCredential(ctx)
}

// looksLikeKubeconfig is a shape check, not a parse. It exists to fail here,
// naming the output, rather than three commands later inside kubectl.
func looksLikeKubeconfig(raw string) bool {
	if strings.TrimSpace(raw) == "" {
		return false
	}
	for _, marker := range []string{"apiVersion:", "clusters:", "users:"} {
		if !strings.Contains(raw, marker) {
			return false
		}
	}
	// Control characters are what kubectl actually complains about, and they
	// are the signature of a diagnostic or a partial read reaching this file.
	for _, r := range raw {
		if r < 0x20 && r != '\n' && r != '\r' && r != '\t' {
			return false
		}
	}
	return true
}

// WithKubeconfig runs a command with a kubeconfig that exists only for as long
// as the command does.
//
// The alternative - write the file into the workspace, export KUBECONFIG, and
// remember to clean up - leaves a live credential on disk between uses, and
// invites exactly the shortcut of keeping it around because regenerating it is
// mildly annoying. Transience is the safeguard, so the convenient path is the
// one that keeps it: the file is created with 0600 in the OS temp directory,
// never in the repository, and removed on every exit path including a signal.
//
// It returns the command's exit code so the caller can pass it on, because a
// wrapper that swallows a non-zero exit is a wrapper that hides failures.
func WithKubeconfig(ctx *run.Context, argv []string) (int, error) {
	return withRenderedCredential(ctx, argv, "KUBECONFIG", "kubeconfig", WriteKubeconfigTo)
}

// WithTalosconfig runs a command with a talosconfig that exists only for as
// long as the command does.
//
// The same reasoning as WithKubeconfig and, if anything, a stronger case for
// it. A talosconfig authenticates to Talos rather than to Kubernetes - the
// layer below - where it can read machine configuration and reboot or reset a
// node. It is the more dangerous of the two credentials this estate renders,
// so it gets the handling that never leaves it on a disk.
//
// Unlike kubeconfig there is deliberately no form that writes into the
// workspace and returns. That form exists for kubeconfig because tools expect
// a file and somebody has to be able to export KUBECONFIG; it is also the form
// that leaves a live credential lying around waiting for `task clean-secrets`.
// Nothing needs that here, so the only way to use this credential is to hand
// it a command, and its lifetime is that command's.
//
// It exists because the node is the one place in this estate nobody can see.
// Talos has no shell, so every question about a node's own network - whether
// an interface exists, what the extension is doing - is unanswerable without
// it. The alternative reached for instead was a privileged pod with host
// networking, which Pod Security Admission correctly refused.
func WithTalosconfig(ctx *run.Context, argv []string) (int, error) {
	return withRenderedCredential(ctx, argv, "TALOSCONFIG", "talosconfig", writeTalosconfigTo)
}

// withRenderedCredential runs a command with a rendered credential that exists
// only for as long as the command does.
//
// Shared by both credential verbs because the handling *is* the point and must
// not drift between them: one of the two quietly losing the signal handler,
// the 0600, or the removal is exactly the difference nobody notices until a
// credential is sitting on a disk.
//
// It returns the command's exit code so the caller can pass it on, because a
// wrapper that swallows a non-zero exit hides failures.
func withRenderedCredential(
	ctx *run.Context,
	argv []string,
	envVar string,
	label string,
	write func(*run.Context, string) error,
) (int, error) {
	if len(argv) == 0 {
		return 0, errors.New("no command given after --")
	}

	f, err := os.CreateTemp("", label+"-*")
	if err != nil {
		return 0, fmt.Errorf("creating a temporary %s: %w", label, err)
	}
	path := f.Name()
	// Close before writing through the phase, and remove no matter how this
	// returns - including a panic, which would otherwise strand the file.
	f.Close()
	defer os.Remove(path)
	if err := os.Chmod(path, 0o600); err != nil {
		return 0, fmt.Errorf("restricting the temporary %s: %w", label, err)
	}

	// A signal has to remove it too. Without this, Ctrl-C during a long
	// command leaves the credential behind, which is the exact failure this
	// exists to prevent.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)
	go func() {
		<-sig
		os.Remove(path)
		os.Exit(130)
	}()

	if err := write(ctx, path); err != nil {
		return 0, err
	}

	// proved by TestEveryProgramRunIsNamedByAConstantOrIsTheOperators
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	c := exec.Command(argv[0], argv[1:]...)
	c.Env = append(os.Environ(), envVar+"="+path)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	err = c.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), nil
	}
	if err != nil {
		return 0, fmt.Errorf("running %q: %w", argv[0], err)
	}
	return 0, nil
}

// looksLikeTalosconfig is the same shape check as looksLikeKubeconfig, for the
// other credential. A talosconfig is YAML with a selected context and a map of
// them, and shares none of a kubeconfig's markers.
func looksLikeTalosconfig(raw string) bool {
	if strings.TrimSpace(raw) == "" {
		return false
	}
	for _, marker := range []string{"context:", "contexts:"} {
		if !strings.Contains(raw, marker) {
			return false
		}
	}
	for _, r := range raw {
		if r < 0x20 && r != '\n' && r != '\r' && r != '\t' {
			return false
		}
	}
	return true
}

func writeTalosconfigTo(ctx *run.Context, dest string) error {
	if err := writeRenderedCredential(ctx, dest, "talosconfig", looksLikeTalosconfig); err != nil {
		return err
	}
	raw, err := os.ReadFile(dest)
	if err != nil {
		return fmt.Errorf("re-reading the rendered talosconfig: %w", err)
	}
	return namesNodes(string(raw))
}

// namesNodes refuses a talosconfig that would make the operator supply an
// address the estate already knows.
//
// The Talos provider leaves `nodes` empty unless the configuration sets it, and
// an empty one is not a broken file - it is a working credential on which every
// node-targeted command refuses on first use:
//
//	nodes are not set for the command: please use `--nodes` flag or
//	configuration file to set the nodes to run the command against
//
// That was paid every time for the life of the estate (#235). It is checked
// here rather than trusted to the HCL because this is the moment the credential
// is handed over, and because the failure it prevents is silent: a talosconfig
// missing `nodes` is well-formed, passes every shape check, and only announces
// itself when somebody is mid-diagnostic and least wants the detour.
//
// Refusing rather than warning is the fail-closed choice the estate makes
// everywhere: a credential that cannot answer a question is worse than no
// credential, because it looks like one.
func namesNodes(raw string) error {
	lines := strings.Split(raw, "\n")
	for i, line := range lines {
		field := strings.TrimSpace(line)
		if !strings.HasPrefix(field, "nodes:") {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(field, "nodes:"))
		if rest != "" && rest != "[]" {
			return nil // nodes: [192.0.2.100]
		}
		if rest == "[]" {
			continue // Explicitly empty, and a later context may still name some.
		}
		// A bare `nodes:` opens a block sequence, so the value is on the lines
		// below it and indented further. Anything else - end of file, the next
		// key, a dedent - means the sequence is empty, which reads identically
		// to the inline empty form and is just as useless.
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		for _, next := range lines[i+1:] {
			if strings.TrimSpace(next) == "" {
				continue
			}
			deeper := len(next) - len(strings.TrimLeft(next, " \t"))
			if deeper > indent && strings.HasPrefix(strings.TrimSpace(next), "-") {
				return nil
			}
			break
		}
	}
	return errors.New(
		"the rendered talosconfig names no nodes, so every node-targeted command " +
			"will refuse until one is passed with -n.\n\n" +
			"The estate knows its own node addresses. Set `nodes` on " +
			"data.talos_client_configuration in modules/infrastructure/cluster/talos.tf, " +
			"beside `endpoints`.")
}
