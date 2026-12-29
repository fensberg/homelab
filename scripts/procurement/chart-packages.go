// The chart itself, kept beside the tests when it moves.
//
// The tests render each chart with our settings and read the pods it makes,
// with no network, so the chart has to be here (#1409).
package main

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"homelab/details/flux"
	"homelab/details/repopath"
)

// takeFunc writes a release's chart to a file, as its publisher packed it.
type takeFunc func(r helmRelease, file string) error

// bringCharts brings the package of each release's chart that is not here at
// the version installed. One that is stays: a publisher can pack a version
// again, and nothing would have asked for that.
func bringCharts(root string, releases []helmRelease, take takeFunc) error {
	for _, r := range releases {
		file := filepath.Join(root, flux.Chart{Name: r.Chart}.Package())
		here, err := packedVersion(file)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if here == r.Version {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := take(r, file); err != nil {
			return err
		}
		if here, err = packedVersion(file); err != nil {
			return err
		}
		if here != r.Version {
			return fmt.Errorf("the package of %s says it is %s, and %s was asked for", r.Chart, here, r.Version)
		}
	}
	return nil
}

var versionLine = regexp.MustCompile(`(?m)^version: *["']?([^"'\s]+)`)

// packedVersion is the version a chart's package says it is.
func packedVersion(file string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	unzipped, err := gzip.NewReader(f)
	if err != nil {
		return "", fmt.Errorf("%s: %w", filepath.Base(file), err)
	}
	for packed := tar.NewReader(unzipped); ; {
		entry, err := packed.Next()
		if err != nil {
			return "", fmt.Errorf("%s holds no Chart.yaml: %w", filepath.Base(file), err)
		}
		// The chart's own, and not one of a chart it brings along.
		if dir, name, _ := strings.Cut(entry.Name, "/"); dir == "" || name != "Chart.yaml" {
			continue
		}
		body, err := io.ReadAll(io.LimitReader(packed, 1<<20))
		if err != nil {
			return "", err
		}
		said := versionLine.FindSubmatch(body)
		if said == nil {
			return "", fmt.Errorf("%s says no version", filepath.Base(file))
		}
		return string(said[1]), nil
	}
}

// takeChart takes a chart by the script that takes every one, beside which
// this program was built.
func takeChart(r helmRelease, file string) error {
	repository, err := repopath.Root()
	if err != nil {
		return err
	}
	cmd := exec.Command("bash", "./scripts/tasks/render/chart.sh", "--package", file, r.Chart, r.Version, r.Repository)
	cmd.Dir = repository
	if said, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("taking %s %s: %w\n%s", r.Chart, r.Version, err, said)
	}
	return nil
}
