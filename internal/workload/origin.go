package workload

import (
	"math"
)

type originReport struct {
	Target        int                `json:"target_professional"`
	Eligible      int                `json:"eligible_slots"`
	Professional  int                `json:"professional"`
	Any           int                `json:"any"`
	Share         *float64           `json:"professional_ratio"`
	AnyCandidates coverage           `json:"any_candidates"`
	AnyBins       [4]int             `json:"any_candidate_bins"`
	Inputs        professionalCounts `json:"professional_dependencies"`
}

func (w *Workload) hasComposite(i int) bool {
	for _, s := range w.Agents[i].Services {
		if len(w.Capabilities[s.Capability].Inputs) > 0 {
			return true
		}
	}
	return false
}

func (w *Workload) compositeServices(i int) []int {
	var ids []int
	for _, s := range w.Agents[i].Services {
		if len(w.Capabilities[s.Capability].Inputs) > 0 {
			ids = append(ids, s.Capability)
		}
	}
	return ids
}

func (w *Workload) professionalTarget(total int) int {
	return int(math.Round(w.Config.Demand.Professional * float64(total)))
}

// Reserve local roots before calibrating Any demand. Sequential sampling
// without replacement gives every eligible slot the same inclusion chance.
func (w *Workload) localRoots(plans []plannedRequests) {
	total, eligible := 0, 0
	choices := make([][]int, len(plans))
	for j, p := range plans {
		if len(p.times) == 0 {
			continue
		}
		total += len(p.times)
		choices[j] = w.compositeServices(p.agent)
		if len(choices[j]) > 0 {
			eligible += len(p.times)
		}
	}
	left := min(w.professionalTarget(total), eligible)
	pick := rng(w.Config, originStream, 0)
	for j := range plans {
		p := &plans[j]
		if len(p.times) == 0 {
			continue
		}
		i := p.agent
		a := &w.Analysis.Agents[i]
		a.Stages = make([]stageInfo, len(p.times))
		ids := choices[j]
		var local routine
		if len(ids) > 0 {
			// A requester has a stable preference over its own composite services.
			center := make([]float64, len(ids))
			for k := range center {
				center[k] = 1
			}
			weights := dirichlet(rng(w.Config, localPreferenceStream, i), center, w.Config.Demand.Concentration)
			var pref profile
			for k, id := range ids {
				if weights[k] > 0 {
					pref.Regular = append(pref.Regular, preference{id, weights[k]})
				}
			}
			local = w.routine(pref)
		}
		r := rng(w.Config, localRootStream, i)
		group := -1
		times := p.times
		p.times = times[:0]
		for seq, at := range times {
			selected := false
			if len(ids) > 0 {
				selected = pick.IntN(eligible) < left
				eligible--
			}
			if !selected {
				p.times = append(p.times, at)
				p.sequence = append(p.sequence, seq)
				continue
			}
			left--
			if group < 0 || r.Float64() >= w.Config.Demand.Persistence {
				group = local.groups.sample(r)
			}
			id := local.targets[group].sample(r)
			w.Requests = append(w.Requests, Request{At: at, Agent: i, Sequence: seq, Capability: id, Origin: "professional"})
			a.Stages[seq] = stageInfo{Group: -1, Version: -1}
		}
	}
}
