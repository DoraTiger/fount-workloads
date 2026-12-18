package workload

import (
	"maps"
	"testing"
)

func exampleBusiness() *Workload {
	w := &Workload{Agents: make([]Agent, 3), Capabilities: []Capability{
		{ID: 0, Entry: true, Depth: 2, Inputs: []int{2, 3}},
		{ID: 1, Group: 1, Entry: true, Depth: 2, Inputs: []int{2, 4}},
		{ID: 2, Entry: true, Depth: 1, Inputs: []int{5}},
		{ID: 3}, {ID: 4, Group: 1}, {ID: 5, Group: 1},
	}}
	w.Analysis.Agents = make([]agentAnalysis, len(w.Agents))
	w.Stats.Report = metrics{Reach: map[int]int{}, Requested: make([]int, 6), Entries: 3}
	return w
}

func addRoot(w *Workload, i, id, candidates int, at int64) {
	a := &w.Analysis.Agents[i]
	w.Requests = append(w.Requests, Request{Agent: i, Sequence: len(a.Stages), Capability: id, At: at})
	a.Stages = append(a.Stages, stageInfo{Candidates: candidates})
	w.Stats.Report.Requested[id]++
}

func TestBusinessDesignExample(t *testing.T) {
	w := exampleBusiness()
	for k, id := range []int{0, 2, 2, 3, 4, 1, 5, 0} {
		addRoot(w, 0, id, []int{1, 2, 2, 2, 0, 0, 1, 1}[k], int64(k)*Second+Second/4)
	}
	b := w.businessStats()
	if b.Requesters != 1 || b.Volume.Mean != 8 || b.Distinct.Mean != 6 || b.Groups.Mean != 2 || b.TopShare.Mean != .25 ||
		b.Repeats != 2 || *b.RepeatRate != .25 || *b.Between != (sampleSummary{2, 3, 0, 0, 6}) || *b.Elapsed != (sampleSummary{2, 4, 1, 1, 7}) {
		t.Fatal("individual distribution", b)
	}
	if b.First != 5 || b.Direct != 3 || b.Linked != 3 || *b.LinkedRate != .6 || *b.DirectRate != .6 || b.Participants != 1 || *b.Participation != 1 || b.LinkedBins != [4]int{0, 1, 2, 0} || b.Different != 6 || b.Shared != 1 || *b.SharedRate != 1.0/6 {
		t.Fatal("business relationships", b)
	}
	if b.EntryRoots != 5 || *b.EntryRate != .625 || b.UsedEntries != 3 || *b.EntryCoverage != 1 || *b.MeanReach != 11.0/8 || !maps.Equal(b.RootDepths, map[int]int{0: 3, 1: 2, 2: 3}) {
		t.Fatal("workflow usage", b)
	}
}

func TestBusinessDiamondAndInterleaving(t *testing.T) {
	w := exampleBusiness()
	// Two paths from 0 reach 5. Roots 0 and 1 share both 2 and 5.
	w.Capabilities[3].Inputs = []int{5}
	w.Capabilities[3].Depth = 1
	addRoot(w, 0, 0, 0, 0)
	addRoot(w, 1, 4, 1, 0)
	addRoot(w, 1, 5, 2, 1)
	addRoot(w, 0, 1, 3, 2)
	addRoot(w, 0, 5, 5, 3)
	addRoot(w, 0, 5, 0, 3)
	b := w.businessStats()
	if w.Stats.Report.Reach[0] != 3 || b.ReachSum != 6 || b.UsedEntries != 2 || *b.EntryCoverage != 2.0/3 || b.Shared != 1 || b.Different != 3 {
		t.Fatal(b)
	}
	if b.First != 3 || b.Linked != 1 || b.Direct != 0 || b.LinkedBins != [4]int{0, 0, 0, 1} || *b.Participation != .5 || b.Elapsed.Mean != 0 || b.Between.Mean != 0 {
		t.Fatal(b)
	}
	if *b.Distinct != (sampleSummary{2, 2.5, 2, 2, 3}) || b.Volume.Mean != 3 {
		t.Fatal("inactive agent included")
	}
}

func TestBusinessEmptySamples(t *testing.T) {
	c := coverageScenario(t, "combined", 100)
	c.Demand.Rate = 0
	c.Workflow.Depth = 0
	w := market(t, c)
	b := w.Stats.Report.Business
	if b.Requesters != 0 || b.Volume != nil || b.Between != nil || b.RepeatRate != nil || b.LinkedRate != nil || b.Participation != nil || b.SharedRate != nil || b.EntryRate != nil || b.EntryCoverage != nil || b.MeanReach != nil {
		t.Fatal(b)
	}
	w = exampleBusiness()
	addRoot(w, 0, 5, 1, 0)
	b = w.businessStats()
	if b.First != 0 || b.LinkedRate != nil || b.Elapsed != nil || *b.Participation != 0 || *b.EntryCoverage != 0 || *b.RepeatRate != 0 {
		t.Fatal("empty vs zero", b)
	}
}
