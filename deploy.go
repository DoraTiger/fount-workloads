package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Only public business definitions and this participant's initial state
// belong in a node file. The controller owns the clock and quality plan.
type nodeConfig struct {
	CIs      []nodeCI     `json:"cis,omitempty"`
	Format   string       `json:"format" yaml:"format"`
	Hash     string       `json:"sha256" yaml:"sha256"`
	ID       int          `json:"id" yaml:"id"`
	Contacts []int        `json:"contacts" yaml:"contacts"`
	Services []capability `json:"services" yaml:"services"`
}

type nodeCI struct {
	Capability int `json:"capability"`
	ID         int `json:"ci_id"`
}

type initialTopology struct {
	Format string   `json:"format" yaml:"format"`
	Hash   string   `json:"sha256" yaml:"sha256"`
	Agents int      `json:"agents" yaml:"agents"`
	Edges  [][2]int `json:"edges" yaml:"edges"`
}

func (d document) deploy(dest string) error {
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
	net := initialTopology{Format: w.Format, Hash: d.Hash, Agents: len(w.Agents), Edges: [][2]int{}}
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
		node := nodeConfig{Format: w.Format, Hash: d.Hash, ID: a.ID, Contacts: a.Contacts, Services: []capability{}}
		for _, s := range a.Services {
			node.Services = append(node.Services, w.Capabilities[s.Capability])
			for _, ci := range s.CIs {
				node.CIs = append(node.CIs, nodeCI{s.Capability, ci.ID})
			}
		}
		base := filepath.Join(stage, "nodes", fmt.Sprintf("%06d", a.ID))
		if err := writeFile(filepath.Join(base, "config.json"), false, func(dst io.Writer) error { return json.NewEncoder(dst).Encode(node) }); err != nil {
			return err
		}
		if err := writeFile(filepath.Join(base, "requests.jsonl"), false, func(dst io.Writer) error {
			enc := json.NewEncoder(dst)
			for _, index := range inputs[a.ID] {
				if err := encodeRoot(enc, w.Requests[index]); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	if err := writeFile(filepath.Join(stage, "topology.json"), false, func(dst io.Writer) error { return json.NewEncoder(dst).Encode(net) }); err != nil {
		return err
	}
	return os.Rename(stage, dest)
}

func encodeRoot(enc *json.Encoder, r request) error {
	return enc.Encode(struct {
		Kind string `json:"kind" yaml:"kind"`
		request
	}{"request", r})
}
