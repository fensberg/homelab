package harness

import (
	"encoding/json"
	"fmt"
	"net/url"
)

// ProbedAddresses is what Prometheus asks for each target of a job whose
// questions go through an exporter: the address handed to the exporter, by
// the target's instance. Read from the body of GET /api/v1/targets, so that
// a test asking the same question asks exactly what the site asks.
func ProbedAddresses(body []byte, job string) (map[string]string, error) {
	var answer struct {
		Status string `json:"status"`
		Data   struct {
			ActiveTargets []struct {
				Labels    map[string]string `json:"labels"`
				ScrapeURL string            `json:"scrapeUrl"`
			} `json:"activeTargets"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return nil, fmt.Errorf("decoding Prometheus's target list: %w", err)
	}
	if answer.Status != "success" {
		return nil, fmt.Errorf("Prometheus answered the target list with status %q", answer.Status)
	}
	out := map[string]string{}
	for _, target := range answer.Data.ActiveTargets {
		if target.Labels["job"] != job {
			continue
		}
		instance := target.Labels["instance"]
		scrape, err := url.Parse(target.ScrapeURL)
		if err != nil {
			return nil, fmt.Errorf("the address of target %q cannot be read", instance)
		}
		address := scrape.Query().Get("target")
		if instance == "" || address == "" {
			return nil, fmt.Errorf("a target of %s names no instance, or hands its exporter no address: %q", job, instance)
		}
		out[instance] = address
	}
	return out, nil
}

// NeverRan says whether GitHub's answer to "this workflow's completed
// scheduled runs" is that there has been none. An answer that does not say
// how many there are is an error, never a none: a refusal is JSON as well.
func NeverRan(body []byte) (bool, error) {
	var answer struct {
		TotalCount *int `json:"total_count"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return false, fmt.Errorf("decoding GitHub's answer: %w", err)
	}
	if answer.TotalCount == nil {
		return false, fmt.Errorf("GitHub's answer does not say how many runs there are")
	}
	return *answer.TotalCount == 0, nil
}
