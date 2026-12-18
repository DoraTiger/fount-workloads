package workload

import (
	"math"
	"testing"
)

func TestLatentCorrelation(t *testing.T) {
	c := rootScenario(t, 16)
	c.Quality.Dynamic = 0
	c.Quality.Weights = []float64{1, 0, 0}
	c.Quality.Difficulty = []float64{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	for _, dispersion := range []float64{1, 0} {
		c.Quality.Dispersion = dispersion
		m := market(t, c).Stats.Report
		for _, r := range []*float64{m.Within, m.Across} {
			if r == nil || math.Abs(*r-1) > 1e-12 {
				t.Fatalf("difficulty changed shared latent correlation for dispersion %g", dispersion)
			}
		}
	}
}

// Independently group each request by agent and (for Any) profile version.
// Each group's first observation contributes no pair.
func checkContinuity(t *testing.T, w *Workload) {
	t.Helper()
	type series struct{ agent, version int }
	anyGroups := map[series][]int{}
	proGroups := map[series][]int{}
	actual := map[series][]int{}
	for _, r := range w.Requests {
		group := w.Capabilities[r.Capability].Group
		key := series{r.Agent, 0}
		actual[key] = append(actual[key], group)
		st := w.Analysis.Agents[r.Agent].Stages[r.Sequence]
		if r.Origin == "professional" {
			proGroups[key] = append(proGroups[key], group)
		} else if st.Group >= 0 {
			key.version = st.Version
			anyGroups[key] = append(anyGroups[key], st.Group)
		}
	}
	compare := func(groups map[series][]int, pairs, same int, rate *float64) {
		t.Helper()
		var n, k int
		for _, g := range groups {
			n += len(g) - 1
			for j := 1; j < len(g); j++ {
				if g[j] == g[j-1] {
					k++
				}
			}
		}
		if n != pairs || k != same || n == 0 && rate != nil || n > 0 && (rate == nil || *rate != float64(k)/float64(n)) {
			t.Fatalf("got %d/%d, expected %d/%d", same, pairs, k, n)
		}
	}
	m := w.Stats.Report
	c := m.Continuity
	compare(anyGroups, m.StagePairs, m.StageRepeats, c.AnyRate)
	compare(proGroups, c.ProfessionalPairs, c.ProfessionalRepeats, c.ProfessionalRate)
	compare(actual, m.TargetPairs, m.TargetRepeats, c.TargetRate)
}

func TestStageContinuity(t *testing.T) {
	c := rootScenario(t, 32)
	for _, p := range []float64{0, .7, 1} {
		c.Demand.Professional = p
		checkContinuity(t, market(t, c))
	}
	c.Demand.Rate = 0
	checkContinuity(t, market(t, c))
}
