// What has been announced against the things this estate pins.
//
// No one source has it all. A project's own advisories on GitHub are the
// first word and the most exact. OSV has what was given a CVE by anybody else,
// and the packages of Go, Node and Python. Kubernetes, Node and Tailscale keep
// lists of their own. Each is read, and one that cannot be fails: a source
// that is down looks the same as one with nothing to say.
package main

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"homelab/details/suppliers"
)

const (
	gitHubAPI      = "https://api.github.com"
	osvAPI         = "https://api.osv.dev/v1"
	kubernetesList = "https://kubernetes.io/docs/reference/issues-security/official-cve-feed/index.json"
	nodeList       = "https://raw.githubusercontent.com/nodejs/security-wg/main/vuln/core/index.json"
	tailscaleList  = "https://tailscale.com/security-bulletins/index.xml"
)

// asking puts a question to an address: a body where there is one to send. It
// gives what was answered, and the address of the next page.
type asking func(address, body string) (answer []byte, next string, err error)

// errAbsent is that an address has nothing.
var errAbsent = errors.New("the server answered 404 Not Found")

var nextPage = regexp.MustCompile(`<([^>]+)>; rel="next"`)

// asker asks over the web, with a token for GitHub's API and nobody else.
func asker(client *http.Client, api, token string) asking {
	return func(address, body string) ([]byte, string, error) {
		once := func(token string) (*http.Response, error) {
			method := http.MethodGet
			if body != "" {
				method = http.MethodPost
			}
			request, err := http.NewRequest(method, address, strings.NewReader(body))
			if err != nil {
				return nil, err
			}
			if token != "" && strings.HasPrefix(address, api+"/") {
				request.Header.Set("Authorization", "Bearer "+token)
			}
			return client.Do(request)
		}
		answer, err := once(token)
		if err != nil {
			return nil, "", err
		}
		if answer.StatusCode == http.StatusForbidden && token != "" {
			// An organisation may let in its own addresses alone. What it
			// publishes is still there for anybody who does not sign in.
			answer.Body.Close()
			if answer, err = once(""); err != nil {
				return nil, "", err
			}
		}
		defer answer.Body.Close()
		if answer.StatusCode == http.StatusNotFound {
			return nil, "", fmt.Errorf("%s: %w", address, errAbsent)
		}
		if answer.StatusCode != http.StatusOK {
			return nil, "", fmt.Errorf("%s answered %s", address, answer.Status)
		}
		said, err := io.ReadAll(answer.Body)
		next := ""
		if m := nextPage.FindStringSubmatch(answer.Header.Get("Link")); m != nil {
			next = m[1]
		}
		return said, next, err
	}
}

// overTheWeb is how a run asks.
func overTheWeb(token string) asking {
	return asker(&http.Client{Timeout: 30 * time.Second}, gitHubAPI, token)
}

// announced is every flaw published against what is looked up at a place.
func announced(ask asking, place suppliers.Place) ([]flaw, error) {
	var all []flaw
	var errs []error
	add := func(flaws []flaw, err error) {
		all, errs = append(all, flaws...), append(errs, err)
	}
	// A publisher's own list first, then its project's, then what others made
	// of either.
	switch place.List {
	case "":
	case "kubernetes":
		add(kubernetesHas(ask))
	case "node":
		add(nodeHas(ask))
	case "tailscale":
		add(tailscaleHas(ask))
	default:
		add(nil, fmt.Errorf("%s names a list called %q, and nothing here reads one", suppliers.Path, place.List))
	}
	if place.Project != "" {
		add(projects(ask, place.Project))
		add(osvHas(ask, "GIT", "https://github.com/"+place.Project))
	}
	for _, name := range place.Names {
		add(osvHas(ask, place.Ecosystem, name))
	}
	return once(all), errors.Join(errs...)
}

// once is each flaw by itself, where two sources tell of the same one. The
// first that says which versions it is in and which mend it is kept: a
// publisher's own words come before what was made of them. One that names no
// version that mends it takes those the other names, and one that is not rated
// the other's rating.
func once(all []flaw) []flaw {
	var out []flaw
	for _, f := range all {
		at := slices.IndexFunc(out, func(o flaw) bool {
			return slices.ContainsFunc(o.Names, func(name string) bool { return slices.Contains(f.Names, name) })
		})
		switch {
		case at < 0:
			out = append(out, f)
		case f.Unread == "" && (out[at].Unread != "" || len(out[at].Fixed) == 0 && len(f.Fixed) > 0):
			f.Names = append(f.Names, out[at].Names...)
			if f.rank() == 0 {
				f.Severity = out[at].Severity
			}
			out[at] = f
		default:
			out[at].Names = append(out[at].Names, f.Names...)
			if len(out[at].Fixed) == 0 {
				out[at].Fixed = f.Fixed
			}
			if out[at].rank() == 0 {
				out[at].Severity = f.Severity
			}
		}
	}
	return out
}

// projects is a project's own advisories.
func projects(ask asking, project string) ([]flaw, error) {
	var out []flaw
	for page := gitHubAPI + "/repos/" + project + "/security-advisories?state=published&per_page=100"; page != ""; {
		body, next, err := ask(page, "")
		if err != nil {
			return nil, err
		}
		var said []struct {
			ID       string `json:"ghsa_id"`
			CVE      string `json:"cve_id"`
			Page     string `json:"html_url"`
			Summary  string
			Severity string
			On       string `json:"published_at"`
			In       []struct {
				Range   string `json:"vulnerable_version_range"`
				Patched string `json:"patched_versions"`
			} `json:"vulnerabilities"`
		}
		if err := json.Unmarshal(body, &said); err != nil {
			return nil, fmt.Errorf("%s: %w", page, err)
		}
		for _, a := range said {
			f := flaw{Names: named(a.ID, a.CVE), Summary: a.Summary, Severity: a.Severity, By: project, On: day(a.On), Page: a.Page}
			for _, in := range a.In {
				spans, ok := spansIn(in.Range)
				if !ok {
					f.Unread = strings.TrimSpace(f.Unread + " " + in.Range)
				}
				f.In = append(f.In, spans...)
				f.Fixed = append(f.Fixed, versionsIn(in.Patched)...)
			}
			if len(a.In) == 0 {
				f.Unread = "no version is named"
			}
			out = append(out, f)
		}
		page = next
	}
	return out, nil
}

func named(names ...string) []string {
	return slices.DeleteFunc(names, func(name string) bool { return name == "" })
}

func day(when string) string {
	at, _, _ := strings.Cut(when, "T")
	return at
}

// record is a vulnerability as OSV writes one. A field with no tag is under
// its own name.
type record struct {
	ID        string `json:"id"`
	Aliases   []string
	Withdrawn string `json:"withdrawn"`
	Published string `json:"published"`
	Summary   string
	Details   string `json:"details"`
	Database  struct {
		Severity string
	} `json:"database_specific"`
	Affected []struct {
		Package struct {
			Name string `json:"name"`
		} `json:"package"`
		Versions []string
		Ranges   []struct {
			Type     string  `json:"type"`
			Repo     string  `json:"repo"`
			Events   []event `json:"events"`
			Database struct {
				Extracted []struct {
					Source string  `json:"source"`
					Range  []event `json:"range"`
				} `json:"extracted_events"`
			} `json:"database_specific"`
		} `json:"ranges"`
	} `json:"affected"`
}

// event is where a range starts or ends.
type event struct {
	Introduced string `json:"introduced"`
	Fixed      string `json:"fixed"`
	Last       string `json:"last_affected"`
}

// osvHas is what OSV has of a package, or of a project's repository.
func osvHas(ask asking, ecosystem, name string) ([]flaw, error) {
	var out []flaw
	for token, more := "", true; more; more = token != "" {
		question, err := json.Marshal(map[string]any{"package": map[string]string{"ecosystem": ecosystem, "name": name}, "page_token": token})
		if err != nil {
			return nil, err
		}
		body, _, err := ask(osvAPI+"/query", string(question))
		if err != nil {
			return nil, fmt.Errorf("%s in OSV: %w", name, err)
		}
		var said struct {
			Found []record `json:"vulns"`
			Next  string   `json:"next_page_token"`
		}
		if err := json.Unmarshal(body, &said); err != nil {
			return nil, fmt.Errorf("%s in OSV: %w", name, err)
		}
		for _, r := range said.Found {
			if r.Withdrawn == "" {
				out = append(out, r.of(name))
			}
		}
		token = said.Next
	}
	return out, nil
}

// ratedAs is how serious a flaw is under another of its names. OSV has many
// under two, and rates one of them.
func ratedAs(ask asking, name string) (string, error) {
	body, _, err := ask(osvAPI+"/vulns/"+name, "")
	if errors.Is(err, errAbsent) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("%s in OSV: %w", name, err)
	}
	var said record
	if err := json.Unmarshal(body, &said); err != nil {
		return "", fmt.Errorf("%s in OSV: %w", name, err)
	}
	return strings.ToLower(said.Database.Severity), nil
}

// of is a record as it bears on one package or repository.
func (r record) of(name string) flaw {
	f := flaw{Names: append([]string{r.ID}, r.Aliases...), Summary: r.Summary, Severity: strings.ToLower(r.Database.Severity), By: "OSV",
		On: day(r.Published), Page: "https://osv.dev/vulnerability/" + r.ID}
	if f.Summary == "" {
		f.Summary, _, _ = strings.Cut(r.Details, "\n")
	}
	for _, a := range r.Affected {
		before := len(f.In)
		about := a.Package.Name == name
		for _, in := range a.Ranges {
			about = about || strings.EqualFold(in.Repo, name)
			if a.Package.Name != name && !strings.EqualFold(in.Repo, name) {
				continue
			}
			if in.Type != "GIT" {
				f.takes(in.Events)
				continue
			}
			// Of a repository the ends are commits. The versions they were
			// made from are kept beside them.
			for _, was := range in.Database.Extracted {
				switch was.Source {
				case "AFFECTED_FIELD":
					f.takes(was.Range)
				case "CPE_RANGE":
					// What a government's database made of it, at times in
					// numbers of another kind: CodeQL's by the day. It is
					// believed of what mends a flaw, and not of what has it.
					for _, e := range was.Range {
						if at, ok := versionOf(e.Fixed); ok {
							f.Fixed = append(f.Fixed, at)
						}
					}
				}
			}
		}
		if about && len(f.In) == before {
			// An older record has each version it is in, and no range.
			for _, text := range a.Versions {
				if at, ok := versionOf(text); ok {
					f.In = append(f.In, span{{"=", at}})
				}
			}
		}
	}
	if len(f.In) == 0 && f.Unread == "" {
		f.Unread = "it names no version that can be read"
	}
	return f
}

// takes adds one range, as its events tell it. A range with an end that
// cannot be read is not added: with no end it would hold every later version,
// and with no beginning it would hold none.
func (f *flaw) takes(events []event) {
	for _, e := range events {
		for _, text := range []string{e.Introduced, e.Fixed, e.Last} {
			if _, ok := versionOf(text); text != "" && !ok {
				f.Unread, f.Partly = strings.TrimSpace(f.Unread+" "+text), true
				return
			}
		}
	}
	var from *limit
	end := func(l ...limit) {
		if from != nil {
			f.In = append(f.In, append(span{*from}, l...))
		}
		from = nil
	}
	for _, e := range events {
		if at, ok := versionOf(e.Introduced); ok {
			end()
			from = &limit{">=", at}
		}
		if at, ok := versionOf(e.Fixed); ok {
			end(limit{"<", at})
			f.Fixed = append(f.Fixed, at)
		}
		if at, ok := versionOf(e.Last); ok {
			end(limit{"<=", at})
		}
	}
	end()
}

// kubernetesHas is Kubernetes' own list, which has its versions in the text of
// each announcement. OSV files some of these under another repository of
// theirs, so asking it for Kubernetes alone does not show them.
func kubernetesHas(ask asking) ([]flaw, error) {
	body, _, err := ask(kubernetesList, "")
	if err != nil {
		return nil, err
	}
	var said struct {
		Items []struct {
			ID      string `json:"id"`
			Page    string `json:"url"`
			Summary string
			On      string `json:"date_published"`
			Text    string `json:"content_text"`
		}
	}
	if err := json.Unmarshal(body, &said); err != nil {
		return nil, fmt.Errorf("%s: %w", kubernetesList, err)
	}
	if len(said.Items) == 0 {
		return nil, fmt.Errorf("%s lists nothing, so it is written another way now", kubernetesList)
	}
	var out []flaw
	for _, item := range said.Items {
		out = append(out, kubernetesFlaw(item.Text, flaw{Names: []string{item.ID}, Summary: item.Summary, By: "Kubernetes", On: day(item.On), Page: item.Page}))
	}
	return out, nil
}

var (
	rated     = regexp.MustCompile(`(?i)rated \W*(low|medium|high|critical)`)
	component = regexp.MustCompile(`(?i)^\W*(?:kubernetes\s+)?(kube-?apiserver|kube-?controller-?manager|kube-?scheduler|kube-?proxy|kubelet|kubectl|kubernetes)\b\W*(.*)$`)
	ranges    = regexp.MustCompile(`^[<>=v\d]`)
	heading   = regexp.MustCompile(`(?im)^\W*(affected versions?|fixed versions?)\W*$`)
)

// kubernetesFlaw reads which versions of Kubernetes an announcement is about,
// under its two headings. One about another project of theirs names no part of
// Kubernetes there, and is in no version of it.
func kubernetesFlaw(text string, f flaw) flaw {
	if m := rated.FindStringSubmatch(text); m != nil {
		f.Severity = strings.ToLower(m[1])
	}
	marks := heading.FindAllStringSubmatchIndex(text, -1)
	if len(marks) == 0 {
		f.Unread = "it has no heading for the versions"
		return f
	}
	for i, m := range marks {
		end := len(text)
		if i+1 < len(marks) {
			end = marks[i+1][0]
		}
		fixed := strings.HasPrefix(strings.ToLower(text[m[2]:m[3]]), "fixed")
		for line := range strings.Lines(text[m[1]:end]) {
			if strings.HasPrefix(line, "#") {
				break
			}
			part := component.FindStringSubmatch(strings.TrimSpace(line))
			if part == nil {
				continue
			}
			if fixed {
				f.Fixed = append(f.Fixed, versionsIn(part[2])...)
				continue
			}
			if !ranges.MatchString(part[2]) {
				// "Kubernetes Image Builder" is another project of theirs.
				continue
			}
			if spans, ok := spansIn(strings.Trim(part[2], " `:.")); ok {
				f.In = append(f.In, spans...)
			} else {
				f.Unread = strings.TrimSpace(f.Unread + " " + part[2])
			}
		}
	}
	return f
}

// nodeHas is Node's own list, which gives the versions that mend a flaw as
// "^22.23.4 || ^24.22.1", one to each major version it was in.
func nodeHas(ask asking) ([]flaw, error) {
	body, _, err := ask(nodeList, "")
	if err != nil {
		return nil, err
	}
	var said map[string]struct {
		CVE        []string `json:"cve"`
		Vulnerable string   `json:"vulnerable"`
		Patched    string   `json:"patched"`
		Page       string   `json:"ref"`
		Summary    string   `json:"description"`
		Overview   string   `json:"overview"`
	}
	if err := json.Unmarshal(body, &said); err != nil {
		return nil, fmt.Errorf("%s: %w", nodeList, err)
	}
	if len(said) == 0 {
		return nil, fmt.Errorf("%s lists nothing, so it is written another way now", nodeList)
	}
	var out []flaw
	for number, a := range said {
		f := flaw{Names: a.CVE, Summary: a.Summary, By: "Node", Page: a.Page, Fixed: versionsIn(a.Patched)}
		if len(f.Names) == 0 {
			f.Names = []string{"Node " + number}
		}
		if f.Summary == "" {
			f.Summary, _, _ = strings.Cut(a.Overview, "\n")
		}
		if len(f.Fixed) == 0 {
			f.Unread = a.Vulnerable
		}
		for _, fix := range f.Fixed {
			// From the first of its major version to the one that mends it.
			f.In = append(f.In, span{{">=", version{numbers: [4]int{fix.numbers[0]}}}, {"<", fix}})
		}
		out = append(out, f)
	}
	slices.SortFunc(out, func(a, b flaw) int { return strings.Compare(a.Names[0], b.Names[0]) })
	return out, nil
}

var (
	marking = regexp.MustCompile(`<[^>]*>`)
	orNewer = regexp.MustCompile(`(` + written + `),? or (?:newer|later)`)
)

// tailscaleHas is Tailscale's bulletins, which are prose. Each says which
// version mends it, as "1.106.3 or newer", and one that names none was mended
// in the service and not in what is installed.
func tailscaleHas(ask asking) ([]flaw, error) {
	body, _, err := ask(tailscaleList, "")
	if err != nil {
		return nil, err
	}
	var said struct {
		Items []struct {
			Title string `xml:"title"`
			Page  string `xml:"link"`
			On    string `xml:"pubDate"`
			Text  string `xml:"description"`
		} `xml:"channel>item"`
	}
	if err := xml.Unmarshal(body, &said); err != nil {
		return nil, fmt.Errorf("%s: %w", tailscaleList, err)
	}
	var out []flaw
	for _, item := range said.Items {
		text := html.UnescapeString(marking.ReplaceAllString(item.Text, ""))
		f := flaw{Names: []string{item.Title}, By: "Tailscale", On: item.On, Page: item.Page}
		if at, err := time.Parse(time.RFC1123, item.On); err == nil {
			f.On = at.Format(time.DateOnly)
		}
		f.Summary, _, _ = strings.Cut(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), "Description:")), "\n")
		for _, m := range orNewer.FindAllStringSubmatch(text, -1) {
			if fix, ok := versionOf(m[1]); ok {
				f.Fixed = append(f.Fixed, fix)
				f.In = append(f.In, span{{"<", fix}})
			}
		}
		if len(f.Fixed) > 0 {
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s names no version that mends anything, so it is written another way now", tailscaleList)
	}
	return out, nil
}
