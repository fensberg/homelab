package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab/details/flux"
)

// packed is a chart's package holding these files, name and body in turn.
func packed(t *testing.T, files ...string) []byte {
	t.Helper()
	var out bytes.Buffer
	zipped := gzip.NewWriter(&out)
	entries := tar.NewWriter(zipped)
	for i := 0; i < len(files); i += 2 {
		if err := entries.WriteHeader(&tar.Header{Name: files[i], Mode: 0o600, Size: int64(len(files[i+1]))}); err != nil {
			t.Fatal(err)
		}
		if _, err := entries.Write([]byte(files[i+1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(entries.Close(), zipped.Close()); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// chartAt is the package of a chart at a version, after one it brings along.
func chartAt(t *testing.T, version string) []byte {
	t.Helper()
	return packed(t, "thing/charts/other/Chart.yaml", "version: 9.9.9\n", "thing/Chart.yaml", "name: thing\nappVersion: 7\nversion: "+version+"\n")
}

// A chart that moved is brought, and so is one that was never here. One that
// is here at its version is not asked for again.
func TestAChartThatMovedIsBrought(t *testing.T) {
	for name, c := range map[string]struct {
		here  []byte
		asked int
	}{
		"moved":           {chartAt(t, "1.0.0"), 1},
		"never here":      {nil, 1},
		"here as it is":   {chartAt(t, "2.0.0"), 0},
		"here and quoted": {chartAt(t, `"2.0.0"`), 0},
	} {
		root := t.TempDir()
		file := filepath.Join(root, flux.ChartsPath, "thing.tgz")
		if c.here != nil {
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, c.here, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		asked := 0
		err := bringCharts(root, []helmRelease{thing}, func(r helmRelease, into string) error {
			asked++
			if r.Chart != thing.Chart || into != file {
				t.Errorf("%s: %s was asked for in %s", name, r.Chart, into)
			}
			return os.WriteFile(into, chartAt(t, r.Version), 0o600)
		})
		if err != nil || asked != c.asked {
			t.Errorf("%s: asked %d times, %v; want %d", name, asked, err, c.asked)
		}
		if at, err := packedVersion(file); at != "2.0.0" || err != nil {
			t.Errorf("%s: what is kept is %q, %v", name, at, err)
		}
	}
}

// What was brought is read before it is kept for good: a package of another
// version, or one that is none, ends the update.
func TestAPackageThatIsNotTheChartEndsTheUpdate(t *testing.T) {
	brings := func(body []byte) takeFunc {
		return func(_ helmRelease, file string) error { return os.WriteFile(file, body, 0o600) }
	}
	for says, take := range map[string]takeFunc{
		"says it is 3.0.0, and 2.0.0 was asked for": brings(chartAt(t, "3.0.0")),
		"holds no Chart.yaml":                       brings(packed(t, "thing/values.yaml", "a: 1\n")),
		"says no version":                           brings(packed(t, "thing/Chart.yaml", "name: thing\n")),
		"thing.tgz":                                 brings([]byte("not packed")),
		"no such file":                              func(helmRelease, string) error { return nil },
		"the publisher is out":                      func(helmRelease, string) error { return errors.New("the publisher is out") },
	} {
		if err := bringCharts(t.TempDir(), []helmRelease{thing}, take); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("want an end that says %q, got %v", says, err)
		}
	}
	// And so does what is here already and cannot be read, or be written.
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, flux.ChartsPath, "thing.tgz"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := bringCharts(root, []helmRelease{thing}, brings(nil)); err == nil {
		t.Error("a directory was read as a package")
	}
	root = t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "tests"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := bringCharts(root, []helmRelease{thing}, brings(nil)); err == nil {
		t.Error("a package was kept where there is no directory for it")
	}
}
