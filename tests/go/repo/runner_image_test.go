package repo

import (
	"homelab/details/deliveries"
	"homelab/tests/parsed"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The workstation and the runner have to agree on what tofu, rclone and the
// rest are. A plan produced by one version and applied by another is a
// difference nobody sees until it matters, and a self-hosted runner is exactly
// where that drift hides - the estate would be provisioned by one toolchain
// and converged by a different one, with nothing reporting a disagreement.
//
// So scripts/versions.env is the only place a version is written, and this
// asserts neither consumer restates one.
func TestVersionsAreDeclaredOnceAndSharedByBoth(t *testing.T) {
	light(t)
	tree := repository(t)

	pins := versionsPinned(t)
	if len(pins) == 0 {
		t.Fatal("versions.env declares nothing, so this test proves nothing")
	}

	// The provisioning script must source the file rather than assign its own.
	script := parsed.Commands(tree.Shell(t, installDependencies))
	sources := slices.ContainsFunc(script, func(c parsed.Command) bool {
		return len(c.Words) > 1 && (c.Words[0] == "source" || c.Words[0] == ".") &&
			slices.ContainsFunc(c.Words[1:], func(w string) bool { return strings.Contains(w, "versions.env") })
	})
	if !sources {
		t.Error("install-dependencies.sh does not source scripts/versions.env; the workstation and the runner can now drift")
	}
	for k, v := range pins {
		if slices.ContainsFunc(script, func(c parsed.Command) bool { _, assigns := c.Assigns[k]; return assigns }) {
			t.Errorf("install-dependencies.sh assigns %s itself instead of taking it from versions.env (which says %s)", k, v)
		}
	}

	// The Dockerfile must take them as build arguments, not hard-code them.
	//
	// RUNNER_VERSION is here because it was not, and that is how the estate
	// stopped working: it sat as an ARG default in the Dockerfile, governed by
	// nothing, until GitHub retired that runner version server-side. Every pod
	// then registered, was refused by the broker, and exited, while the
	// converge job sat queued and no error anywhere named the cause.
	//
	// The mapping is identity for all four now, and the map is kept rather
	// than collapsed because it is the thing that would have to change if a
	// name ever diverged again.
	//
	// It did diverge once. rclone reads every flag from a matching
	// RCLONE_<FLAG> environment variable, and docker exposes build arguments
	// to the RUN that uses them, so an ARG called RCLONE_VERSION was read by
	// rclone as `--version=1.75.0` and every rclone invocation in the build
	// failed on it. The answer then was an alias here. That was half a fix:
	// .github/actions/versions exports the same pins into the job environment,
	// so the name went on breaking rclone everywhere outside the image build
	// until the Backup phase lost five nights to it (#487). The pin itself is
	// RCLONE_DEB_VERSION now, and the namespace is guarded in policy/conftest/rules/rclone_namespace/rclone_namespace.rego.
	argFor := map[string]string{
		"TOFU_VERSION":            "TOFU_VERSION",
		"RCLONE_DEB_VERSION":      "RCLONE_DEB_VERSION",
		"RUNNER_VERSION":          "RUNNER_VERSION",
		deliveries.KubectlVersion: deliveries.KubectlVersion,
	}

	args := map[string][]string{}
	for _, i := range dockerfile(t, runnerImageDockerfile) {
		if i.Cmd == "arg" {
			for _, v := range i.Value {
				name, value, _ := strings.Cut(v, "=")
				args[name] = append(args[name], value)
			}
		}
	}

	for envKey, arg := range argFor {
		if _, ok := pins[envKey]; !ok {
			t.Errorf("versions.env no longer declares %s, but the runner image still expects it", envKey)
			continue
		}
		if !slices.Contains(args[arg], "") {
			t.Errorf("the Dockerfile does not take %s as a bare build argument, so its value is not coming from versions.env", arg)
		}
		if slices.ContainsFunc(args[arg], func(v string) bool { return v != "" }) {
			t.Errorf("the Dockerfile gives %s a default, which is a second place a version is written", arg)
		}
		// The workflow half - that versions.env's value actually reaches the
		// build argument - is the fabricator's pin step, which passes every
		// bare ARG automatically. fabricator_test.go runs it against this
		// Dockerfile.
	}
}

// A program the contractor runs and the image lacks fails at the phase that
// needs it, on the runner, minutes into a converge - which is how the image
// came to exist in the first place.
//
// What it runs is read from its own code, and from every module it is built
// from. It was a list kept by hand here, and the list drifted: the Health
// phase started running talosctl and nobody added it.
//
// What the image has is what it checks for as it is built, so a name in that
// check is a program proved to be there and not a word in an address.
func TestRunnerImageCarriesEveryBinaryTheContractorInvokes(t *testing.T) {
	light(t)
	installs := runs(dockerfile(t, runnerImageDockerfile))
	checked := map[string]bool{}
	for _, m := range checksForPrograms.FindAllStringSubmatch(installs, -1) {
		for _, program := range strings.Fields(m[1]) {
			checked[program] = true
		}
	}
	if len(checked) == 0 {
		t.Fatal("the Dockerfile does not verify its own toolchain before publishing; a missing binary would surface as a failed job instead of a failed build")
	}
	for program, where := range contractorInvokes(t) {
		if !checked[program] {
			t.Errorf("%s runs %q, and the runner image does not check that it has it.\n\n"+
				"Install it in %s and name it in the check that ends the build. If a converge never "+
				"runs it, or something else puts it on the runner, say so in notFromTheRunnerImage.", where, program, runnerImageDockerfile)
		}
	}
}

// checksForPrograms is the image's check of its own programs, with their names.
var checksForPrograms = regexp.MustCompile(`for b in ([^;]+);\s*do\s+command -v "\$b"`)

// runnerImageDockerfile is the estate runner's image.
var runnerImageDockerfile = filepath.ToSlash(filepath.Join(".github", "runner-image", "Dockerfile"))

// notFromTheRunnerImage is what the contractor runs that its image need not
// check for, and why.
var notFromTheRunnerImage = map[string]string{
	"git":              "the runner's own base image has it, and the job's checkout has already run it",
	"go":               "the job sets it up at the version go.mod names, before it builds the contractor",
	"conftest":         "a pull request's plan judges with it, in the checks image; a converge does not",
	"ssh":              "only preparing a hypervisor runs it, which is ignition's and local",
	"ansible-playbook": "only preparing a hypervisor runs it, which is ignition's and local",
	"ping":             "only an ignition asks the gateway; a converge's pod may not send ICMP, and knocks on a node",
	"tailscale":        "the survey runs it, on a member of the overlay, which the runner is not",
	"kwokctl":          "the engineer starts a trial cluster with it; the contractor shares the package and starts none",
}

// contractorInvokes is every program the contractor's code runs that the
// converge's image has to carry, and a place that runs it. A pull request's
// image carries only those its own jobs take
// (TestThePullRequestRunnerCarriesExactlyWhatItsJobsTake).
func contractorInvokes(t *testing.T) map[string]string {
	t.Helper()
	built := repository(t).BuiltFrom(t, "scripts/contractor")
	s := readGoSource(t)
	s.within = func(f *goFunc) bool {
		return !f.isTest() && slices.ContainsFunc(built, func(dir string) bool { return strings.HasPrefix(f.dir+"/", dir+"/") })
	}
	places, failures := s.follow()
	if places == 0 || len(s.programs) == 0 {
		t.Fatalf("read %d place(s) where the contractor runs a program and %d name(s), so nothing was checked", places, len(s.programs))
	}
	for _, f := range failures {
		t.Error(f)
	}
	for program, why := range notFromTheRunnerImage {
		if _, run := s.programs[program]; !run {
			t.Errorf("notFromTheRunnerImage excuses %q (%s), and the contractor does not run it. Take the entry out.", program, why)
		}
		delete(s.programs, program)
	}
	return s.programs
}
