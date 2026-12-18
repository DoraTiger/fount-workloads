package config

import (
	"math"
	"os"
	"reflect"
	"testing"
)

func TestConfig(t *testing.T) {
	for _, x := range []string{"", "unknown: 3", "version: 2", "version: 1\n---\nversion: 1", "version: 1\nquality: {weights: [1,1,1]}", "version: 1\nsupply: {minimum_providers: 200}", "version: 1\ndemand: {persistence: .nan}", "version: 1\nscale: {groups: 0}"} {
		c, err := Read([]byte(x))
		if err == nil {
			_, err = c.Resolve()
		}
		if err == nil {
			t.Fatalf("accepted %q", x)
		}
	}
	c, err := Read([]byte("version: 1\nseed: 0\ndemand: {requests_per_second: 0}"))
	if err != nil || c.Seed != 0 || c.Demand.Rate != 0 || c.Agents != 1000 {
		t.Fatal("zero or defaults", err)
	}
}

func TestExpandedConfig(t *testing.T) {
	raw, err := os.ReadFile("../../examples/market.yaml")
	if err != nil {
		t.Fatal(err)
	}
	c, err := Read(raw)
	if err != nil {
		t.Fatal(err)
	}
	c.Seed = math.MaxUint64
	c.Topology.Edges = &[][]int{}
	c.Workflow.Templates[0].Output = "42"
	data, err := EffectiveYAML(c)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Read(data)
	if err != nil || !reflect.DeepEqual(got, c) {
		t.Fatal("config did not round-trip", err, string(data))
	}
}
