// The schemas of what a chart defines, drawn again when the chart moves.
//
// A manifest here is checked against the definitions its chart installs, which
// are committed and named for the chart's version. A chart moved without them
// arrived red, and waited for somebody to draw them (#1336).
//
// It brings the files made from the chart and judges nothing: whether the new
// chart still suits the values it is given is for whoever reads it.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"homelab/details/deliveries"
)

// drawChartSchemas draws again the schemas made from the releases' charts,
// where one is of another version.
func drawChartSchemas(root string, releases []helmRelease, render renderFunc, with renderer) error {
	for _, r := range releases {
		source := fmt.Sprintf("chart %s %s from %s", r.Chart, r.Version, r.Repository)
		stale, err := schemasMoved(root, "chart "+r.Chart+" ", source)
		if err != nil {
			return err
		}
		if !stale {
			continue
		}
		r.Definitions = true
		rendered, err := render(r)
		if err != nil {
			return err
		}
		if err := drawFrom(root, source, rendered, with); err != nil {
			return err
		}
	}
	return nil
}

// drawFrom hands a rendered chart to the script that draws schemas, as a file.
func drawFrom(root, source, rendered string, with renderer) error {
	dir, err := os.MkdirTemp("", "definitions-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "rendered.yaml")
	if err := os.WriteFile(file, []byte(rendered), 0o600); err != nil {
		return err
	}
	return with.schemas(root, source, file)
}

// schemasMoved is whether a schema here was made from what kind names, and
// from another version of it than source.
func schemasMoved(root, kind, source string) (bool, error) {
	files, err := filepath.Glob(filepath.Join(root, deliveries.SchemasPath, "*.json"))
	if err != nil {
		return false, err
	}
	for _, file := range files {
		body, err := os.ReadFile(file)
		if err != nil {
			return false, err
		}
		var schema map[string]any
		if err := json.Unmarshal(body, &schema); err != nil {
			return false, fmt.Errorf("%s: %w", filepath.Base(file), err)
		}
		made, _ := schema["$comment"].(string)
		if strings.Contains(made, " from "+kind) && !strings.Contains(made, " from "+source+". ") {
			return true, nil
		}
	}
	return false, nil
}
