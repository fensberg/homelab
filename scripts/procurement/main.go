// Command procurement deals with deliveries: deciding what this estate takes
// from its suppliers, recording it, and chasing the one order that cannot wait.
//
// On a construction site procurement does not build or install anything. It
// selects and orders material, records exactly what was ordered, and - when
// something is holding the site up - expedites it. Security checks what
// arrives against that record at the gate; procurement never checks its own
// work.
//
//	order                  write scripts/deliveries.lock from the declared
//	                       versions: every delivery pinned by version and hash
//	render-image-digests   write each image a chart ships beside the chart, by
//	                       version and fingerprint
//	trials                 which updates to try alone against a check that failed
//	set-aside              what Renovate is told, once the trials have ended
//	vulnerabilities        what has been announced against a version here, and
//	                       which fix Renovate is told to propose
//	locked-fixes           which fixes of what only the npm lock names do not
//	                       wait the week
//	python-packages        which newer Python packages every tool can do with,
//	                       as Renovate is told
//	expedite-upstreams     which applications declare an upstream to be kept on
//	expedite-check         has a supplier published anything? one HTTPS call, no key
//	expedite-release-due   is it the hour when taking delivery disturbs nobody?
//	deliver                move an application's pin in a site's file to a new release
//
// THE BYPASS BELONGS TO THE DUTY, NOT THE ROLE. Expediting is the one duty here
// that holds elevated permission: its GitHub App may merge its own delivery
// without a review, bounded by `superintendent enforce-standing-order`. That
// permission lives in .github/workflows/expedite.yml and its credential, and
// the expedite-* prefix is what names the duty in every verb that serves it.
// Ordering holds no permission at all - it writes a file somebody commits
// through an ordinary review - and tests/go/repo refuses any workflow that runs
// `order`, and any expedite workflow that runs a verb outside its duty. More
// duties widen the role's scope, never its power (#416).
//
// EXPEDITING WHAT AN APPLICATION IS BUILT FROM. This program knows no
// application: each one that wants to be kept on its supplier's build
// declares its upstream in its own directory, and expedite-upstreams lists
// them. The heavy half - downloading two gigabytes of
// game files, building the image and pushing it - stays in the workflow,
// because it is docker's job rather than this program's. What matters is that
// it only runs when expedite-check says there is something to collect, instead
// of every fifteen minutes on the chance that there is.
//
// WHY EXPEDITE-CHECK IS NOT AUTHORITATIVE. Steam has no cheap first-party way
// to ask for a dedicated server's build id: ISteamApps/UpToDateCheck refuses
// every dedicated-server appid, and the server
// appid's news feed carries press articles rather than Valve's own posts. What
// does work is the CLIENT appid's announcement feed, which is where Valve posts
// "Hotfix 1.0.10 & 1.0.12" - the patches that strand players.
//
// So this is a doorbell, not a receipt. It says "go and look properly", and the
// workflow then asks SteamCMD for the real build id and compares it with what
// is pinned. A missed announcement must therefore never be the only reason the
// estate believes it is current, which is why the workflow also takes an
// authoritative pass once a day whatever this says.
//
// This program was the expediter until #416, when ordering joined it and the
// role got the name that covers both.
package main

import (
	"fmt"
	"os"

	"homelab/details/deliveries"
)

type verb struct {
	name string
	what string
	run  func(args []string) int
}

func verbs() []verb {
	return []verb{
		{deliveries.OrderVerb, "write scripts/deliveries.lock: every delivery pinned by version and hash", order},
		{deliveries.ImageDigestsVerb, "write the version and fingerprint of each image a file's charts ship", renderImageDigests},
		{"trials", "list each update to try alone against a check the shared pull request failed", trialsVerb},
		{"vulnerabilities", "write Renovate's rules that propose the fix of every announced vulnerability", vulnerabilitiesVerb},
		{"locked-fixes", "list the fixes of what the npm lock holds, for pnpm to take without the week", lockedFixesVerb},
		{"python-packages", "write Renovate's rules that propose the newer Python packages every tool can do with", pythonPackagesVerb},
		{"set-aside", "write Renovate's rules that part a refused update from the rest", setAsideVerb},
		{"expedite-upstreams", "list every application that declares an upstream to be kept on", expediteUpstreams},
		{"expedite-check", "ask whether a supplier has published anything worth collecting", expediteCheck},
		{"expedite-release-due", "say whether now is the hour an expedited delivery may disturb the site", expediteReleaseDue},
		{"deliver", "move an application's pin in one site's file to the release just published", deliver},
		{"deliver-platform", "move every site's line to the release of the platform just published", deliverPlatform},
	}
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	for _, v := range verbs() {
		if v.name == os.Args[1] {
			os.Exit(v.run(os.Args[2:]))
		}
	}
	fmt.Fprintf(os.Stderr, "procurement: no such verb %q\n\n", os.Args[1])
	usage()
	os.Exit(2)
}

func usage() {
	fmt.Fprint(os.Stderr, "procurement orders what the estate takes delivery of, and expedites what its applications are built from.\n\nusage: procurement <verb> [flags]\n\nverbs:\n")
	for _, v := range verbs() {
		fmt.Fprintf(os.Stderr, "  %-21s %s\n", v.name, v.what)
	}
	fmt.Fprintln(os.Stderr, "\nRun 'procurement <verb> -h' for the flags a verb accepts.")
}
