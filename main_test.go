package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestCommands(t *testing.T) {
	dir := t.TempDir()
	invoke := func(cmd string, flags ...string) error {
		return run(append([]string{cmd, "-dir", dir}, flags...), io.Discard, io.Discard)
	}
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if err := invoke("all"); err != nil {
		t.Fatal(err)
	}
	original := read("workload.json")
	replay := read("input-events.jsonl")
	if err := invoke("init"); !errors.Is(err, os.ErrExist) {
		t.Fatalf("overwrite: %v", err)
	}
	if err := invoke("all", "-config", filepath.Join(dir, "absent.yaml"), "-force"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("explicit missing config: %v", err)
	}
	for _, cmd := range []string{"init", "generate", "events"} {
		if err := invoke(cmd, "-force"); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(original, read("workload.json")) || !bytes.Equal(replay, read("input-events.jsonl")) {
		t.Fatal("one-shot and staged outputs differ")
	}
	if err := invoke("events", "-roots-only", "-events", filepath.Join(dir, "roots")); err != nil {
		t.Fatal(err)
	}
	var roots bytes.Buffer
	counts := map[string]int{}
	var at int64
	for line := range bytes.Lines(replay) {
		var v struct {
			Kind string `json:"kind"`
			At   int64  `json:"at_ns"`
		}
		if err := json.Unmarshal(line, &v); err != nil {
			t.Fatal(err)
		}
		counts[v.Kind]++
		if v.At < at {
			t.Fatal("unordered events")
		}
		at = v.At
		if v.Kind == "request" {
			roots.Write(line)
		}
	}
	if !bytes.Equal(roots.Bytes(), read("roots")) || counts["init"] != 1 || counts["capability"] != 100 || counts["agent"] != 1000 || counts["request"] != 12000 || counts["quality_change"] == 0 {
		t.Fatal(counts)
	}
	tampered := bytes.Replace(original, []byte(`"seed":42`), []byte(`"seed":43`), 1)
	if err := os.WriteFile(filepath.Join(dir, "workload.json"), tampered, 0600); err != nil {
		t.Fatal(err)
	}
	if err := invoke("events", "-force"); err == nil || !bytes.Equal(replay, read("input-events.jsonl")) {
		t.Fatal("accepted tampered data or damaged previous output")
	}
}

func TestInvariants(t *testing.T) {
	for _, n := range []int{100, 1000, 10000} {
		c, err := readConfig(defaults)
		if err != nil {
			t.Fatal(err)
		}
		c.Agents = n
		c.Duration = 5
		c.Demand.Arrival = "poisson"
		c.Demand.Related = .15
		c.Demand.Drift = .5
		c.Supply.Ratio = .85
		c.Supply.Related = .15
		w, err := generate(c)
		if err != nil {
			t.Fatal(err)
		}
		if len(w.Capabilities) != int(math.Round(100*math.Sqrt(float64(n)/1000))) {
			t.Fatal("wrong size")
		}
		for i, v := range w.Capabilities {
			depth := 0
			for j, u := range v.Inputs {
				if w.Capabilities[u].Depth >= v.Depth || slices.Contains(v.Inputs[:j], u) {
					t.Fatal("invalid dependency", v)
				}
				depth = max(depth, 1+w.Capabilities[u].Depth)
			}
			if i != v.ID || depth != v.Depth || v.Entry && depth == 0 {
				t.Fatal(v)
			}
		}
		counts := make([]int, w.Size.Capabilities)
		for i, a := range w.Agents {
			if len(a.Services) != 0 && len(a.Services) != c.Supply.Count {
				t.Fatal("wrong supply")
			}
			for j, id := range a.Contacts {
				if id == i || slices.Contains(a.Contacts[:j], id) || !slices.Contains(w.Agents[id].Contacts, i) {
					t.Fatal("invalid edge")
				}
			}
			for j, s := range a.Services {
				if slices.ContainsFunc(a.Services[:j], func(v service) bool { return v.Capability == s.Capability }) {
					t.Fatal("duplicate service")
				}
				counts[s.Capability]++
			}
		}
		st := w.Stats
		if !slices.Equal(counts, st.Providers) || slices.Min(counts) < 2 || st.NoExternal != 0 || st.Outside+st.Multiple+st.Single != len(w.Requests) {
			t.Fatal("supply or coverage")
		}
		seq := make([]int, n)
		for _, e := range w.Requests {
			if e.Sequence != seq[e.Agent] || e.At < 0 || e.At >= c.Duration*second || counts[e.Capability] < 2 {
				t.Fatal(e)
			}
			seq[e.Agent]++
		}
	}
}

func TestIndependentStreams(t *testing.T) {
	c, err := readConfig(defaults)
	if err != nil {
		t.Fatal(err)
	}
	c.Agents = 200
	c.Quality.Dynamic = 1
	c.Quality.Rate = .25
	c.Quality.Weights = []float64{1, 0, 0}
	a, err := generate(c)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int]int64{}
	for _, e := range a.Changes {
		if e.Scope != "agent" || e.At < seen[e.Agent] || e.At >= c.Duration*second {
			t.Fatal(e)
		}
		seen[e.Agent] = e.At + e.Duration
	}
	if len(seen) == 0 {
		t.Fatal("missing changes")
	}
	c.Quality.Dynamic = 0
	c.Quality.Weights = []float64{0, 0, 1}
	b, err := generate(c)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Changes) != 0 || !slices.Equal(a.Requests, b.Requests) || !reflect.DeepEqual(a.Stats.Providers, b.Stats.Providers) {
		t.Fatal("quality changed demand or supply")
	}
	for i, v := range a.Agents {
		if !slices.Equal(v.Contacts, b.Agents[i].Contacts) {
			t.Fatal("quality changed graph")
		}
		for j, s := range v.Services {
			if s.CIs[0].Logit != v.Services[0].CIs[0].Logit || s.Capability != b.Agents[i].Services[j].Capability {
				t.Fatal("bad shared quality or changed allocation")
			}
		}
	}
	c.Topology.Mixing = .8
	other, err := generate(c)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(other.Requests, b.Requests) {
		t.Fatal("topology changed requests")
	}
}

func TestConfigAndTies(t *testing.T) {
	for _, x := range []string{"", "unknown: 3", "version: 2", "version: 1\n---\nversion: 1", "version: 1\nquality: {weights: [1,1,1]}", "version: 1\nsupply: {minimum_providers: 200}", "version: 1\ndemand: {persistence: .nan}", "version: 1\nscale: {groups: 0}"} {
		c, err := readConfig([]byte(x))
		if err == nil {
			_, err = c.resolve()
		}
		if err == nil {
			t.Fatalf("accepted %q", x)
		}
	}
	c, err := readConfig([]byte("version: 1\nseed: 0\ndemand: {requests_per_second: 0}"))
	if err != nil || c.Seed != 0 || c.Demand.Rate != 0 || c.Agents != 1000 {
		t.Fatal("zero or defaults", err)
	}
	doc := document{Workload: &workload{Requests: []request{{At: 1}}, Changes: []change{{At: 1}, {At: 2}}}}
	var b strings.Builder
	if err := doc.export(&b, false); err != nil {
		t.Fatal(err)
	}
	if strings.Index(b.String(), "quality_change") > strings.Index(b.String(), "request") || strings.Count(b.String(), "quality_change") != 2 {
		t.Fatal(b.String())
	}
}

func TestScenario(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.yaml")
	data := []byte("version: 1\nagents: 100\nduration_seconds: 20\ndemand: {rate_mode: global, requests_per_second: 5}\nquality: {dynamic_ratio: 0}\n")
	if err := os.WriteFile(cfg, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"all", "-dir", dir, "-force"}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	var d document
	if err := d.load(filepath.Join(dir, "workload.json")); err != nil {
		t.Fatal(err)
	}
	if len(d.Workload.Requests) != 100 || len(d.Workload.Changes) != 0 {
		t.Fatal("global rate or explicit zero ignored")
	}
	if err := run([]string{"all", "-dir", dir, "-force", "-events", cfg}, io.Discard, io.Discard); err == nil {
		t.Fatal("conflicting file paths accepted")
	}
	after, err := os.ReadFile(cfg)
	if err != nil || !bytes.Equal(data, after) {
		t.Fatal("all replaced config", err)
	}
}

func TestMinimumSupply(t *testing.T) {
	c, err := readConfig(defaults)
	if err != nil {
		t.Fatal(err)
	}
	c.Agents = 100
	c.Scale.Capabilities = 100
	c.Scale.CapabilityExponent = 0
	c.Supply.Count = 3
	c.Supply.Minimum = 3
	c.Supply.Local = 1
	c.Supply.Related = 0
	c.Affinity.Common = 2
	c.Quality.Type = "step"
	w, err := generate(c)
	if err != nil {
		t.Fatal(err)
	}
	for id, count := range w.Stats.Providers {
		if count != 3 {
			t.Fatalf("capability %d: got %d providers", id, count)
		}
	}
	for _, a := range w.Agents {
		for j, s := range a.Services {
			if slices.ContainsFunc(a.Services[:j], func(v service) bool { return v.Capability == s.Capability }) {
				t.Fatal("duplicate after quota repair")
			}
		}
	}
}
