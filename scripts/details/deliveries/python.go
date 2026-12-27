package deliveries

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// The Python tools as uv reads them, and the lock uv keeps of every package
// they bring. The order writes both from scripts/versions.env, and the Python
// sections of the lock from them; Renovate has uv move what the tools bring.
const (
	PythonProjectPath = "scripts/python/pyproject.toml"
	PythonLockPath    = "scripts/python/uv.lock"
)

// ReadsPython is what Renovate calls its reader of a Python project.
const ReadsPython = "pep621"

// PythonTool is how the project names one tool at one version.
func PythonTool(name, version string) string {
	return fmt.Sprintf("%s = [%q]", name, name+"=="+version)
}

// LockedPackage is one package of uv's lock.
type LockedPackage struct {
	Version string
	Hashes  []string
	// Since is when the last of its files reached PyPI.
	Since time.Time
}

var (
	uvField    = regexp.MustCompile(`(?m)^(name|version) = "([^"]+)"$`)
	uvHash     = regexp.MustCompile(`\bhash = "sha256:([0-9a-f]{64})"`)
	uvUploaded = regexp.MustCompile(`\bupload-time = "([^"]+)"`)
)

// PythonPackages reads the packages of uv's lock, by name. The project itself
// is one of uv's and none of ours. A package held at two versions is refused:
// every Python tool goes into one environment.
func PythonPackages(lock string) (map[string]LockedPackage, error) {
	out := map[string]LockedPackage{}
	_, packages, any := strings.Cut(lock, "\n[[package]]\n")
	if !any {
		return nil, errors.New("it holds no package")
	}
	for block := range strings.SplitSeq(packages, "\n[[package]]\n") {
		if strings.Contains(block, "\nsource = { virtual = ") {
			continue
		}
		said := map[string]string{}
		for _, m := range uvField.FindAllStringSubmatch(block, -1) {
			said[m[1]] = m[2]
		}
		p := LockedPackage{Version: said["version"]}
		for _, m := range uvHash.FindAllStringSubmatch(block, -1) {
			p.Hashes = append(p.Hashes, m[1])
		}
		for _, m := range uvUploaded.FindAllStringSubmatch(block, -1) {
			at, err := time.Parse(time.RFC3339, m[1])
			if err != nil {
				return nil, fmt.Errorf("%s: %w", said["name"], err)
			}
			if at.After(p.Since) {
				p.Since = at
			}
		}
		if said["name"] == "" || p.Version == "" || len(p.Hashes) == 0 || p.Since.IsZero() {
			return nil, fmt.Errorf("a package has no name, version, hash or date: %.80q", block)
		}
		if other, twice := out[said["name"]]; twice {
			return nil, fmt.Errorf("%s is held at %s and at %s, and the tools are installed together", said["name"], other.Version, p.Version)
		}
		out[said["name"]] = p
	}
	return out, nil
}
