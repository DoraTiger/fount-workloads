package workload

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/DoraTiger/fount-workloads/internal/config"
)

func rootScenario(t *testing.T, n int) config.Config {
	t.Helper()
	c, err := config.Read([]byte(fmt.Sprintf("version: 1\nagents: %d\n", n)))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// Recount slots and dependencies directly from the two frozen inputs.
func compareRoots(t *testing.T, base, w *Workload) originReport {
	t.Helper()
	if !reflect.DeepEqual(base.Agents, w.Agents) || !reflect.DeepEqual(base.Capabilities, w.Capabilities) || !reflect.DeepEqual(base.Communities, w.Communities) || !slices.Equal(base.Changes, w.Changes) || len(base.Requests) != len(w.Requests) {
		t.Fatal("changed market, quality or clock")
	}
	var o originReport
	o.Target = int(math.Round(float64(len(w.Requests)) * w.Config.Demand.Professional))
	for j, r := range w.Requests {
		x := base.Requests[j]
		if x.At != r.At || x.Agent != r.Agent || x.Sequence != r.Sequence {
			t.Fatal("changed slot", j)
		}
		a := w.Agents[r.Agent]
		for _, s := range a.Services {
			if len(w.Capabilities[s.Capability].Inputs) > 0 {
				o.Eligible++
				break
			}
		}
		if r.Origin != "professional" {
			if r.Origin != "any" || !w.eligible(r.Agent, r.Capability) {
				t.Fatal("invalid Any", r)
			}
			o.Any++
			if w.initialCandidates(r.Agent, r.Capability) == 0 {
				o.AnyCandidates.Outside++
			}
			continue
		}
		o.Professional++
		inputs := w.Capabilities[r.Capability].Inputs
		if len(inputs) == 0 || !w.has(r.Agent, r.Capability) {
			t.Fatal("invalid professional root", r)
		}
		full := true
		for _, id := range inputs {
			o.Inputs.Inputs++
			if w.has(r.Agent, id) {
				o.Inputs.Self++
			}
			if w.initialCandidates(r.Agent, id) == 0 {
				full = false
				o.Inputs.Candidates.Outside++
			}
		}
		if full {
			o.Inputs.Full++
		}
	}
	p := w.Stats.Report.Origins
	if p == nil || o.Target != p.Target || o.Eligible != p.Eligible || o.Professional != min(o.Eligible, o.Target) || p.Professional != o.Professional || p.Any != o.Any || o.AnyCandidates.Outside != p.AnyCandidates.Outside || p.Inputs.Inputs != o.Inputs.Inputs || p.Inputs.Full != o.Inputs.Full || p.Inputs.Self != o.Inputs.Self || p.Inputs.Candidates.Outside+p.Inputs.Candidates.NoExternal != o.Inputs.Candidates.Outside {
		t.Fatal("wrong origin counts", p, o)
	}
	return *p
}

func TestLocalOrigins(t *testing.T) {
	for _, n := range []int{16, 32, 64} {
		c := rootScenario(t, n)
		if c.Demand.Professional != .7 || c.Topology.Degree != min(16, float64(n)/2) || (c.Topology.Mixing == 0) != (n == 16) {
			t.Fatal(c)
		}
		c.Demand.Professional = 0
		base := market(t, c)
		for _, r := range base.Requests {
			if r.Origin != "any" {
				t.Fatal("missing Any origin")
			}
		}
		for _, v := range []float64{.01, .7, 1} {
			c.Demand.Professional = v
			w := market(t, c)
			compareRoots(t, base, w)
			if _, err := w.CheckedStats(); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, yaml := range []string{"demand: {professional_ratio: -0.1}", "demand: {professional_ratio: 1.01}", "topology: {mean_degree: 16}", "topology: {mixing_ratio: 0.2}"} {
		c, err := config.Read([]byte("version: 1\nagents: 16\n" + yaml))
		if err == nil {
			_, err = generate(c)
		}
		if err == nil {
			t.Fatal("accepted", yaml)
		}
	}
	c := rootScenario(t, 16)
	c.Demand.Professional = 1
	c.Workflow.Depth = 0
	w := market(t, c)
	if v := w.Stats.Report.Origins; v.Professional != 0 || v.Any != 192 || v.Inputs.OneHop != nil {
		t.Fatal(v)
	}
	c.Demand.Rate = 0
	w = market(t, c)
	if w.Stats.Report.Origins.Share != nil {
		t.Fatal("rate for empty market")
	}
	if _, err := w.CheckedStats(); err != nil {
		t.Fatal(err)
	}
}

func TestOriginCalibration(t *testing.T) {
	c := rootScenario(t, 1000)
	c.Demand.Arrival = "poisson"
	c.Demand.Drift = .05
	c.Demand.Activity = []float64{.1, 2}
	c.Supply.Ratio = .85
	natural := market(t, c)
	c.Coverage.Target = []float64{.1, .2, .4, .3}
	calibrated := market(t, c)
	if _, err := calibrated.CheckedStats(); err != nil {
		t.Fatal(err)
	}
	m := calibrated.Stats.Report
	o := m.Origins
	for i, x := range m.Fit.Actual {
		if x != float64(o.AnyBins[i])/float64(o.Any) {
			t.Fatal("wrong denominator")
		}
	}
	for i, r := range natural.Requests {
		x := calibrated.Requests[i]
		if x.Origin != r.Origin || x.At != r.At || r.Origin == "professional" && r != x {
			t.Fatal("calibration changed local work")
		}
	}
	c = rootScenario(t, 16)
	c.Demand.Professional = 1
	c.Coverage.Target = []float64{0, 0, 0, 1}
	if _, err := generate(c); err == nil || !strings.Contains(err.Error(), "Any") {
		t.Fatal(err)
	}
}
