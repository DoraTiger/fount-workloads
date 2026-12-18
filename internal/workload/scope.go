package workload

import (
	"fmt"
	"slices"

	"github.com/DoraTiger/fount-workloads/internal/config"
)

// These are allowed targets, not observations. Explicit profiles may name
// other targets. Keep those exceptions separate from all automatic draws.
type personalScope struct {
	Core        []int `json:"core"`
	Related     []int `json:"related"`
	Exploration []int `json:"exploration"`
	Explicit    []int `json:"explicit,omitempty"`
}

func (s *personalScope) kind(id int) string {
	switch {
	case slices.Contains(s.Core, id):
		return "core"
	case slices.Contains(s.Related, id):
		return "related"
	case slices.Contains(s.Exploration, id):
		return "exploration"
	case slices.Contains(s.Explicit, id):
		return "explicit"
	}
	return ""
}

func (w *Workload) eligible(i, id int) bool {
	return w.Stats.Providers[id] > 1 || !w.has(i, id)
}

func popularity(d config.Demand, id int) float64 {
	if len(d.Popularity) > 0 {
		return d.Popularity[id]
	}
	return 1
}

// Pick once per active requester, independently of topology, clocks and
// quality. The same community prior applies to request-only agents.
func (w *Workload) personalScope(i int, market distribution, plans []config.ProfileSpec, automatic bool) (*personalScope, distribution) {
	c := w.Config
	d := c.Demand
	h := w.Communities[w.Agents[i].Community]
	s := &personalScope{Core: []int{}, Related: []int{}, Exploration: []int{}}
	used := map[int]bool{}
	blocked := func(id int) bool { return used[id] || !w.eligible(i, id) }
	if automatic && d.Local > 0 {
		// Draw the core by group, without consulting the supply assignment.
		r := rng(c, coreStream, i)
		var groups []int
		byGroup := map[int][]int{}
		for _, id := range h.Common {
			if blocked(id) {
				continue
			}
			g := w.Capabilities[id].Group
			if len(byGroup[g]) == 0 {
				groups = append(groups, g)
			}
			byGroup[g] = append(byGroup[g], id)
		}
		if len(groups) > 0 {
			centers := make([]float64, len(groups))
			for j, g := range groups {
				centers[j] = float64(len(byGroup[g]))
			}
			// Draw one group at a time. Remove exhausted groups, including
			// those with probabilities too small for a floating-point draw.
			weights := dirichlet(r, centers, d.Concentration)
			for len(s.Core) < d.Scope[0] {
				j := weightedIndex(r, weights)
				if j < 0 {
					for k, g := range groups {
						weights[k] = float64(len(byGroup[g]))
					}
					j = weightedIndex(r, weights)
					if j < 0 {
						break
					}
				}
				g := groups[j]
				pool := byGroup[g]
				k := r.IntN(len(pool))
				id := pool[k]
				s.Core = append(s.Core, id)
				used[id] = true
				byGroup[g] = slices.Delete(pool, k, k+1)
				if len(byGroup[g]) == 0 {
					weights[j] = 0
				}
			}
		}
	}
	if automatic && d.Related > 0 {
		r := rng(c, personalRelatedStream, i)
		for _, pool := range [][]int{h.Related, h.Common} {
			for len(s.Related) < d.Scope[1] {
				id := pickUnused(r, pool, blocked)
				if id < 0 {
					break
				}
				s.Related = append(s.Related, id)
				used[id] = true
			}
		}
	}
	for _, p := range plans {
		for id, v := range p.Weights {
			if v > 0 && !blocked(id) {
				s.Explicit = append(s.Explicit, id)
				used[id] = true
			}
		}
	}
	var explore distribution
	if d.Local+d.Related < 1 {
		r := rng(c, exploreStream, i)
		// Use the shared market without copying it for each requester.
		for len(s.Exploration) < d.Scope[2] {
			id := pickUnused(r, market.ids, blocked)
			if id < 0 {
				break
			}
			s.Exploration = append(s.Exploration, id)
			used[id] = true
			explore.add(id, popularity(d, id))
		}
	}
	return s, explore
}

type scopeReport struct {
	Core        *sampleSummary      `json:"core_size"`
	Related     *sampleSummary      `json:"related_size"`
	Exploration *sampleSummary      `json:"exploration_size"`
	Total       *sampleSummary      `json:"total_size"`
	ByKind      map[string]coverage `json:"by_kind"`
}

func (w *Workload) scopeStats() *scopeReport {
	p := &scopeReport{ByKind: map[string]coverage{"core": {}, "related": {}, "exploration": {}, "explicit": {}}}
	var core, related, exploration, total []float64
	for _, a := range w.Analysis.Agents {
		s := a.Scope
		if s == nil {
			continue
		}
		core = append(core, float64(len(s.Core)))
		related = append(related, float64(len(s.Related)))
		exploration = append(exploration, float64(len(s.Exploration)))
		total = append(total, float64(len(s.Core)+len(s.Related)+len(s.Exploration)+len(s.Explicit)))
	}
	p.Core = summarizeSample(core)
	p.Related = summarizeSample(related)
	p.Exploration = summarizeSample(exploration)
	p.Total = summarizeSample(total)
	return p
}

func (w *Workload) checkScope(i int, a agentAnalysis) error {
	limits := w.Config.Demand.Scope
	s := a.Scope
	if (len(limits) > 0 && a.Rate > 0) != (s != nil) {
		return fmt.Errorf("agent %d: unexpected or missing personal scope", i)
	}
	if s == nil {
		return nil
	}
	h := w.Communities[w.Agents[i].Community]
	seen := map[int]bool{}
	for k, ids := range [][]int{s.Core, s.Related, s.Exploration, s.Explicit} {
		if k < 3 && len(ids) > limits[k] {
			return fmt.Errorf("agent %d: personal scope exceeds cap", i)
		}
		for _, id := range ids {
			if id < 0 || id >= len(w.Capabilities) || seen[id] || !w.eligible(i, id) || k == 0 && !h.inside[id] || k == 1 && h.category(id) == 2 || k == 2 && popularity(w.Config.Demand, id) <= 0 {
				return fmt.Errorf("agent %d: invalid personal target %d", i, id)
			}
			seen[id] = true
		}
	}
	for _, id := range s.Explicit {
		allowed := func(p config.ProfileSpec) bool { return p.Agent == i && p.Weights[id] > 0 }
		if !slices.ContainsFunc(w.Config.Demand.Profiles, allowed) && !slices.ContainsFunc(w.Config.Demand.Schedule, allowed) {
			return fmt.Errorf("agent %d: undeclared manual target %d", i, id)
		}
	}
	if a.Occasional > 0 && len(s.Exploration) == 0 {
		return fmt.Errorf("agent %d: missing exploration targets", i)
	}
	return nil
}
