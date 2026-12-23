package repo

import (
	"regexp"

	"gopkg.in/yaml.v3"
)

// The readings of a workflow's runners and triggers the guards share. That no
// pull request's job runs on the estate's runner is a configuration rule
// (policy/conftest/rules/pull_request_runners/pull_request_runners.rego).

// hostedLabel is a runner GitHub provides.
var hostedLabel = regexp.MustCompile(`^(ubuntu|windows|macos)-[a-z0-9.-]+$`)

type workflowFile struct {
	On   yaml.Node              `yaml:"on"`
	Jobs map[string]workflowJob `yaml:"jobs"`
}

type workflowJob struct {
	RunsOn      yaml.Node `yaml:"runs-on"`
	If          string    `yaml:"if"`
	Environment yaml.Node `yaml:"environment"`
}

// triggerNames flattens the three shapes `on:` is allowed to take - a scalar,
// a sequence of event names, or a mapping of event name to filters.
func triggerNames(n *yaml.Node) []string {
	var out []string
	switch n.Kind {
	case yaml.ScalarNode:
		out = append(out, n.Value)
	case yaml.SequenceNode:
		for _, c := range n.Content {
			out = append(out, c.Value)
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			out = append(out, n.Content[i].Value)
		}
	}
	return out
}

// --- the rules themselves ---------------------------------------------------
