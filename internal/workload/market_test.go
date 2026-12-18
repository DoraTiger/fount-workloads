package workload

import (
	"math"
	"reflect"
	"slices"
	"testing"

	"github.com/DoraTiger/fount-workloads/internal/config"
)

func TestInvariants(t *testing.T) {
	for _, n := range []int{100, 1000, 10000} {
		c, err := config.Read(config.Defaults())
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
			if e.Sequence != seq[e.Agent] || e.At < 0 || e.At >= c.Duration*Second || counts[e.Capability] < 2 {
				t.Fatal(e)
			}
			seq[e.Agent]++
		}
	}
}

func TestIndependentStreams(t *testing.T) {
	c, err := config.Read(config.Defaults())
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
		if e.Scope != "agent" || e.At < seen[e.Agent] || e.At >= c.Duration*Second {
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

func TestMinimumSupply(t *testing.T) {
	c, err := config.Read(config.Defaults())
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
