package repo

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"homelab/details/deliveries"
	"homelab/details/flux"
	"homelab/tests/parsed"
)

// Renovate says a problem in its log and carries on, and one that read
// nothing proposes nothing and passes. Either way a version stops moving with
// nobody told, so task update:versions fails for both - and for a run that
// left no word of what it did. A version it looked for and did not find is
// written beside that version alone, and counts as a problem. A commit GitHub refused is in its debug log and
// not in its report, so that is read too. A lock that waits for a package to
// be a week old is our own rule holding, so it is said and passes, unless
// anything else is wrong with it, or the package is one main holds: the pnpm
// it runs is told those do not wait, nor what mends a flaw in one, and no
// other. Its token is in no command line, where any
// process on the machine could read it.
//
// uv is told the same by day, for the packages the Python tools bring, and is
// the one the lock delivers. With its lock unread, nothing is told and nothing
// runs: uv would move back what main holds.
//
// It is told of every fix for a vulnerability, from a reading of the checkout
// with no network, of a tool that goes back to an older version, and of the
// versions left out. A fix or a way back it then does not propose fails the
// run. So does a place that could not be asked, though not before Renovate has
// run on what the others said.
//
// It is told which pnpm its image has, for the lock made again and nothing
// else, or it says for ever that such a lock waits. An image that does not say
// is not taken for one that holds to the week.
//
// The program it lets Renovate run reads YAML by running scripts/drafter from
// the source it was built beside, so that has to be in the image where it is
// here, and not to be written.
//
// Run as shipped, with a docker that leaves the report it is told to.
func TestARunOfRenovateThatHadAProblemFails(t *testing.T) {
	light(t)
	const token = "a-token-of-this-test"
	const read = `"packageFiles":{"flux":[{"deps":[{"depName":"a"},{"depName":"b"}]}]}`
	const ran = `{"problems":[],"repositories":{"o/r":{"problems":[],"packageFiles":{"flux":[{"deps":[{"depName":"a","updates":[{"newVersion":"1.3.0","branchName":"renovate/a"},{"newVersion":"v1.2.0","branchName":"renovate/a"}]},{"depName":"b"}]}]}}}}`
	fix := func(name string) string {
		return `[{"description":"` + name + ` has a hole","matchDepNames":["` + name + `"],"isVulnerabilityAlert":true,"force":{"allowedVersions":"/^v?(?:1\\.2\\.0)$/"}}]`
	}
	back := func(name string) string {
		return `[{"description":"` + name + ` has a hole","matchDepNames":["` + name + `"],"force":{"rollbackPrs":true,"extractVersion":"^v?(?<version>1\\.2\\.0)$"}}]`
	}
	const quiet = `{"level":20,"branchName":"renovate/tools","msg":"1 file(s) to commit"}`
	const tooYoung = `{"fileName":"pnpm-lock.yaml","stderr":"none old enough: ` + "`a@2`" + `\n\nError: ERR_PNPM_NO_MATURE_MATCHING_VERSION\n"}`
	var locked struct {
		Packages map[string]any `yaml:"packages"`
	}
	repository(t).YAMLInto(t, deliveries.NodeLockPath, &locked)
	held := slices.Sorted(maps.Keys(locked.Packages))
	if len(held) < 2 {
		t.Fatalf("%s holds %v, so this read the wrong thing", deliveries.NodeLockPath, held)
	}
	compiler, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	// As Renovate writes one: its settings beside what went wrong.
	const unread = `{"level":40,"msg":"getChangeLogJSON error","branch":"renovate/tools","config":{"mode":"a-setting"},"err":{"message":"external-host-error","err":{"message":"Request failed with status code 504"}}}`
	// Renovate's own words, as run 52446484461 wrote them (2026-12-29).
	undated := func(branch string) string {
		return `{"problems":[],"repositories":{"o/r":{"problems":[{"level":40,"msg":"Some upgrade(s) did not have a releaseTimestamp, but as we're running with minimumReleaseAgeBehaviour=timestamp-optional, proceeding. See debug logs for more information","branch":"` + branch + `"}],` + read + `}}}`
	}
	const unbuilt = "a pull request that cannot be asked"
	const unlabelled = "a label that cannot be asked after"
	const unkept = "an issue that cannot be kept"
	const parted = "an update that left a pull request"
	const unparted = "an update that stays where it left"
	const unasked = "what a branch holds cannot be asked"
	const unaskedAfter = "what was written cannot be asked"
	const undecided = "a run that decides nothing"
	holdsB := strings.Replace(ran, `{"flux":[`, `{"flux":[{"packageFile":"f","deps":[{"depName":"b","updates":[{"newValue":"2","branchName":"renovate/tools"}]}]},`, 1)
	const noAdvisories = "npm's advisories out of reach"
	const noPythonAdvisories = "PyPI's advisories out of reach"
	const noKinds = "a Renovate that reads no need"
	const noPythonLock = "uv's lock unread"
	const noPnpm = "an image that does not say which pnpm it has"
	uvs := fmt.Sprintf("%x  -\n", sha256.Sum256([]byte(strings.Join(repository(t).DeliveriesLock(t)["fetch:uv"].Lines, "\n")+"\n")))
	young := func(under string) string {
		return `{"level":40,"msg":"a lock was not written","branch":"renovate/npm","` + under + `":[` + tooYoung + `]}`
	}
	for name, c := range map[string]struct {
		report string
		log    string
		exit   string
		passes bool
		says   string
		fixes  string
	}{
		"nothing wrong":         {`{"problems":[],"repositories":{"o/r":{"problems":[],` + read + `}}}`, quiet, "0", true, "read 2 dependencies", "[]"},
		"a problem in the repo": {`{"problems":[],"repositories":{"o/r":{"problems":[{"level":40,"msg":"artifactErrors"}],` + read + `}}}`, quiet, "0", false, "artifactErrors", "[]"},
		"release notes out of reach": {`{"problems":[],"repositories":{"o/r":{"problems":[` + unread + `,` + unread + `],` + read + `}}}`,
			quiet, "0", true, "::notice title=Release notes missing::getChangeLogJSON error (renovate/tools): Request failed with status code 504; external-host-error (2 times)\n", "[]"},
		"a lock with no date":         {undated("renovate/lock-file-maintenance-python-packages"), quiet, "0", true, "read 2 dependencies", "[]"},
		"another update with no date": {undated("renovate/tools"), quiet, "0", false, "::error::Renovate: Some upgrade(s) did not have a releaseTimestamp", "[]"},
		"a problem twice": {`{"problems":[],"repositories":{"o/r":{"problems":[` + strings.ReplaceAll(unread+`,`+unread, "getChangeLogJSON error", "a lookup failed") + `],` + read + `}}}`,
			quiet, "0", false, "a lookup failed (renovate/tools): Request failed with status code 504; external-host-error (2 times)\n", "[]"},
		unbuilt:               {ran, quiet, "0", false, "so one may be left without", "[]"},
		parted:                {holdsB, quiet, "0", true, "#7 holds what it is not meant to: a 2 in f", "[]"},
		unparted:              {holdsB, quiet, "0", false, "could let in an update nobody was told of", "[]"},
		unasked:               {holdsB, quiet, "0", false, "could not be asked, so nothing was written", "[]"},
		unaskedAfter:          {holdsB, quiet, "0", false, "could let in an update nobody was told of", "[]"},
		undecided:             {ran, quiet, "0", false, "no report of what it would propose, so nothing was written", "[]"},
		unkept:                {ran, quiet, "0", false, "one may say what is no longer so", "[]"},
		unlabelled:            {ran, quiet, "0", false, "a critical one may look like any other", "[]"},
		"a package too young": {`{"problems":[],"repositories":{"o/r":{"problems":[` + young("artifactErrors") + `,` + young("errors") + `],` + read + `}}}`, quiet, "0", true, "::notice title=Waiting out the week::renovate/npm: none old enough: ", "[]"},
		"too young and broken": {`{"problems":[],"repositories":{"o/r":{"problems":[{"level":40,"msg":"artifactErrors","branch":"renovate/npm","artifactErrors":[` + tooYoung + `,{"stderr":"no such registry"}]}],` + read + `}}}`,
			quiet, "0", false, "no such registry", "[]"},
		"held back for what main holds": {`{"problems":[],"repositories":{"o/r":{"problems":[{"level":40,"msg":"artifactErrors","branch":"renovate/npm","artifactErrors":[{"stderr":"Error: ERR_PNPM_NO_MATURE_MATCHING_VERSION\n  ` + held[0] + ` was published at noon"}]}],` + read + `}}}`,
			quiet, "0", false, "::error::Renovate: artifactErrors", "[]"},
		"a problem before any": {`{"problems":[{"level":40,"msg":"no access"}],"repositories":{}}`, quiet, "0", false, "no access", "[]"},
		"a version not found": {`{"problems":[],"repositories":{"o/r":{"problems":[],"packageFiles":{"flux":[{"packageFile":"a.yaml","deps":[{"depName":"a","warnings":[{"topic":"a","message":"no-result"}]}]}]}}}}`,
			quiet, "0", false, "a.yaml: a: no-result", "[]"},
		"a run that read nothing":  {`{"problems":[],"repositories":{"o/r":{"problems":[],"packageFiles":{}}}}`, quiet, "0", false, "read no dependency", "[]"},
		"a run with no report":     {"", quiet, "0", false, "wrote no report", "[]"},
		"a run that failed itself": {`{"problems":[],"repositories":{"o/r":{"problems":[],` + read + `}}}`, quiet, "3", false, "", "[]"},
		"a commit GitHub refused": {`{"problems":[],"repositories":{"o/r":{"problems":[],` + read + `}}}`,
			quiet + "\n" + `{"level":20,"branchName":"renovate/tools","err":{"message":"a rule says no"},"msg":"Platform-native commit: unknown error"}`, "0", false, "renovate/tools: a rule says no", "[]"},
		"something that needs more than we run": {strings.Replace(ran, `"depName":"a",`, `"depName":"a","datasource":"pypi","currentVersion":"v1.9.0",`, 1),
			`{"level":20,"packageName":"a","msg":"Filtered out 3 non-matching releases out of 9 total for a due to constraintsFiltering=strict: v1.8.0, v1.10.0, 1.11.0b1, v2.0.0-rc.1"}`, "0", true, "Left out for needing more than we run: a v1.10.0\n", "[]"},
		"nothing newer needs more": {strings.Replace(ran, `"depName":"a",`, `"depName":"a","currentVersion":"v1.9.0",`, 1),
			`{"level":20,"packageName":"a","msg":"Filtered out 1 non-matching releases out of 9 total for a due to constraintsFiltering=strict: v1.8.0"}`, "0", true, "nothing newer than ours needs more than we run", "[]"},
		noKinds:                        {ran, quiet, "0", false, "Which needs Renovate reads was not found", ""},
		"a run with no debug log":      {`{"problems":[],"repositories":{"o/r":{"problems":[],` + read + `}}}`, "", "0", false, "wrote no debug log", "[]"},
		"a fix it proposes":            {ran, quiet, "0", true, "read 2 dependencies", fix("a")},
		"a fix it does not propose":    {ran, quiet, "0", false, "Renovate did not propose what it was told to for b: b has a hole", fix("b")},
		"a way back it proposes":       {ran, quiet, "0", true, "read 2 dependencies", back("a")},
		"a way back it does not take":  {ran, quiet, "0", false, "Renovate did not propose what it was told to for b: b has a hole", back("b")},
		"a version that is left out":   {ran, quiet, "0", true, "read 2 dependencies", `[{"description":"b has a hole","matchDepNames":["b"],"allowedVersions":"<2.0.0"}]`},
		"a place that cannot be asked": {ran, quiet, "0", false, "Not every place", fix("a") + "; exit 1"},
		noAdvisories:                   {ran, quiet, "0", false, "Not every place", "[]"},
		noPythonAdvisories:             {ran, quiet, "0", false, "Not every place", "[]"},
		noPnpm:                         {ran, quiet, "0", false, "did not say which pnpm it has", "[]"},
		noPythonLock:                   {ran, quiet, "0", false, "uv would move back what it holds", "[]"},
		"no vulnerability looked up":   {ran, quiet, "0", false, "No vulnerability was looked up", ""},
	} {
		t.Run(name, func(t *testing.T) {
			scratch := t.TempDir()
			given := filepath.Join(scratch, "given")
			mends, mended := `["a-fix@1.0.1"]`, []string{"a-fix@1.0.1"}
			if name == noAdvisories {
				mends, mended = "", nil
			}
			past := `["held=2026-12-22T15:22:02Z"]`
			switch name {
			case noPythonAdvisories:
				past += "; exit 1"
			case noPythonLock:
				past = "; exit 1"
			}
			// uv is here already, as the lock orders it.
			home := filepath.Join(scratch, "home", ".local")
			for file, body := range map[string]string{"share/deliveries/taken/uv": uvs, "bin/uv": "#!/bin/sh\necho \"$@\" >>\"$GIVEN.uv\"\n"} {
				if err := errors.Join(os.MkdirAll(filepath.Dir(filepath.Join(home, file)), 0o755), os.WriteFile(filepath.Join(home, file), []byte(body), 0o755)); err != nil {
					t.Fatal(err)
				}
			}
			path := fakeTools(t, map[string]string{
				"go": `case "$*" in
*" draw "*) HOME="$REAL_HOME" exec "$COMPILER" "$@" ;;
*" python-let-past"*) printf '%s' "${PAST%%; exit 1}"; [ "${PAST%%; exit 1}" = "$PAST" ] ;;
*set-aside*) echo '[{"force":{"groupSlug":"parked-a"}}]' ;;
*" locked-fixes "*) case "$*" in *"$HELD"*) printf '%s' "$MENDS"; [ -n "$MENDS" ] ;; *) exit 1 ;; esac ;;
*" vulnerabilities "*) printf '%s\n' "$@" >"$GIVEN.asked"; while [ "$1" != -held ]; do shift; done; printf '%s' "$HELDBACK" >"$2"; printf '%s' "${FIXES%%; exit 1}"; [ "${FIXES%%; exit 1}" = "$FIXES" ] ;;
esac`,
				"curl": `case "${!#}" in */pulls/7/commits*) [ -z "$UNASKED" ] || exit 22; [ -z "$UNASKEDAFTER" ] || [ ! -e "$GIVEN" ] || exit 22
if [ -e "$GIVEN" ] && [ -z "$UNPARTED" ]; then echo '[{"author":{"login":"renovate"},"commit":{"message":"x\n\n- b 2 in f"}}]'; else echo '[{"author":{"login":"renovate"},"commit":{"message":"x\n\n- a 2 in f\n- b 2 in f"}}]'; fi ;;
*pulls*) [ -z "$UNLABELLED" ] || [ ! -e "$GIVEN" ] || exit 22; [ -z "$UNBUILT" ] || [ -z "${RENOVATE_TOKEN:-}" ] || case "$*" in *--config*) exit 22 ;; esac; printf '%s' "$PULLS" ;; */jobs?*) echo '{"total_count":0,"jobs":[]}' ;; */status) echo '{"statuses":[]}' ;; *) echo '[]' ;; esac`,
				"docker": `case "$*" in
*" pnpm --version") case "$*" in *"--network none "*) printf '%s\n' "$PNPM" ;; *) exit 1 ;; esac; exit 0 ;;
*"--entrypoint grep"*) [ -z "$NOKINDS" ] || exit 1; printf '%s\n' /r/modules/datasource/npm/get.js /r/modules/datasource/go/index.js /r/modules/datasource/go/other.js; exit 0 ;;
*"--network none --user root --entrypoint find "*"/cache -mindepth 1 -delete")
	for a in "$@"; do case "$a" in *:/cache) chmod -R u+w "${a%:/cache}"; rm -rf "${a%:/cache}"/*; touch "$GIVEN.cleared" ;; esac; done; exit 0 ;;
esac
case "$*" in *--dry-run=extract*) printf '%s\n' "$@" >"$GIVEN.reading"; exit 0 ;; esac
case "$*" in *RENOVATE_DRY_RUN=lookup*)
	printf '%s\n' "$@" >"$GIVEN.decided"
	for a in "$@"; do case "$a" in *:/out) out="${a%:/out}" ;; *:/cache) mkdir "${a%:/cache}/go"; touch "${a%:/cache}/go/a.mod"; chmod 0555 "${a%:/cache}/go" ;; esac; done
	[ -n "$UNDECIDED" ] || printf '%s' "${REPORT:-"{}"}" >"$out/report.json"
	exit "$EXIT" ;;
esac
printf '%s\n' "$@" >"$GIVEN"
printf '%s' "$RENOVATE_PACKAGE_RULES" >"$GIVEN.rules"
for a in "$@"; do case "$a" in
*:/out) out="${a%:/out}" ;;
*:/home/ubuntu/bin/pnpm:ro) first="${a%%:*}" ;;
*:/home/ubuntu/bin/uv:ro) told="${a%%:*}" ;;
*:/procurement:ro) mounted="${a%%:*}" ;;
esac; done
[ -z "$told" ] || { sed "s#/procurement/#$mounted/#" "$told" >"$GIVEN.told"; bash "$GIVEN.told" lock --upgrade; bash "$GIVEN.told" --version; }
[ -z "$first" ] || PATH="${first%/*}:$PATH" pnpm install --its-own
printf '%s\n' "$SAYS"
[ -z "$REPORT" ] || printf '%s' "$REPORT" >"$out/report.json"
[ -z "$LOG" ] || printf '%s' "$LOG" >"$out/log.json"
exit "$EXIT"`,
				"gh":   `[ -z "$UNKEPT" ] || exit 1; case "$1 $2" in "issue list") printf '%s' "$HELD" >"$GIVEN.held"; echo '[]' ;; "issue create") echo https://example.invalid/1 ;; esac`,
				"pnpm": `printf '%s\n' "$@" >"$GIVEN.pnpm"`,
			})
			pulls := `[]`
			if name == parted || name == unparted || name == unasked || name == unaskedAfter {
				pulls = `[{"number":7,"body":"<!--renovate-debug:eyJsYWJlbHMiOltdfQ==-->","labels":[],"user":{"login":"renovate"},"head":{"ref":"renovate/tools","sha":"abc","repo":{"full_name":"o/r"}}}]`
			}
			run := parsed.Run{Env: []string{"PATH=" + path, "GIVEN=" + given, "REPORT=" + c.report, "LOG=" + c.log, "SAYS=" + strings.Replace(unread, "{", `{"time":"2026-12-26T21:43:15.1Z",`, 1), "PNPM=" + map[bool]string{true: "no such program", false: "12.3.4"}[name == noPnpm], "NOKINDS=" + map[bool]string{true: "1"}[name == noKinds], "UNLABELLED=" + map[bool]string{true: "1"}[name == unlabelled], "UNBUILT=" + map[bool]string{true: "1"}[name == unbuilt], "EXIT=" + c.exit, "FIXES=" + c.fixes, "MENDS=" + mends, "PAST=" + past, "REAL_HOME=" + os.Getenv("HOME"), "HOME=" + filepath.Dir(home), "HELD=" + held[0], "COMPILER=" + compiler,
				"RENOVATE_TOKEN=" + token, "UNKEPT=" + map[bool]string{true: "1"}[name == unkept], "UNPARTED=" + map[bool]string{true: "1"}[name == unparted], "UNASKED=" + map[bool]string{true: "1"}[name == unasked], "UNASKEDAFTER=" + map[bool]string{true: "1"}[name == unaskedAfter], "UNDECIDED=" + map[bool]string{true: "1"}[name == undecided], "PULLS=" + pulls,
				`HELDBACK={"ours":{"Go":"1.2.3","Python":"4.5.6"},"held":[{"by":"","what":"c 1.0: CVE-1"},{"by":"Go","what":"b 2.0"}]}`, "GITHUB_REPOSITORY=o/r", "GITHUB_TOKEN=reads", "GITHUB_RUN_ID=1", "REFUSED=[]"}}
			out, errs, err := repository(t).Invoke(run, "bash", parsed.Here("scripts/tasks/update/versions.sh"))
			said := string(out) + string(errs)
			if passed := err == nil; passed != c.passes {
				t.Errorf("passed is %v, want %v:\n%s", passed, c.passes, said)
			}
			if !strings.Contains(said, c.says) {
				t.Errorf("does not say %q:\n%s", c.says, said)
			}
			// Its cache is its own user's, and partly read-only: left to rm, a
			// run with nothing wrong failed at its very end (2026-12-29).
			_, uncleared := os.Stat(given + ".cleared")
			if _, err := os.Stat(given + ".decided"); err == nil && uncleared != nil {
				t.Errorf("what Renovate kept is not taken away by its image, and nobody else here may:\n%s", said)
			}
			args, err := os.ReadFile(given)
			if c.fixes == "" || name == noPythonLock || name == noPnpm {
				if err == nil {
					t.Error("Renovate ran, told of nothing because nothing was looked up")
				}
				return
			}
			if name == undecided || name == unasked {
				if err == nil {
					t.Errorf("Renovate wrote, and it was not known what has to leave a pull request:\n%s", args)
				}
				return
			}
			if strings.Contains(said, "a-setting") || !strings.Contains(said, "21:43:15 getChangeLogJSON error (renovate/tools): Request failed") {
				t.Errorf("what Renovate says is not a line each, with the cause and not its settings:\n%s", said)
			}
			if err != nil {
				t.Fatalf("docker was not run: %v\n%s", err, said)
			}
			var sourced bool
			for _, arg := range strings.Split(string(args), "\n") {
				from, to, _ := strings.Cut(strings.TrimSuffix(arg, ":ro"), ":")
				_, err := os.Stat(filepath.Join(from, "scripts", "drafter", "main.go"))
				sourced = sourced || strings.HasSuffix(arg, ":ro") && from == to && err == nil
			}
			if !sourced {
				t.Errorf("nothing mounts the checkout read-only where it is here, so ordering cannot read a YAML file:\n%s", args)
			}
			told, _ := os.ReadFile(given + ".pnpm")
			want := []string{"install", "--its-own"}
			for _, one := range append(slices.Clone(held), mended...) {
				want = append(want, "--config.minimum-release-age-exclude="+one)
			}
			if got := strings.Fields(string(told)); !slices.Equal(got, want) {
				t.Errorf("the pnpm Renovate runs is not told what main holds and what mends it, and that alone, after what Renovate gives it: it was given %d words, want %d:\n%.300s", len(got), len(want), told)
			}
			locks, _ := os.ReadFile(given + ".uv")
			if got, want := string(locks), "lock --upgrade --exclude-newer-package held=2026-12-22T15:22:02Z\n--version\n"; got != want {
				t.Errorf("the uv Renovate runs is given\n%s\nwant what main holds that is young, when it locks and only then:\n%s", got, want)
			}
			rules, _ := os.ReadFile(given + ".rules")
			if !strings.Contains(string(args), "RENOVATE_PACKAGE_RULES\n") || !strings.Contains(string(rules), "parked-a") {
				t.Errorf("Renovate is not told which updates are set aside: it was handed %q", rules)
			}
			if of := `"matchManagers":["npm"],"matchUpdateTypes":["lockFileMaintenance"],"constraints":{"pnpm":"12.3.4"}}`; !strings.Contains(string(rules), of) {
				t.Errorf("Renovate is not told which pnpm makes the lock again, so it says for ever that the lock waits: %q", rules)
			}
			if c.fixes != "[]" && strings.Index(string(rules), "has a hole") < strings.Index(string(rules), "parked-a") {
				t.Errorf("a fix is not told of last, where it wins: %q", rules)
			}
			if asked, _ := os.ReadFile(given + ".asked"); !strings.Contains(string(asked), "-reads\ngo npm\n") {
				t.Errorf("what looks the versions up is not told which kinds Renovate reads a need of:\n%s", asked)
			}
			reading, _ := os.ReadFile(given + ".reading")
			if !strings.Contains(string(reading), "--network\nnone\n") || strings.Contains(string(reading), "TOKEN") {
				t.Errorf("the reading that finds every version has a network or a token:\n%s", reading)
			}
			// What waits for something of ours, by a run that asked everybody.
			kept, _ := os.ReadFile(given + ".held")
			waits := `[{"by":"","at":"","waits":["c 1.0: CVE-1"]},{"by":"Go","at":"1.2.3","waits":["b 2.0"]}]`
			if name == "something that needs more than we run" {
				waits = strings.TrimSuffix(waits, "]") + `,{"by":"Python","at":"4.5.6","waits":["a 1.10.0"]}]`
			}
			if c.passes && string(kept) != waits || strings.HasSuffix(c.fixes, "exit 1") && len(kept) > 0 {
				t.Errorf("keeps issues by\n%s\nwant\n%s", kept, waits)
			}
			afresh := `RENOVATE_CHECKED_BRANCHES=[]`
			if name == parted || name == unparted || name == unaskedAfter {
				afresh = `RENOVATE_CHECKED_BRANCHES=["renovate/tools"]`
			}
			if !slices.Contains(strings.Split(string(args), "\n"), afresh) {
				t.Errorf("Renovate writes without %s:\n%s", afresh, args)
			}
			decided, _ := os.ReadFile(given + ".decided")
			if got, want := strings.Contains(string(decided), "RENOVATE_PACKAGE_RULES\n"), true; got != want || strings.Contains(string(args), "RENOVATE_DRY_RUN") {
				t.Errorf("what is decided is not decided by the rules it is written by:\n%s\n%s", decided, args)
			}
			if strings.Contains(string(args), token) {
				t.Errorf("the token is written on docker's command line:\n%s", args)
			}
		})
	}
}

// Every command Renovate is told to run before it commits is one its run lets
// it. One that is not is passed over: the pin moves, and what has to move with
// it stays behind.
func TestEveryCommandRenovateIsToldToRunIsOneItMay(t *testing.T) {
	light(t)
	var commands []string
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case []any:
			for _, inner := range v {
				walk(inner)
			}
		case map[string]any:
			if after, ok := v["postUpgradeTasks"].(map[string]any); ok {
				list, _ := after["commands"].([]any)
				for _, c := range list {
					command, _ := c.(string)
					commands = append(commands, command)
				}
			}
			for _, inner := range v {
				walk(inner)
			}
		}
	}
	var settings any
	repository(t).JSONInto(t, deliveries.UpdatesPath, &settings)
	walk(settings)
	var allowed []string
	for _, c := range parsed.Commands(repository(t).Shell(t, "scripts/tasks/update/versions.sh")) {
		for _, word := range c.Words {
			if list, ok := strings.CutPrefix(word, "RENOVATE_ALLOWED_COMMANDS="); ok {
				if err := json.Unmarshal([]byte(list), &allowed); err != nil {
					t.Fatalf("the commands Renovate may run are no list: %v", err)
				}
			}
		}
	}
	for _, command := range commands {
		// As Renovate fills it in, for a file it moves a chart in.
		filled := strings.ReplaceAll(command, "{{{packageFile}}}", fluxCore+"controllers/a-chart.yaml")
		if !slices.ContainsFunc(allowed, func(pattern string) bool { return regexp.MustCompile(pattern).MatchString(filled) }) {
			t.Errorf("%s has Renovate run %q, which scripts/tasks/update/versions.sh does not let it: what that writes stays as it was", deliveries.UpdatesPath, command)
		}
	}
	if len(commands) < 2 {
		t.Fatalf("%s names %d commands, and the tools' lock and the charts' images each have one, so this read the wrong thing", deliveries.UpdatesPath, len(commands))
	}
}

// imageInAManifest is a manifest that runs an image the order writes, and the tag
// it has there.
type imageInAManifest struct{ file, image, tag string }

// imagesInManifests is each of those, one at least for every image: a manifest
// that is gone, or that names it in a way the order does not read, would leave
// nothing to compare.
func imagesInManifests(t *testing.T) []imageInAManifest {
	t.Helper()
	var all []imageInAManifest
	manifests := tracked(t, func(rel string) bool {
		return strings.HasPrefix(rel, flux.Core) && path.Ext(rel) == ".yaml"
	})
	for image := range deliveries.Images {
		before := len(all)
		for _, rel := range manifests {
			for _, runs := range scalarsAt(repository(t).YAMLDocuments(t, rel), "image") {
				if m := deliveries.ImageAt(image).FindStringSubmatch("image: " + runs); m != nil {
					all = append(all, imageInAManifest{rel, image, m[2]})
				}
			}
		}
		if len(all) == before {
			t.Errorf("no manifest under %s runs %s with its digest beside it, so its version in %s says nothing of what a site runs", flux.Core, image, versionPins)
		}
	}
	return all
}

// A version is written once. Where a manifest has to say it again, it says
// what versions.env does, or a site and a workstation run different ones and
// an update of the one is taken for an update of both.
func TestAManifestRunsTheVersionThatIsPinned(t *testing.T) {
	light(t)
	for _, at := range imagesInManifests(t) {
		if key := deliveries.Images[at.image]; at.tag != pinned(t, key) {
			t.Errorf("%s runs %s at %s, and %s pins %s=%s.\n\nWrite it with `task order-deliveries`.", at.file, at.image, at.tag, versionPins, key, pinned(t, key))
		}
	}
}

// Renovate commits only the files a rule names of those a command wrote. One
// the order writes and no name covers stays as it was, with nothing said: the
// version moves and its fingerprint does not.
func TestEverythingAnOrderWritesIsCommitted(t *testing.T) {
	light(t)
	var settings map[string]any
	repository(t).JSONInto(t, deliveries.UpdatesPath, &settings)
	writes := append([]string{deliveries.Path, deliveries.TrustFile, deliveries.CarriedPath, deliveries.DiskImagesPath, deliveries.FluxRenderPath, versionPins, deliveries.PythonProjectPath, deliveries.PythonLockPath,
		deliveries.FluxInstallPath, deliveries.GatewayPath, deliveries.NetworkPath},
		tracked(t, func(rel string) bool { return filepath.Base(rel) == "Dockerfile" })...)
	for values := range deliveries.Controllers {
		writes = append(writes, values, deliveries.ControllerRender(values))
	}
	for _, at := range imagesInManifests(t) {
		writes = append(writes, at.file)
	}
	schemas := tracked(t, func(rel string) bool { return path.Dir(rel) == deliveries.SchemasPath })
	writes = append(writes, schemas...)
	if len(writes) < 7 {
		t.Fatalf("only %v is written by an order, and two images are built here, so this found too little", writes)
	}
	orders, charts := 0, 0
	rules, _ := settings["packageRules"].([]any)
	for _, each := range rules {
		rule, _ := each.(map[string]any)
		after, _ := rule["postUpgradeTasks"].(map[string]any)
		commands, _ := after["commands"].([]any)
		files, _ := after["fileFilters"].([]any)
		// A chart's own command writes the schemas of what the chart defines,
		// what an image of it was built for, and the chart itself.
		if slices.ContainsFunc(commands, func(c any) bool { return strings.Contains(c.(string), " "+deliveries.ImageDigestsVerb+" ") }) {
			charts++
			for _, file := range append([]string{deliveries.CarriedPath, flux.Chart{Name: "any"}.Package()}, schemas...) {
				if !slices.ContainsFunc(files, func(glob any) bool { ok, _ := filepath.Match(glob.(string), file); return ok }) {
					t.Errorf("a chart that moves writes %s, and %s names no file it matches for Renovate to commit, so it stays as it was", file, deliveries.UpdatesPath)
				}
			}
		}
		if !slices.ContainsFunc(commands, func(c any) bool { return strings.HasSuffix(c.(string), " "+deliveries.OrderVerb) }) {
			continue
		}
		orders++
		for _, file := range writes {
			if !slices.ContainsFunc(files, func(glob any) bool { ok, _ := filepath.Match(glob.(string), file); return ok }) {
				t.Errorf("an order writes %s, and %s names no file it matches for Renovate to commit, so it stays as it was", file, deliveries.UpdatesPath)
			}
		}
	}
	if orders == 0 || charts == 0 || len(schemas) == 0 {
		t.Fatalf("%s orders the lock in %d rules and moves charts in %d, and %d schemas are committed, so this found too little", deliveries.UpdatesPath, orders, charts, len(schemas))
	}
}
