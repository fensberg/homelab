// The digest of the image each cloud controller runs, in the values it is
// rendered with.
//
// The controllers run before Flux does, so their charts are rendered here and
// committed, and the version of each is in versions.env and not in a release.
// What is rendered is made again on the pull request that moves one
// (task render-cloud-controllers): that takes a program run from its branch.
package main

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"

	"homelab/details/deliveries"
	"homelab/details/drafter"
)

// orderControllers writes the digest of each controller whose chart has moved
// since the last commit, and leaves the others alone.
func orderControllers(root string, render renderFunc, digest digestFunc) error {
	before, now, err := versionsMoved(root)
	if err != nil {
		return err
	}
	versions, err := os.ReadFile(filepath.Join(root, versionsPath))
	if err != nil {
		return err
	}
	for rel, key := range deliveries.Controllers {
		if before[key] == now[key] {
			continue
		}
		file := filepath.Join(root, rel)
		body, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		written, moved, err := withController(string(body), string(versions), key, now[key], render, digest)
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		if err := os.WriteFile(file, []byte(written), 0o644); err != nil {
			return err
		}
		fmt.Printf("%s: %d image(s) moved with their chart %v\n", rel, len(moved), moved)
	}
	return nil
}

// controllerChart is the chart a key of versions.env is the version of. Where
// it is from is what Renovate looks for new versions by, beside the key.
func controllerChart(versions, key, version string) (helmRelease, error) {
	from := regexp.MustCompile(`(?m)^# renovate: .*\bdepName=(\S+).*\n` + regexp.QuoteMeta(key) + `=`).FindStringSubmatch(versions)
	if from == nil || version == "" {
		return helmRelease{}, fmt.Errorf("%s does not say where %s is from and its version", versionsPath, key)
	}
	return helmRelease{Name: path.Base(from[1]), Namespace: "kube-system", Chart: path.Base(from[1]), Version: version, Repository: "oci://" + path.Dir(from[1])}, nil
}

// withController is a controller's values with the digest of the image its
// chart ships at a version.
func withController(body, versions, key, version string, render renderFunc, digest digestFunc) (string, []string, error) {
	chart, err := controllerChart(versions, key, version)
	if err != nil {
		return "", nil, err
	}
	pinned := 0
	reads := func(body string) ([]helmRelease, error) {
		docs, err := drafter.Documents([]byte(body))
		if err != nil {
			return nil, err
		}
		var out []helmRelease
		for _, values := range docs {
			r := chart
			r.Values = values
			images, err := imagesIn(values)
			if err != nil {
				return nil, err
			}
			pinned += len(images)
			out = append(out, r)
		}
		return out, nil
	}
	written, moved, err := withDigestsOf(body, reads, render, digest)
	if err == nil && pinned == 0 {
		err = fmt.Errorf("no image is written with a digest beside it, so none was moved")
	}
	return written, moved, err
}
