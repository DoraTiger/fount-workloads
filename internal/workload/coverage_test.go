package workload

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"testing"

	"github.com/DoraTiger/fount-workloads/internal/config"
)

func coverageScenario(t *testing.T, mode string, n int) config.Config {
	t.Helper()
	data := fmt.Sprintf("version: 1\nagents: %d\nscale: {mode: %s}\n", n, mode)
	// The diversified preset has one community at 100 participants.
	if mode == "diversified" && n == 100 {
		data += "topology: {mixing_ratio: 0}\n"
	}
	c, err := config.Read([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	c.Demand.Professional = 0 // This scenario uses Any-only requests.
	return c
}

func TestMarketModesAndPools(t *testing.T) {
	for _, tc := range []struct {
		mode    string
		n, g, h int
	}{{"combined", 316, 18, 32}, {"fixed", 100, 10, 32}, {"diversified", 1000, 32, 100}} {
		c := coverageScenario(t, tc.mode, 10000)
		z, err := c.Resolve()
		if err != nil || z.Capabilities != tc.n || z.Groups != tc.g || z.Communities != tc.h {
			t.Fatal(tc, z, err)
		}
	}
	c, err := config.Read([]byte("version: 1\nscale: {mode: fixed, community_exponent: 0}\n"))
	if err != nil || c.Scale.CommunityExponent != 0 || c.Scale.CapabilityExponent != 0 {
		t.Fatal(c.Scale, err)
	}
	a := market(t, c)
	c.Affinity.Related = 3
	b := market(t, c)
	for h, x := range b.Communities {
		y := a.Communities[h]
		if len(x.Related) != 3 || len(y.Related) != 16 || !slices.Equal(x.Common, y.Common) || !slices.Equal(x.Groups, y.Groups) {
			t.Fatal("pool size changed common set or group membership")
		}
		for _, id := range x.Related {
			if !slices.Contains(y.Related, id) || slices.Contains(x.Common, id) {
				t.Fatal("invalid pool member")
			}
		}
	}
	c.Affinity.Related = 0
	w := market(t, c)
	if w.Stats.Report.EmptyRelated != 10 || w.Stats.Related != 0 || w.Stats.Report.ByCategory["related"] != (coverage{}) {
		t.Fatal("disabled pool still present")
	}
	for _, item := range []string{"affinity: {related_capabilities_per_community: -1}", "scale: {mode: unknown}", "coverage: {target: [1,0,0]}", "coverage: {target: [0.2,0.4,0.4,-0.1]}", "coverage: {target: [0.1,0.2,0.2,0.1]}", "coverage: {tolerance: -1}"} {
		bad, e := config.Read([]byte("version: 1\n" + item))
		if e == nil {
			_, e = bad.Resolve()
		}
		if e == nil {
			t.Fatalf("invalid config accepted %s", item)
		}
	}
}

func TestCalibration(t *testing.T) {
	c := coverageScenario(t, "combined", 1000)
	c.Demand.Drift = .05
	c.Demand.Arrival = "poisson"
	c.Demand.Activity = []float64{.25, 2}
	c.Demand.Strength = .3
	base := market(t, c)
	c.Coverage.Target = []float64{.1, .2, .4, .3}
	c.Coverage.Tolerance = 0
	w := market(t, c)
	f := w.Stats.Report.Fit
	if f == nil || gap(f.Expected, c.Coverage.Target) > 1e-6 || gap(f.Actual, c.Coverage.Target) > .04 || f.WithinTolerance || gap(f.Before, c.Coverage.Target) < .02 {
		t.Fatal(f)
	}
	if !reflect.DeepEqual(base.Agents, w.Agents) || !slices.Equal(base.Changes, w.Changes) || len(w.Requests) != len(base.Requests) {
		t.Fatal("calibration changed the market")
	}
	for j, v := range w.Requests {
		orig := base.Requests[j]
		i, k := v.Agent, v.Sequence
		if v.At != orig.At || i != orig.Agent || k != orig.Sequence || base.Analysis.Agents[i].Stages[k].Occasional != w.Analysis.Agents[i].Stages[k].Occasional {
			t.Fatal("arrival or occasional draw changed")
		}
	}
	for i, a := range w.Analysis.Agents {
		com := w.Communities[w.Agents[i].Community]
		for j, p := range a.Profiles {
			var diff [3]float64
			for _, v := range base.Analysis.Agents[i].Profiles[j].Regular {
				diff[com.category(v.ID)] += v.Probability
			}
			for _, v := range p.Regular {
				diff[com.category(v.ID)] -= v.Probability
			}
			for _, x := range diff {
				if math.Abs(x) > 1e-10 {
					t.Fatal("source mass changed", diff)
				}
			}
		}
	}
	rerun := market(t, c)
	if !slices.Equal(w.Requests, rerun.Requests) || *f != *rerun.Stats.Report.Fit {
		t.Fatal("unstable calibrated workload")
	}
}

func TestMarketOnlyCalibration(t *testing.T) {
	c := coverageScenario(t, "combined", 100)
	c.Demand.Scope = nil // Exercise the unrestricted, market-only reference scenario.
	c.Demand.Local = 0
	c.Demand.Related = 0
	c.Coverage.Target = []float64{.1, .2, .4, .3}
	w := market(t, c)
	if gap(w.Stats.Report.Fit.Actual, c.Coverage.Target) > .06 || w.Stats.Report.Occasional != w.Stats.Roots {
		t.Fatal(w.Stats.Report.Fit)
	}
	c.Topology.Edges = &[][]int{}
	if _, err := generate(c); err == nil {
		t.Fatal("accepted missing candidate classes")
	}
	c.Coverage.Target = []float64{1, 0, 0, 0}
	if x := market(t, c); x.Stats.Outside != x.Stats.Roots {
		t.Fatal("wrong isolated scenario")
	}
	c.Demand.Rate = 0
	if _, err := generate(c); err == nil {
		t.Fatal("calibrated empty schedule")
	}
}

func TestCoverageFitKnownMass(t *testing.T) {
	cells := []cell{{shares{1, 0, 0, 0}, 1}, {shares{0, .5, .5, 0}, 3}}
	f, err := fitCoverage(cells, []float64{.25, .25, .5, 0})
	if err != nil || f.Before != (shares{.25, .375, .375, 0}) || math.Abs(f.Multipliers[2]/f.Multipliers[1]-2) > 1e-6 {
		t.Fatal(f, err)
	}
	if _, err := fitCoverage(cells, []float64{.5, .25, .25, 0}); err == nil {
		t.Fatal("failed to detect locked mass")
	}
}
