package config

import (
	"encoding/json"

	"go.yaml.in/yaml/v3"
)

// Preserve null vs [] across YAML export (notably topology.edges), and
// keep uint64 seeds exact by avoiding an intermediate float64 map.
func EffectiveYAML(c Config) ([]byte, error) {
	data, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	var node yaml.Node
	if err = yaml.Unmarshal(data, &node); err != nil {
		return nil, err
	}
	var block func(*yaml.Node)
	block = func(n *yaml.Node) {
		n.Style = 0
		for _, v := range n.Content {
			block(v)
		}
	}
	// Old v3 JSON omits disabled options for digest compatibility.
	// They must be explicit in YAML to override current defaults.
	fields := node.Content[0].Content
	for i := 0; i < len(fields); i += 2 {
		n := fields[i+1]
		switch fields[i].Value {
		case "affinity":
			if c.Affinity.Primary == 0 {
				if err := n.Encode(c.Affinity); err != nil {
					return nil, err
				}
			}
		case "demand":
			if c.Demand.Professional == 0 {
				n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "professional_ratio"}, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "0"})
			}
			if len(c.Demand.Scope) == 0 {
				n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "personal_scope"}, &yaml.Node{Kind: yaml.SequenceNode})
			}
		}
	}
	block(&node)
	return yaml.Marshal(&node)
}
