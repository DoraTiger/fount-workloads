package workload

import (
	"slices"
)

// Summaries describe observed roots. An absent sample is not an observed zero.
type sampleSummary struct {
	Count int     `json:"count"`
	Mean  float64 `json:"mean"`
	P10   float64 `json:"p10"`
	P50   float64 `json:"p50"`
	P90   float64 `json:"p90"`
}

func summarizeSample(values []float64) *sampleSummary {
	n := len(values)
	if n == 0 {
		return nil
	}
	slices.Sort(values)
	var sum float64
	for _, v := range values {
		sum += v
	}
	return &sampleSummary{n, sum / float64(n), values[(n-1)/10], values[(n-1)/2], values[(9*n-1)/10]}
}

func ratio(num, den int) *float64 {
	if den == 0 {
		return nil
	}
	v := float64(num) / float64(den)
	return &v
}

type businessReport struct {
	Requesters int            `json:"requesters"`
	Volume     *sampleSummary `json:"requests_per_requester"`
	Distinct   *sampleSummary `json:"distinct_targets"`
	Groups     *sampleSummary `json:"distinct_groups"`
	TopShare   *sampleSummary `json:"top_target_share"`
	Repeats    int            `json:"repeat_requests"`
	RepeatRate *float64       `json:"repeat_rate"`
	Between    *sampleSummary `json:"intervening_requests"`
	Elapsed    *sampleSummary `json:"repeat_seconds"`

	First         int      `json:"new_targets_after_first"`
	Linked        int      `json:"linked_first_targets"`
	Direct        int      `json:"direct_first_targets"`
	LinkedRate    *float64 `json:"linked_first_rate"`
	DirectRate    *float64 `json:"direct_first_rate"`
	Participants  int      `json:"linked_requesters"`
	Participation *float64 `json:"linked_requester_rate"`
	LinkedBins    [4]int   `json:"linked_candidate_bins"`
	Different     int      `json:"different_adjacent_pairs"`
	Shared        int      `json:"shared_dependency_pairs"`
	SharedRate    *float64 `json:"shared_dependency_rate"`

	EntryRoots    int         `json:"entry_requests"`
	EntryRate     *float64    `json:"entry_request_rate"`
	UsedEntries   int         `json:"requested_entries"`
	EntryCoverage *float64    `json:"entry_coverage"`
	RootDepths    map[int]int `json:"requests_by_depth"`
	ReachSum      int         `json:"dependency_total"`
	MeanReach     *float64    `json:"mean_dependencies"`
}

// Walk only requested targets and entries. A diamond contributes one
// dependency per reachable type, regardless of the number of paths.
func (w *Workload) dependencySets() [][]int {
	m := &w.Stats.Report
	sets := make([][]int, len(w.Capabilities))
	marked := make([]int, len(sets))
	for id, c := range w.Capabilities {
		if !c.Entry && m.Requested[id] == 0 {
			continue
		}
		stack := slices.Clone(c.Inputs)
		for len(stack) > 0 {
			v := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if marked[v] == id+1 {
				continue
			}
			marked[v] = id + 1
			sets[id] = append(sets[id], v)
			stack = append(stack, w.Capabilities[v].Inputs...)
		}
		if c.Entry {
			m.Reach[id] = len(sets[id])
		}
	}
	return sets
}

func (w *Workload) businessStats() *businessReport {
	b := &businessReport{RootDepths: map[int]int{}}
	m := &w.Stats.Report
	deps := w.dependencySets()
	for id, n := range m.Requested {
		if n == 0 {
			continue
		}
		c := w.Capabilities[id]
		b.RootDepths[c.Depth] += n
		b.ReachSum += n * len(deps[id])
		if c.Entry {
			b.EntryRoots += n
			b.UsedEntries++
		}
	}
	byAgent := make([][]int, len(w.Agents))
	for j, r := range w.Requests {
		byAgent[r.Agent] = append(byAgent[r.Agent], j)
	}
	var volume, distinct, groups, top, between, elapsed []float64
	for i, indices := range byAgent {
		if len(indices) == 0 {
			continue
		}
		b.Requesters++
		type visits struct{ count, last int }
		history := map[int]visits{}
		touched := map[int]bool{}
		direct := map[int]bool{}
		// A value of k+1 means the dependency occurred in root k.
		lastParent := map[int]int{}
		peak, prev := 0, -1
		linked := false
		for k, index := range indices {
			r := w.Requests[index]
			id := r.Capability
			c := w.Capabilities[id]
			touched[c.Group] = true
			v := history[id]
			if v.count > 0 {
				b.Repeats++
				between = append(between, float64(k-v.last-1))
				elapsed = append(elapsed, float64(r.At-w.Requests[indices[v.last]].At)/float64(Second))
			} else if k > 0 {
				b.First++
				if lastParent[id] > 0 {
					linked = true
					b.Linked++
					if direct[id] {
						b.Direct++
					}
					stage := w.Analysis.Agents[i].Stages[r.Sequence]
					b.LinkedBins[candidateBin(stage.Candidates)]++
				}
			}
			v.count++
			v.last = k
			history[id] = v
			peak = max(peak, v.count)
			different := k > 0 && prev != id
			if different {
				b.Different++
			}
			shared := false
			for _, d := range deps[id] {
				if different && lastParent[d] == k {
					shared = true
				}
				lastParent[d] = k + 1
			}
			if shared {
				b.Shared++
			}
			for _, d := range c.Inputs {
				direct[d] = true
			}
			prev = id
		}
		if linked {
			b.Participants++
		}
		volume = append(volume, float64(len(indices)))
		distinct = append(distinct, float64(len(history)))
		groups = append(groups, float64(len(touched)))
		top = append(top, float64(peak)/float64(len(indices)))
	}
	b.Volume = summarizeSample(volume)
	b.Distinct = summarizeSample(distinct)
	b.Groups = summarizeSample(groups)
	b.TopShare = summarizeSample(top)
	b.Between = summarizeSample(between)
	b.Elapsed = summarizeSample(elapsed)
	b.RepeatRate = ratio(b.Repeats, len(w.Requests))
	b.LinkedRate = ratio(b.Linked, b.First)
	b.DirectRate = ratio(b.Direct, b.First)
	b.Participation = ratio(b.Participants, b.Requesters)
	b.SharedRate = ratio(b.Shared, b.Different)
	b.EntryRate = ratio(b.EntryRoots, len(w.Requests))
	b.EntryCoverage = ratio(b.UsedEntries, m.Entries)
	b.MeanReach = ratio(b.ReachSum, len(w.Requests))
	return b
}
