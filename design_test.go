package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func scenario(t *testing.T, path string) config {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	c, err := readConfig(data)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
func market(t *testing.T, c config) *workload {
	t.Helper()
	w, err := generate(c)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestShapeBeforeSharing(t *testing.T) {
	c := scenario(t, "defaults.yaml")
	for _, n := range []int{100, 1000, 10000} {
		c.Agents = n
		z, err := c.resolve()
		if err != nil {
			t.Fatal(err)
		}
		changed := 0
		for seed := range 30 {
			c.Seed = uint64(seed)
			graph := func(p float64) []capability {
				c.Workflow.Global = p
				w := workload{Config: c, Size: z}
				if err := w.workflow(); err != nil {
					t.Fatal(err)
				}
				return w.Capabilities
			}
			left, right := graph(0), graph(1)
			for i, x := range left {
				y := right[i]
				if x.Depth != y.Depth || x.Entry != y.Entry || x.Group != y.Group {
					t.Fatal("changed workflow structure")
				}
				inputs := func(c capability, g []capability) []string {
					var signature []string
					for _, j := range c.Inputs {
						if g[j].Depth >= c.Depth {
							t.Fatal("invalid depth")
						}
						signature = append(signature, fmt.Sprint(g[j].Output, "/", g[j].Depth))
					}
					slices.Sort(signature)
					return signature
				}
				if !slices.Equal(inputs(x, left), inputs(y, right)) {
					t.Fatalf("seed %d capability %d changed input requirements", seed, i)
				}
				for _, id := range x.Inputs {
					if left[id].Group != x.Group {
						t.Fatal("unexpected cross-group input")
					}
				}
				if !slices.Equal(x.Inputs, y.Inputs) {
					changed++
				}
			}
		}
		if changed == 0 {
			t.Fatalf("sharing did not vary at scale %d", n)
		}
	}
}

func TestTypedExample(t *testing.T) {
	c := scenario(t, "examples/market.yaml")
	w := market(t, c)
	if !slices.Equal(w.Capabilities[0].Inputs, []int{2, 3}) || !slices.Equal(w.Capabilities[1].Inputs, []int{2, 4}) || !slices.Equal(w.Capabilities[2].Inputs, []int{5}) || w.Stats.Report.Nested != 1 {
		t.Fatal("wrong template dependencies")
	}
	if !slices.Equal(w.Stats.Providers, c.Supply.Quotas) {
		t.Fatal("wrong quotas")
	}
	for i, a := range w.Agents {
		if len(a.Services) != c.Supply.Sizes[i] {
			t.Fatal("wrong row")
		}
	}
	a := w.Analysis.Agents[0]
	if len(a.Profiles) != 3 || a.Profiles[1].Regular[0].Probability != .75 || a.Profiles[1].Regular[1].Probability != .25 || a.Profiles[2].Regular[0].ID != 2 || a.Rate != 2*w.Analysis.Agents[1].Rate {
		t.Fatal("preference interpolation or activity")
	}
	for _, r := range w.Requests {
		if r.Agent == 0 && ((r.At < 2*second && r.Capability != 0) || (r.At >= 5*second && r.Capability != 2)) {
			t.Fatal("wrong preference phase", r)
		}
		if r.Agent >= 6 {
			t.Fatal("inactive requester")
		}
	}
	if len(w.Changes) != 1 || w.Changes[0].At != 2*second || w.Changes[0].Duration != 3*second || math.Abs(w.Changes[0].Delta+2*math.Sqrt(.2)) > 1e-10 {
		t.Fatal(w.Changes)
	}
	c.Workflow.Templates[0].Inputs[0].Output = "unknown"
	if _, err := generate(c); err == nil {
		t.Fatal("missing category accepted")
	}
}

func TestUniformWithinPrimary(t *testing.T) {
	c := scenario(t, "defaults.yaml")
	c.Agents = 10000
	c.Scale.CapabilityExponent = 0
	c.Scale.GroupExponent = 0
	c.Scale.CommunityExponent = 0
	// Equal-sized pools isolate the within-group sampler from community selection.
	c.Affinity.Primary = 0
	c.Affinity.Groups = 4
	c.Affinity.Common = 20
	c.Affinity.Related = 20
	c.Supply.Count = 1
	c.Supply.Local = 0
	c.Supply.Related = 1
	c.Demand.Rate = 0
	for _, v := range []float64{0, 1} {
		c.Supply.Specialization = v
		w := market(t, c)
		sum := 0.0
		for j, h := range w.Communities {
			for _, g := range h.Groups {
				counts := make([]int, len(w.Capabilities))
				total := 0
				for _, a := range w.Agents {
					id := a.Services[0].Capability
					if a.Community == j && w.Capabilities[id].Group == g {
						counts[id]++
						total++
					}
				}
				if total == 0 {
					t.Fatal("empty group")
				}
				sum += float64(slices.Max(counts)) / float64(total)
			}
		}
		peak := sum / 40
		t.Logf("specialization %.1f, mean top share %.4f", v, peak)
		if peak > .3 || peak < .2 {
			t.Fatal("candidate order bias")
		}
	}
}

func TestMatchedQuality(t *testing.T) {
	c := scenario(t, "defaults.yaml")
	c.Duration = 5
	c.Demand.Professional = 0 // Only Any demand is independent of the held services.
	matches := 0
	for seed := range 30 {
		c.Seed = uint64(seed)
		c.Supply.Specialization = .4
		a := market(t, c)
		c.Supply.Specialization = 0
		b := market(t, c)
		if !slices.Equal(a.Requests, b.Requests) {
			t.Fatal("supply changed demand")
		}
		for i, x := range a.Agents {
			for j, v := range x.Services {
				for k, y := range b.Agents[i].Services {
					if v.Capability == y.Capability {
						matches++
						if !slices.Equal(v.CIs, y.CIs) || a.Analysis.Agents[i].Factors[j] != b.Analysis.Agents[i].Factors[k] {
							t.Fatalf("seed %d agent %d capability %d changed quality", seed, i, v.Capability)
						}
					}
				}
			}
		}
	}
	t.Logf("identical factors for %d common pairs", matches)
	if matches < 10000 {
		t.Fatal("insufficient matching pairs")
	}
}

func TestDynamics(t *testing.T) {
	c := scenario(t, "defaults.yaml")
	c.Demand.Professional = 0 // Exercise drift over the full Any population.
	c.Supply.Range = []int{3, 10}
	c.Demand.Activity = []float64{.1, 1.9}
	c.Demand.Dynamic = .5
	c.Demand.Drift = .2
	c.Demand.Strength = .2
	c.Quality.Types = []float64{.3, .3, .4}
	c.Quality.Shifts = []float64{-2, 1}
	c.Quality.DurationRange = []int{1, 4}
	c.Quality.Rate = 1
	c.Quality.Dynamic = 1
	c.Duration = 10
	a := market(t, c)
	used := map[string]bool{}
	for _, x := range a.Changes {
		used[x.Type] = true
		if x.Type == "step" && x.Duration != 0 || x.Type != "step" && (x.Duration < second || x.Duration > 4*second) {
			t.Fatal(x)
		}
		shift := x.Delta / math.Sqrt(c.componentWeight(slices.Index(scopes, x.Scope)))
		if math.Abs(shift+2) > 1e-9 && math.Abs(shift-1) > 1e-9 {
			t.Fatal("unexpected shift", shift)
		}
	}
	var total float64
	varied := 0
	for _, v := range a.Analysis.Agents {
		total += v.Rate
		if len(v.Profiles) > 1 {
			varied++
		}
		for _, p := range v.Profiles {
			sum := 0.0
			for _, x := range p.Regular {
				sum += x.Probability
			}
			if math.Abs(sum-1) > 1e-9 {
				t.Fatal(sum)
			}
		}
	}
	if len(used) != 3 || varied < 300 || varied > 500 || math.Abs(total-200) > 1e-8 || len(a.Stats.Report.PortfolioSizes) < 5 {
		t.Fatal(used, varied, total)
	}
	c.Quality.Shifts = []float64{1}
	b := market(t, c)
	if len(a.Changes) != len(b.Changes) || !slices.Equal(a.Requests, b.Requests) {
		t.Fatal("quality shifts affected schedule")
	}
	for j, x := range a.Changes {
		y := b.Changes[j]
		x.Delta = y.Delta
		if x != y {
			t.Fatal("changed proposal timing")
		}
	}
	c.Demand.Persistence = 0
	b = market(t, c)
	for i, x := range a.Analysis.Agents {
		if !reflect.DeepEqual(x.Profiles, b.Analysis.Agents[i].Profiles) {
			t.Fatal("persistence changed long-term preference")
		}
	}
}

func TestConstraints(t *testing.T) {
	cases := []string{
		"agents: 100\nscale: {communities: 10, community_exponent: 0}\ntopology: {mixing_ratio: 0, mean_degree: 16}",
		"topology: {edges: [[0,1],[1,0]]}", "topology: {edges: [[0,1000]]}", "topology: {edges: [[2,2]]}",
		"supply: {per_provider_range: [7, 2]}", "workflow: {branch_weights: [0,0]}",
		"affinity: {require_related: true, capabilities_per_community: 100}",
		"quality: {type_weights: [0.2,0.2,0.2]}", "demand: {activity_range: [1,0]}",
		"quality: {schedule: [{agent: 0, scope: group, target: 100, type: step, shift: 1}]}",
		"demand: {profiles: [{agent: 1, weights: [0,1]}]}",
	}
	for _, v := range cases {
		c, err := readConfig([]byte("version: 1\n" + v))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := generate(c); err == nil {
			t.Fatalf("accepted %s", v)
		}
	}
	c := scenario(t, "examples/market.yaml")
	c.Quality.Schedule = append(c.Quality.Schedule, c.Quality.Schedule[0])
	if _, err := generate(c); err == nil {
		t.Fatal("accepted overlapping temporary changes")
	}
	c = scenario(t, "defaults.yaml")
	c.Affinity.Common = 100
	c.Demand.Related = .1
	c.Supply.Related = .1
	w := market(t, c)
	m := w.Stats.Report
	if m.EmptyRelated != 10 || m.DemandFallbacks != 1000 || m.SupplyFallbacks == 0 {
		t.Fatal("missing fallback counters")
	}
}

func TestDeployment(t *testing.T) {
	dir := t.TempDir()
	runCLI := func(args ...string) error { return run(args, io.Discard, io.Discard) }
	if err := runCLI("all", "-config", "examples/market.yaml", "-dir", dir, "-deploy-dir", filepath.Join(dir, "first")); err != nil {
		t.Fatal(err)
	}
	if err := runCLI("deploy", "-dir", dir); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(runCLI("deploy", "-dir", dir, "-force"), os.ErrExist) {
		t.Fatal("existing deployment replaced")
	}
	read := func(path string) []byte {
		var result []byte
		for _, base := range []string{"first", "deployment"} {
			data, err := os.ReadFile(filepath.Join(dir, base, path))
			if err != nil {
				t.Fatal(err)
			}
			if result != nil && !bytes.Equal(result, data) {
				t.Fatal("deployment differs", path)
			}
			result = data
		}
		return result
	}
	var d document
	if err := d.load(filepath.Join(dir, "workload.json")); err != nil {
		t.Fatal(err)
	}
	var topo initialTopology
	if err := json.Unmarshal(read("topology.json"), &topo); err != nil {
		t.Fatal(err)
	}
	if topo.Agents != 8 || len(topo.Edges) != 12 || topo.Hash != d.Hash {
		t.Fatal(topo)
	}
	wc := d.Workload
	for _, e := range topo.Edges {
		if !slices.Contains(wc.Agents[e[0]].Contacts, e[1]) {
			t.Fatal("bad edge")
		}
	}
	total := 0
	for i, a := range wc.Agents {
		path := fmt.Sprintf("nodes/%06d/", i)
		data := read(path + "config.json")
		var cfg nodeConfig
		if err := json.Unmarshal(data, &cfg); err != nil {
			t.Fatal(err)
		}
		if cfg.ID != i || cfg.Hash != d.Hash || !slices.Equal(cfg.Contacts, a.Contacts) || len(cfg.Services) != len(a.Services) {
			t.Fatal(cfg)
		}
		if i == 0 && !slices.Equal(cfg.Contacts, []int{1, 2, 3}) {
			t.Fatal("wrong neighbors")
		}
		for _, field := range []string{"initial_logit", "analysis", "changes", "seed", "profiles", "statistics", "community"} {
			if strings.Contains(string(data), fmt.Sprintf("%q:", field)) {
				t.Fatal("private field leaked", field)
			}
		}
		var expected bytes.Buffer
		for _, r := range wc.Requests {
			if r.Agent == i {
				if err := encodeRoot(json.NewEncoder(&expected), r); err != nil {
					t.Fatal(err)
				}
			}
		}
		requests := read(path + "requests.jsonl")
		if !bytes.Equal(requests, expected.Bytes()) {
			t.Fatal("different node schedule")
		}
		scan := bufio.NewScanner(bytes.NewReader(requests))
		for scan.Scan() {
			total++
		}
		if scan.Err() != nil {
			t.Fatal(scan.Err())
		}
	}
	if total != len(wc.Requests) {
		t.Fatal("lost roots")
	}
}

func TestMarketScaling(t *testing.T) {
	seeds := 1
	if os.Getenv("FOUNT_EXTENDED_TESTS") == "full" {
		seeds = 30
	}
	for _, n := range []int{100, 1000, 10000} {
		c := scenario(t, "defaults.yaml")
		c.Agents = n
		c.Demand.Professional = 0 // Count consecutive Any requests.
		var misses, localMiss, localCount, roots, blank, empty, unique int
		var within, across float64
		for seed := range seeds {
			c.Seed = uint64(seed)
			w := market(t, c)
			st := w.Stats
			r := st.Report
			if r.Nested == 0 && n >= 1000 {
				t.Fatal("no nested entries")
			}
			if r.Within == nil || r.Across == nil {
				t.Fatal("missing quality sample")
			}
			within += *r.Within
			across += *r.Across
			empty += r.EmptyRelated
			unique += r.GroupSets
			if st.Roots != 12*n || st.NoExternal != 0 || r.StagePairs != 11*n || r.TargetPairs != 11*n || r.Proposals != r.Skipped+r.NoEffect+st.Changes {
				t.Fatal("incorrect timeline counts")
			}
			for i, x := range w.Analysis.Agents {
				if len(x.Stages) != 12 || len(x.Profiles) != 1 {
					t.Fatal("missing analysis")
				}
				if x.Coverage.Outside == 12 {
					blank++
				}
				if i < 10 {
					for _, e := range x.Profiles[0].Regular {
						if w.Communities[w.Agents[i].Community].category(e.ID) == 2 {
							t.Fatal("unexpected regular target")
						}
					}
				}
			}
			local := r.ByCategory["local"]
			localCount += local.Outside + local.Single + local.Multiple
			localMiss += local.Outside
			roots += st.Roots
			misses += st.Outside
			if seed == 0 {
				t.Log(n, seed, st.Roots, st.Multiple, st.Single, st.Outside, st.Changes)
			}
		}
		within /= float64(seeds)
		across /= float64(seeds)
		t.Logf("n=%d seeds=%d groups=%.2f empty=%d misses=%d/%d local=%d/%d other=%d/%d all_miss=%d within=%.4f across=%.4f", n, seeds, float64(unique)/float64(seeds), empty, misses, roots, localMiss, localCount, misses-localMiss, roots-localCount, blank, within, across)
		if empty != 0 || n >= 1000 && (localMiss*10 > localCount || localMiss*(roots-localCount) >= (misses-localMiss)*localCount || math.Abs(within-.5) > .1 || math.Abs(across-.2) > .1) {
			t.Fatal("unexpected coverage or correlation")
		}
	}
}

func TestQuotasAndFixedTopology(t *testing.T) {
	c := scenario(t, "examples/market.yaml")
	c.Supply.Quotas = nil
	c.Supply.Popularity = []float64{1, 0, 0, 0, 0, 0}
	w := market(t, c)
	if !slices.Equal(w.Stats.Providers, []int{6, 2, 2, 2, 2, 2}) || w.Stats.Report.Reach[0] != 3 {
		t.Fatal(w.Stats)
	}
	c.Topology.Edges = &[][]int{}
	isolated := market(t, c)
	if isolated.Stats.Report.Isolated != 8 || isolated.Stats.Outside != len(w.Requests) || !slices.Equal(isolated.Requests, w.Requests) || !slices.Equal(isolated.Changes, w.Changes) {
		t.Fatal("rewiring changed business or schedules")
	}
	c.Supply.Quotas = []int{2, 3, 3, 2, 3, 3}
	if _, err := generate(c); err == nil {
		t.Fatal("conflicting quotas accepted")
	}
	c.Supply.Popularity = nil
	c.Supply.Quotas[0]++
	if _, err := generate(c); err == nil {
		t.Fatal("overcommitted capacity accepted")
	}
	c = scenario(t, "examples/market.yaml")
	c.Scale.Groups = 3
	if _, err := generate(c); err == nil {
		t.Fatal("unused group accepted")
	}
}

func TestQualityEndpoints(t *testing.T) {
	c := scenario(t, "examples/market.yaml")
	w := market(t, c)
	for _, x := range w.Stats.Report.Spread {
		if x.Moved != 0 || x.InitialGap != x.FinalGap {
			t.Fatal("temporary shift did not expire", x)
		}
	}
	v := w.Agents[2].Services[0]
	shift := 50.0
	for i, a := range w.Agents {
		if i == 2 {
			continue
		}
		for _, x := range a.Services {
			if x.Capability == v.Capability && x.CIs[0].Logit < v.CIs[0].Logit {
				shift = -50
			}
		}
	}
	c.Quality.Schedule = []plannedChange{{Agent: 2, Target: v.Capability, Scope: "capability", Type: "ramp", Duration: 2, At: 1, Shift: shift}}
	b := market(t, c)
	if b.Stats.Report.Spread[v.Capability].Moved < 2 || !slices.Equal(w.Requests, b.Requests) {
		t.Fatal("ramp did not alter ordering independently")
	}
}
