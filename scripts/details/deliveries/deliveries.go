// Package deliveries reads scripts/deliveries.lock: one section per delivery,
// each opened by a header naming its kind, name and version, and closed by
// # [end].
//
// Written once: the security guard that refuses a lock disagreeing with what
// it was made from read it with a parser of its own, and the repository's
// guards are the second reader.
package deliveries

import (
	"fmt"
	"regexp"
	"strings"
)

// Path is the lock, relative to the repository's top.
const Path = "scripts/deliveries.lock"

// UpdatesPath is where Renovate is told which versions it may move.
const UpdatesPath = ".github/renovate.json"

// RuleFiles is the files a rule there is over. Procurement writes such rules
// and security's guard reads them.
type RuleFiles struct {
	MatchFileNames []string `json:"matchFileNames"`
}

// NodePath and NodeLockPath are the Node packages the checks run with, and
// their lock.
const (
	NodePath     = "package.json"
	NodeLockPath = "pnpm-lock.yaml"
)

// ImageDigestsVerb is what procurement writes the images a chart ships beside
// it with. Renovate runs it, and security's guard counts what it writes as
// moved.
const ImageDigestsVerb = "render-image-digests"

// OrderVerb is what procurement writes the lock with, and the digest of each
// image a Dockerfile starts from at a version of versions.env. Renovate runs
// it, and security's guard counts what it writes as moved.
const OrderVerb = "order"

// The version of the chart each cloud controller is rendered from: the one
// that knows the machines, and the one that approves their certificates.
const (
	MachinesChart     = "PROXMOX_CLOUD_CONTROLLER_CHART_VERSION"
	CertificatesChart = "TALOS_CLOUD_CONTROLLER_CHART_VERSION"
)

// Controllers is the values each cloud controller is rendered with, by the key
// of its chart's version. They hold the digest of the image it runs, which the
// order writes and security's guard counts as moved with that version.
var Controllers = map[string]string{
	"modules/infrastructure/cluster/cloud-controllers/certificates-values.yaml": CertificatesChart,
	"modules/infrastructure/cluster/cloud-controllers/machines-values.yaml":     MachinesChart,
}

// WorkstationPath installs what a workstation needs, Node among it, with the
// checksum of each of Node's files written in it. The order writes those, and
// security's guard counts them as moved with NodeVersion.
const (
	WorkstationPath = "scripts/install-dependencies.sh"
	NodeVersion     = "NODE_VERSION"
	NodeSum         = "NODE_SHA256="
)

// TrustFile is Sigstore's list of the authorities whose signatures count, as
// kept here: the order writes it and every check of a signature reads it.
const TrustFile = "scripts/tasks/signature/trusted-root.json"

// Section is one delivery's section of the lock: its kind (pypi, fetch), its
// name, the versions.env key and version it was made for, and its lines -
// the pinned requirements, or the URL and its hash.
type Section struct {
	Kind       string
	Name       string
	VersionKey string
	Version    string
	Lines      []string
}

var header = regexp.MustCompile(`^# \[([a-z]+): (\S+) ([A-Z0-9_]+)=(\S+)\]$`)

// Parse reads the lock's sections, keyed "kind:name". A section opened
// inside another, closed twice, never closed or written twice is refused.
func Parse(body string) (map[string]Section, error) {
	out := map[string]Section{}
	var cur *Section
	for n, line := range strings.Split(body, "\n") {
		switch {
		case header.MatchString(line):
			if cur != nil {
				return nil, fmt.Errorf("line %d opens %q before %s is closed with # [end]", n+1, line, cur.Name)
			}
			m := header.FindStringSubmatch(line)
			cur = &Section{Kind: m[1], Name: m[2], VersionKey: m[3], Version: m[4]}
		case line == "# [end]":
			if cur == nil {
				return nil, fmt.Errorf("line %d closes a section that was never opened", n+1)
			}
			key := cur.Kind + ":" + cur.Name
			if _, dup := out[key]; dup {
				return nil, fmt.Errorf("%s has two sections", key)
			}
			out[key] = *cur
			cur = nil
		case cur != nil && strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "#"):
			cur.Lines = append(cur.Lines, line)
		}
	}
	if cur != nil {
		return nil, fmt.Errorf("the section for %s is never closed with # [end]", cur.Name)
	}
	return out, nil
}
