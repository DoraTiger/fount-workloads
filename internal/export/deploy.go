package export

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/DoraTiger/fount-workloads/internal/workload"
)

// Only public business definitions and this participant's initial state
// belong in a node file. The controller owns the clock and quality plan.
type NodeConfig struct {
	CIs      []nodeCI              `json:"cis,omitempty"`
	Format   string                `json:"format" yaml:"format"`
	Hash     string                `json:"sha256" yaml:"sha256"`
	ID       int                   `json:"id" yaml:"id"`
	Contacts []int                 `json:"contacts" yaml:"contacts"`
	Services []workload.Capability `json:"services" yaml:"services"`
}

type nodeCI struct {
	Capability int `json:"capability"`
	ID         int `json:"ci_id"`
}

type Topology struct {
	Format string   `json:"format" yaml:"format"`
	Hash   string   `json:"sha256" yaml:"sha256"`
	Agents int      `json:"agents" yaml:"agents"`
	Edges  [][2]int `json:"edges" yaml:"edges"`
}

func Deploy(d workload.Document, dest string) error {
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(dir, ".deploy-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	w := d.Workload
	net := Topology{Format: w.Format, Hash: d.Hash, Agents: len(w.Agents), Edges: [][2]int{}}
	inputs := make([][]int, len(w.Agents))
	for j, r := range w.Requests {
		inputs[r.Agent] = append(inputs[r.Agent], j)
	}
	for _, a := range w.Agents {
		for _, v := range a.Contacts {
			if v > a.ID {
				net.Edges = append(net.Edges, [2]int{a.ID, v})
			}
		}
		node := NodeConfig{Format: w.Format, Hash: d.Hash, ID: a.ID, Contacts: a.Contacts, Services: []workload.Capability{}}
		for _, s := range a.Services {
			node.Services = append(node.Services, w.Capabilities[s.Capability])
			for _, ci := range s.CIs {
				node.CIs = append(node.CIs, nodeCI{s.Capability, ci.ID})
			}
		}
		base := filepath.Join(stage, "nodes", fmt.Sprintf("%06d", a.ID))
		if err := WriteFile(filepath.Join(base, "config.json"), false, func(dst io.Writer) error { return json.NewEncoder(dst).Encode(node) }); err != nil {
			return err
		}
		if err := WriteFile(filepath.Join(base, "requests.jsonl"), false, func(dst io.Writer) error {
			enc := json.NewEncoder(dst)
			for _, index := range inputs[a.ID] {
				if err := EncodeRoot(enc, w.Requests[index]); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	if err := WriteFile(filepath.Join(stage, "topology.json"), false, func(dst io.Writer) error { return json.NewEncoder(dst).Encode(net) }); err != nil {
		return err
	}
	return os.Rename(stage, dest)
}
