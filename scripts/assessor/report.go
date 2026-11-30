package main

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// table writes a Markdown table the way the repository's formatter leaves
// one, so the written report passes the format check as it is generated.
func table(head []string, rows [][]string) string {
	width := make([]int, len(head))
	for _, row := range append([][]string{head}, rows...) {
		for i, cell := range row {
			width[i] = max(width[i], utf8.RuneCountInString(cell), 3)
		}
	}
	var b strings.Builder
	line := func(row []string) {
		for i, cell := range row {
			b.WriteString("| " + cell + strings.Repeat(" ", width[i]-utf8.RuneCountInString(cell)) + " ")
		}
		b.WriteString("|\n")
	}
	line(head)
	rule := make([]string, len(head))
	for i := range head {
		rule[i] = strings.Repeat("-", width[i])
	}
	line(rule)
	for _, row := range rows {
		line(row)
	}
	return b.String()
}

// share writes a tally as "passed of measured (rate)".
func share(t tally) string {
	rate, ok := t.rate()
	if !ok {
		return "none measured"
	}
	return fmt.Sprintf("%d of %d (%.1f%%)", t.Passed, t.Passed+t.Failed, rate)
}

// days writes a duration in days, to one decimal.
func days(d time.Duration) string { return fmt.Sprintf("%.1f", d.Hours()/24) }

// top is the n most frequent findings of one kind, as table rows.
func top(findings map[finding]int, kind string, n int) [][]string {
	var names []string
	for f := range findings {
		if f.Kind == kind {
			names = append(names, f.Name)
		}
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := findings[finding{kind, names[i]}], findings[finding{kind, names[j]}]
		return a > b || a == b && names[i] < names[j]
	})
	var rows [][]string
	for _, name := range names[:min(n, len(names))] {
		rows = append(rows, []string{"`" + name + "`", fmt.Sprint(findings[finding{kind, name}])})
	}
	return rows
}

// retired takes the Go tests the tree no longer declares out of the findings
// and returns how many there were and the failed jobs they account for. The
// report counts them and does not name them: a name of something gone is a
// claim nothing stands behind.
func retired(findings map[finding]int, declared map[string]bool) (kept map[finding]int, names, jobs int) {
	kept = map[finding]int{}
	for f, n := range findings {
		if f.Kind == "Go test" && !declared[f.Name] {
			names++
			jobs += n
			continue
		}
		kept[f] = n
	}
	return kept, names, jobs
}

// render writes the report.
func render(r *report) string {
	var b strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }
	day := func(t time.Time) string { return t.UTC().Format("2006-01-02") }

	p("# AI developer quality report\n\n")
	p("How the pull requests opened by this repository's AI developer fared\n")
	p("against its checks. Written by `scripts/assessor`; every number below is\n")
	p("computed from the GitHub API and the git history by the queries at the\n")
	p("end, and nothing is estimated.\n\n")
	p("- History and guards read at commit `%s`.\n", r.Commit)
	p("- Pull requests opened %s to %s.\n\n", day(r.From), day(r.To))

	p("## What was measured\n\n")
	measuredAll := tally{}
	for _, m := range r.Months {
		measuredAll.Passed += m.All.Passed + m.All.Failed + m.All.Unmeasured
	}
	p("%s", table([]string{"Pull requests", "Count"}, [][]string{
		{"In the repository", fmt.Sprint(r.Pulls)},
		{"Opened by the AI developer's account", fmt.Sprint(r.AgentPulls)},
		{"Left out: no CI run on the branch while it was open", fmt.Sprint(r.NoRun)},
		{"With a first push that CI ran on", fmt.Sprint(measuredAll.Passed)},
	}))
	p("\nPull requests opened by any other account are left out: the history\n")
	p("cannot show who wrote them.\n\n")

	p("## 1. First-pass CI success\n\n")
	p("The first push of a pull request is the commit of the first CI run on\n")
	p("its branch. It passes when every check on that commit succeeded at its\n")
	p("first attempt. A first push whose checks were cancelled or never\n")
	p("finished is left out of the rate and counted in the last column.\n\n")
	p("`%s` is a required check that fails until a person acknowledges\n", r.Options.Gate)
	p("the change, so no author can pass it at a first push. The second and\n")
	p("fourth columns leave it out.\n\n")
	var rows [][]string
	var total month
	for _, m := range r.Months {
		if m.All.Passed+m.All.Failed+m.All.Unmeasured == 0 {
			continue
		}
		rows = append(rows, []string{m.Name, share(m.All), share(m.AllButGate),
			share(m.Required), share(m.RequiredNoGate), fmt.Sprint(m.AllButGate.Unmeasured)})
		for _, pair := range []struct{ to, from *tally }{
			{&total.All, &m.All}, {&total.AllButGate, &m.AllButGate},
			{&total.Required, &m.Required}, {&total.RequiredNoGate, &m.RequiredNoGate},
		} {
			pair.to.Passed += pair.from.Passed
			pair.to.Failed += pair.from.Failed
			pair.to.Unmeasured += pair.from.Unmeasured
		}
	}
	rows = append(rows, []string{"All", share(total.All), share(total.AllButGate),
		share(total.Required), share(total.RequiredNoGate), fmt.Sprint(total.AllButGate.Unmeasured)})
	p("%s", table([]string{"Opened", "Every check", "Every check but the gate",
		"Required checks", "Required but the gate", "Left out"}, rows))
	span := tally{}
	for _, m := range r.Months {
		span.Passed += m.SameSpan.Passed
		span.Failed += m.SameSpan.Failed
	}
	p("\nOver the same pull requests as the last two columns, every check but\n")
	p("the gate passed %s.\n", share(span))
	p("\nThe required columns start on %s, the day the repository first\n", day(r.RequiredFrom))
	p("declared its required checks in its own code. Before that day the set\n")
	p("is not on record, so those pull requests are in the first two columns\n")
	p("only.\n\n")

	p("## 2. Failures by category\n\n")
	p("Every failed job of every pull-request run on one of the AI\n")
	p("developer's branches: %d failed jobs in %d failed runs. A further %d\n",
		r.FailedJobs, r.FailedRuns, r.GateEcho)
	p("failures of the job that only waits on the other lanes are left out,\n")
	p("because each repeats a failure already counted.\n\n")
	var families []string
	for name := range r.Families {
		families = append(families, name)
	}
	sort.Slice(families, func(i, j int) bool {
		a, b := r.Families[families[i]], r.Families[families[j]]
		return a > b || a == b && families[i] < families[j]
	})
	rows = nil
	for _, name := range families {
		rows = append(rows, []string{name, fmt.Sprint(r.Families[name]),
			fmt.Sprintf("%.1f%%", 100*float64(r.Families[name])/float64(r.FailedJobs))})
	}
	p("%s", table([]string{"Kind of check", "Failed jobs", "Share"}, rows))
	p("\nWhat the logs of those jobs name, counted once per failed job. %d\n", r.LogsGone)
	p("logs were no longer kept by GitHub and are not counted.\n\n")
	kept, names, jobs := retired(r.Findings, r.Declared)
	for _, kind := range []struct {
		Name, Head string
		N          int
	}{
		{"Go test", "Go test or guard", 15}, {"Conftest rule", "Conftest rule", 10},
		{"Semgrep registry rule", "Semgrep registry rule", 10}, {"pre-commit hook", "Formatting hook", 5},
	} {
		if rows := top(kept, kind.Name, kind.N); len(rows) > 0 {
			p("%s\n", table([]string{kind.Head, "Failed jobs"}, rows))
		}
	}

	if names > 0 {
		p("A further %d tests have since been retired or renamed, and are not\n", names)
		p("named here. Their failed jobs, added up: %d.\n\n", jobs)
	}
	p("## 3. Failures of a guard after it merged\n\n")
	p("A guard here is a Go test under `%s` or a Conftest rule under\n", r.Options.Guards)
	p("`%s` whose own comment cites an issue. Its incident is\n", r.Options.Rules)
	p("the newest issue it cites that was opened before the guard merged. A\n")
	p("later failure is a failed job, on a pull request opened after the guard\n")
	p("merged, whose log names the guard.\n\n")
	p("A guard is left out when the commit that added it also retired a test.\n")
	p("It may be an older guard under a new name, so neither its age nor its\n")
	p("earlier failures can be known.\n\n")
	repeated, repeats, plain := 0, 0, 0
	var leads []time.Duration
	for _, inc := range r.Incidents {
		if inc.Repeats > 0 {
			repeated++
			repeats += inc.Repeats
		}
		if inc.Plain > 0 {
			plain++
		}
		leads = append(leads, inc.Lead)
	}
	n := len(r.Incidents)
	p("%s", table([]string{"Measure", "Value"}, [][]string{
		{"Guards whose comment cites an issue or pull request", fmt.Sprint(r.Guards)},
		{"Left out: may replace an older guard", fmt.Sprint(r.Replacing)},
		{"Left out: no cited issue older than the guard", fmt.Sprint(r.Guards - r.Replacing - n)},
		{"Measured", fmt.Sprint(n)},
		{"Measured guards that later failed a pull request", fmt.Sprintf("%d of %d", repeated, n)},
		{"Of those, one that changed no guard or rule", fmt.Sprintf("%d of %d", plain, n)},
		{"Failed jobs they account for", fmt.Sprint(repeats)},
	}))
	p("\nThis is not the rate at which incidents came back. A repeat that no\n")
	p("guard saw is not here, and neither is one a local hook stopped before\n")
	p("it was pushed.\n\n")
	p("## 4. Before and after edits to `%s`\n\n", r.Options.Guidance)
	p("%d commits changed the file. For each, the first-pass rate (every\n", r.Edits)
	p("check but the gate) of the %d measured pull requests opened before it\n", r.Options.Window)
	p("is compared with the %d opened after. %d edits have that many on\n", r.Options.Window, r.Compared)
	p("both sides.\n\n")
	rows = [][]string{
		{"Edits followed by a higher rate", fmt.Sprint(r.Better)},
		{"Edits followed by a lower rate", fmt.Sprint(r.Worse)},
		{"Edits followed by the same rate", fmt.Sprint(r.Same)},
	}
	if n := len(r.Changes); n > 0 {
		rows = append(rows, []string{"Median change, percentage points", fmt.Sprintf("%+.1f", r.Changes[n/2])})
	}
	p("%s\n", table([]string{"Measure", "Value"}, rows))
	rows = nil
	for _, m := range r.Months {
		rows = append(rows, []string{m.Name, fmt.Sprint(m.Edits), share(m.AllButGate), fmt.Sprint(m.Repeats)})
	}
	p("%s", table([]string{"Month", "Edits", "First-pass, every check but the gate", "Later guard failures"}, rows))
	p("\nThis shows what happened around each edit, not what the edit caused.\n")
	p("Guards, lanes and the kind of work changed in the same weeks.\n\n")

	p("## 5. From incident to guard\n\n")
	p("For the %d paired guards of section 3: the time from the issue being\n", len(r.Incidents))
	p("opened to the guard's commit landing on the main branch.\n\n")
	buckets := [3]int{}
	longest := time.Duration(0)
	for _, d := range leads {
		switch {
		case d < 24*time.Hour:
			buckets[0]++
		case d < 7*24*time.Hour:
			buckets[1]++
		default:
			buckets[2]++
		}
		longest = max(longest, d)
	}
	p("%s", table([]string{"Measure", "Value"}, [][]string{
		{"Median, days", days(median(leads))},
		{"Longest, days", days(longest)},
		{"Guard landed within a day", fmt.Sprint(buckets[0])},
		{"Within a week", fmt.Sprint(buckets[1])},
		{"Later", fmt.Sprint(buckets[2])},
	}))

	b.WriteString(limits)
	return b.String()
}

// limits is what the report cannot say, and the queries behind what it does.
const limits = `
## Limits

- **Authorship.** Only pull requests opened by the AI developer's own account
  are measured. Earlier ones were opened under a person's account and are
  left out, whoever wrote them.
- **Required checks before they were declared in code** are not on record,
  and GitHub does not give the history of a ruleset to this account. Those
  pull requests are measured against every check, not against a required set.
- **A first push replaced before its checks finished** has no answer and is
  left out. Its checks show as cancelled.
- **Job logs** are kept by GitHub for a limited time. A failed job whose log
  is gone is counted by its name and contributes no test or rule name.
- **Renamed guards.** A guard is dated from the first commit that holds its
  present name. One whose commit also retired a test is left out of sections
  3 and 5. One renamed without a test being retired is still misdated, and a
  guard that is gone is in neither section.
- **What failed is not always the change.** A runner or tool that did not
  start, and a failure already on the main branch that every pull request
  owes, count as a first push that failed.
- **Semgrep rules of the estate's own** are not in section 3: their failures
  reach the logs under the Go test that runs them, not under a rule name.
- **A guard's comment may cite an issue that is not the incident behind it.**
  The pairing is by the number in the comment and nothing else.
- **Section 3 is not a recurrence rate.** It counts what a guard stopped in
  CI. Few guards are left to measure, and the newest have had little time to
  fail.
- **Cause.** Section 4 compares rates around an edit. It cannot separate the
  edit from everything else that changed.

## Queries used

GitHub REST API, under ` + "`/repos/<owner>/<repo>`" + `:

` + "```text" + `
GET /pulls?state=all&sort=created&direction=asc     every pull request
GET /actions/runs                                   every workflow run
GET /commits/<sha>/check-runs?filter=all            checks of a first push
GET /actions/runs/<id>/jobs?filter=all              jobs of a failed run
GET /actions/jobs/<id>/logs                         log of a failed job
GET /issues/<n>                                     when an issue was opened
` + "```" + `

Git, at the commit named at the top:

` + "```text" + `
git log --format='%H %cI' --reverse <rev>
git grep -h -A80 -e 'required_checks = \[' <commit> -- '*.tf'
git ls-tree -r --name-only <rev> -- <guards> <rules>
git show <rev>:<file>
git log --format='%H %cI' --reverse -S'func <Test>(' <rev>
git show --format= -U0 <commit> -- '*_test.go'
git grep -h -E '^func Test' <rev> -- '*_test.go'
git log --format='%H %cI' --reverse --diff-filter=A <rev> -- <rule file>
git log --format=%cI --reverse <rev> -- <guidance file>
` + "```" + `

## Reproduce

` + "```sh" + `
task quality-report AGENT=<login>
` + "```" + `

The task builds ` + "`scripts/assessor`" + ` and runs it with a read-only token. The
numbers move as pull requests are opened; the commit and the dates at the
top say what a given copy was computed from.
`
