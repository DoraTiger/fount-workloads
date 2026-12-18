package main

import (
	"cmp"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
)

type request struct {
	Origin     string `json:"origin,omitempty"`
	At         int64  `json:"at_ns"`
	Agent      int    `json:"agent"`
	Sequence   int    `json:"sequence"`
	Capability int    `json:"capability"`
}

type distribution struct {
	ids        []int
	cumulative []float64
	total      float64
}

func (d *distribution) add(id int, p float64) {
	if p <= 0 {
		return
	}
	d.total += p
	d.ids = append(d.ids, id)
	d.cumulative = append(d.cumulative, d.total)
}

func (d distribution) sample(r *rand.Rand) int {
	x := r.Float64() * d.total
	pos, _ := slices.BinarySearch(d.cumulative, x)
	return d.ids[min(pos, len(d.ids)-1)]
}

type profileSpec struct {
	Agent    int       `json:"agent" yaml:"agent"`
	At       int64     `json:"at_seconds" yaml:"at_seconds"`
	Weights  []float64 `json:"weights" yaml:"weights"`
	Strength *float64  `json:"strength" yaml:"strength"`
}

type preference struct {
	ID          int     `json:"capability" yaml:"capability"`
	Probability float64 `json:"probability" yaml:"probability"`
}

type profile struct {
	At      int64        `json:"at_ns" yaml:"at_ns"`
	Regular []preference `json:"regular" yaml:"regular"`
}

type stageInfo struct {
	Group      int  `json:"group" yaml:"group"`
	Occasional bool `json:"occasional" yaml:"occasional"`
	Version    int  `json:"profile" yaml:"profile"`
	Candidates int  `json:"initial_candidates" yaml:"initial_candidates"`
	Self       bool `json:"self_capable" yaml:"self_capable"`
}

type routine struct {
	groups  distribution
	targets map[int]distribution
}

// Sample gamma variates in log space so sparse preferences can be
// normalized even when the concentration per category is small.
func logGamma(r *rand.Rand, shape float64) float64 {
	adj := 0.0
	if shape < 1 {
		adj = math.Log1p(-r.Float64()) / shape
		shape++
	}
	d := shape - 1.0/3
	for {
		x := r.NormFloat64()
		v := 1 + x/math.Sqrt(9*d)
		if v <= 0 {
			continue
		}
		v = v * v * v
		if math.Log1p(-r.Float64()) < 0.5*x*x+d*(1-v+math.Log(v)) {
			return adj + math.Log(d*v)
		}
	}
}
func dirichlet(r *rand.Rand, weights []float64, alpha float64) []float64 {
	var total float64
	for _, x := range weights {
		total += x
	}
	samples := make([]float64, len(weights))
	for i, x := range weights {
		samples[i] = logGamma(r, max(1e-200, alpha*(x/total)))
	}
	peak := slices.Max(samples)
	total = 0
	for i, v := range samples {
		samples[i] = math.Exp(v - peak)
		total += samples[i]
	}
	for i := range samples {
		samples[i] /= total
	}
	return samples
}

func (w *workload) marketPrior(i int) distribution {
	var market distribution
	for id := range w.Capabilities {
		if !w.eligible(i, id) {
			continue
		}
		market.add(id, w.Config.Demand.popularity(id))
	}
	return market
}

func (w *workload) preference(i, epoch int, weights []float64, market distribution) []preference {
	d := w.Config.Demand
	h := &w.Communities[w.Agents[i].Community]
	if len(weights) > 0 {
		var result []preference
		for id, p := range weights {
			if p <= 0 || !w.eligible(i, id) {
				continue
			}
			result = append(result, preference{id, p})
		}
		return normalizePreferences(result)
	}
	// The market prior contributes to regular preferences only through
	// public_ratio. Occasional draws have a separate probability and RNG.
	masses := map[int]float64{}
	common, near := h.Common, h.Related
	if s := w.Analysis.Agents[i].Scope; s != nil {
		common, near = s.Core, s.Related
		// A public popularity prior must not add targets to a personal scope.
		if d.Public > 0 {
			market = distribution{}
			for _, ids := range [][]int{common, near} {
				for _, id := range ids {
					market.add(id, d.popularity(id))
				}
			}
		}
	}
	local, related := d.Local, d.Related
	if len(common) == 0 {
		local = 0
	}
	if len(near) == 0 {
		related = 0
	}
	for _, pool := range []struct {
		ids    []int
		weight float64
	}{{common, local}, {near, related}} {
		if pool.weight == 0 {
			continue
		}
		for _, id := range pool.ids {
			if !w.eligible(i, id) {
				continue
			}
			masses[id] += (1 - d.Public) * pool.weight / (local + related) / float64(len(pool.ids))
		}
	}
	if d.Public > 0 {
		prev := 0.0
		for j, id := range market.ids {
			masses[id] += d.Public * (market.cumulative[j] - prev) / market.total
			prev = market.cumulative[j]
		}
	}
	ids := make([]int, 0, len(masses))
	for id, m := range masses {
		if m > 0 {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	slices.Sort(ids)
	byGroup := map[int][]int{}
	var groups []int
	for _, id := range ids {
		g := w.Capabilities[id].Group
		if len(byGroup[g]) == 0 {
			groups = append(groups, g)
		}
		byGroup[g] = append(byGroup[g], id)
	}
	centers := make([]float64, len(groups))
	for j, g := range groups {
		for _, id := range byGroup[g] {
			centers[j] += masses[id]
		}
	}
	r := w.Config.objectRNG(profileStream, i, epoch)
	gp := dirichlet(r, centers, d.Concentration)
	var result []preference
	for j, g := range groups {
		ids := byGroup[g]
		center := make([]float64, len(ids))
		for k, id := range ids {
			center[k] = masses[id]
		}
		probs := dirichlet(r, center, d.Within)
		for k, id := range ids {
			if p := gp[j] * probs[k]; p > 0 {
				result = append(result, preference{id, p})
			}
		}
	}
	return result
}

// A weighted term can underflow even when both profiles have positive mass.
// Compact only the newly allocated slice, preserving older profile versions.
func normalizePreferences(p []preference) []preference {
	var sum float64
	for _, v := range p {
		sum += v.Probability
	}
	if !(sum > 0) || math.IsInf(sum, 1) {
		return nil
	}
	out := p[:0]
	for _, v := range p {
		v.Probability /= sum
		if v.Probability > 0 {
			out = append(out, v)
		}
	}
	return out
}

func blend(old, next []preference, strength float64) []preference {
	if strength == 1 {
		return next
	}
	if strength == 0 {
		return old
	}
	result := slices.Clone(old)
	index := map[int]int{}
	for j, p := range old {
		result[j].Probability *= 1 - strength
		index[p.ID] = j
	}
	for _, p := range next {
		if j, ok := index[p.ID]; ok {
			result[j].Probability += strength * p.Probability
		} else {
			result = append(result, preference{p.ID, strength * p.Probability})
		}
	}
	return normalizePreferences(result)
}

func (w *workload) routine(p profile) routine {
	r := routine{targets: make(map[int]distribution)}
	var groups []int
	for _, x := range p.Regular {
		g := w.Capabilities[x.ID].Group
		v := r.targets[g]
		if v.total == 0 {
			groups = append(groups, g)
		}
		v.add(x.ID, x.Probability)
		r.targets[g] = v
	}
	for _, g := range groups {
		r.groups.add(g, r.targets[g].total)
	}
	return r
}

func (w *workload) demand() error {
	c, d := w.Config, w.Config.Demand
	active := c.rng(activityStream, 0).Perm(c.Agents)[:w.Size.Requesters]
	if len(d.Rates) > 0 {
		active = nil
		for i, x := range d.Rates {
			if x > 0 {
				active = append(active, i)
			}
		}
	}
	var sum float64
	for _, i := range active {
		x := 1.0
		if len(d.Rates) > 0 {
			x = d.Rates[i]
		} else if len(d.Activity) > 0 {
			x = d.Activity[0] + (d.Activity[1]-d.Activity[0])*c.rng(activityWeightStream, i).Float64()
		}
		w.Analysis.Agents[i].Rate = x
		sum += x
	}
	if len(active) == 0 && d.Rate > 0 && d.Mode == "global" {
		return fmt.Errorf("demand: no active requester")
	}
	manual := map[int][]profileSpec{}
	for _, p := range append(slices.Clone(d.Profiles), d.Schedule...) {
		if w.Analysis.Agents[p.Agent].Rate == 0 {
			return fmt.Errorf("demand: specified inactive requester %d", p.Agent)
		}
		manual[p.Agent] = append(manual[p.Agent], p)
	}
	r := c.rng(driftActiveStream, 0)
	r.Shuffle(len(active), func(i, j int) { active[i], active[j] = active[j], active[i] })
	var shared distribution
	var cells []cell
	var pending []plannedRequests
	plansByAgent := make([]plannedRequests, len(active))
	for j, i := range active {
		a := &w.Analysis.Agents[i]
		plansByAgent[j].agent = i
		a.Rate /= sum / float64(len(active))
		a.Rate *= d.Rate
		if d.Mode == "global" {
			a.Rate /= float64(len(active))
		}
		if a.Rate == 0 {
			continue
		}
		if !(a.Rate > 0 && a.Rate <= 1e9) {
			return fmt.Errorf("demand: invalid effective rate for agent %d", i)
		}
		plansByAgent[j].times = w.arrivals(i)
	}
	if d.Professional > 0 {
		w.localRoots(plansByAgent)
	}
	for j, plan := range plansByAgent {
		i := plan.agent
		a := &w.Analysis.Agents[i]
		if a.Rate == 0 {
			continue
		}
		market := shared
		if market.total == 0 {
			market = w.marketPrior(i)
			if c.Supply.Minimum >= 2 {
				shared = market
			}
		}
		plans := manual[i]
		slices.SortFunc(plans, func(a, b profileSpec) int { return cmp.Compare(a.At, b.At) })
		drifting := len(d.Schedule) == 0 && d.Drift > 0 && j < int(math.Round(float64(len(active))*d.Dynamic))
		a.Occasional = 1 - (d.Local + d.Related)
		h := w.Communities[w.Agents[i].Community]
		if len(d.Scope) > 0 {
			automatic := len(plans) == 0 || plans[0].At > 0 || drifting
			a.Scope, market = w.personalScope(i, market, plans, automatic)
			// Small markets may run out of unused targets. Transfer unused
			// exploration mass to regular business, never outside the scope.
			if a.Occasional > 0 && market.total == 0 && a.Occasional < 1 {
				a.Occasional = 0
			}
		} else if len(h.Related) == 0 {
			a.Occasional = 1 - d.Local
		}
		if len(h.Related) == 0 && d.Related > 0 {
			w.Stats.Report.DemandFallbacks++
		}
		if len(plan.times) == 0 && len(a.Stages) > 0 {
			// This requester only starts local work. No Any profile is needed.
			a.Occasional = 0
			continue
		}
		if a.Occasional > 0 && market.total == 0 {
			return fmt.Errorf("demand: no external supply for %d", i)
		}
		var initial []float64
		if len(plans) > 0 && plans[0].At == 0 {
			initial = plans[0].Weights
			plans = plans[1:]
		}
		if a.Occasional == 1 && (len(initial) > 0 || len(plans) > 0) {
			return fmt.Errorf("demand: explicit profile for agent %d has no regular demand", i)
		}
		if a.Occasional < 1 {
			prior := w.preference(i, 0, initial, market)
			if len(prior) == 0 {
				return fmt.Errorf("demand: no regular external supply for %d", i)
			}
			a.Profiles = []profile{{0, prior}}
			advance := func(at int64, weights []float64, strength float64) error {
				next := w.preference(i, len(a.Profiles), weights, market)
				if len(next) == 0 {
					return fmt.Errorf("demand: no eligible target at %d for %d", at, i)
				}
				prior = blend(prior, next, strength)
				if len(prior) == 0 {
					return fmt.Errorf("demand: empty blended profile at %d for %d", at, i)
				}
				a.Profiles = append(a.Profiles, profile{at, prior})
				return nil
			}
			if len(d.Schedule) > 0 {
				for _, p := range plans {
					strength := d.Strength
					if p.Strength != nil {
						strength = *p.Strength
					}
					if err := advance(p.At*second, p.Weights, strength); err != nil {
						return err
					}
				}
			} else if drifting {
				clock := c.rng(driftStream, i)
				for t := clock.ExpFloat64() / d.Drift; t < float64(c.Duration); t += clock.ExpFloat64() / d.Drift {
					if err := advance(int64(t*float64(second)), nil, d.Strength); err != nil {
						return err
					}
				}
			}
		}
		plan.market = market
		if len(c.Coverage.Target) == 0 {
			w.requests(plan)
		} else if len(plan.times) > 0 {
			pending = append(pending, plan)
			cells = append(cells, w.coverageCells(&plan, nil)...)
		}
	}
	if len(c.Coverage.Target) > 0 {
		if d.Professional > 0 && len(pending) == 0 {
			return fmt.Errorf("coverage.target requires at least one Any request")
		}
		fit, err := fitCoverage(cells, c.Coverage.Target)
		if err != nil {
			return err
		}
		w.Stats.Report.Fit = fit
		for _, plan := range pending {
			w.coverageCells(&plan, &fit.Multipliers)
			w.requests(plan)
		}
	}
	slices.SortFunc(w.Requests, func(a, b request) int {
		return cmp.Or(cmp.Compare(a.At, b.At), cmp.Compare(a.Agent, b.Agent), cmp.Compare(a.Sequence, b.Sequence))
	})
	return nil
}

type plannedRequests struct {
	sequence []int
	agent    int
	times    []int64
	market   distribution
}

func (w *workload) arrivals(i int) []int64 {
	c := w.Config
	rate := w.Analysis.Agents[i].Rate
	clock := c.rng(timeStream, i)
	phase := clock.Float64()
	t := phase / rate
	if c.Demand.Arrival == "poisson" {
		t = clock.ExpFloat64() / rate
	}
	var times []int64
	for t < float64(c.Duration) {
		times = append(times, int64(t*float64(second)))
		if c.Demand.Arrival == "fixed" {
			t = (phase + float64(len(times))) / rate
		} else {
			t += clock.ExpFloat64() / rate
		}
	}
	return times
}

func (w *workload) requests(plan plannedRequests) {
	i := plan.agent
	c := w.Config
	d := c.Demand
	a := &w.Analysis.Agents[i]
	stages := c.rng(stageStream, i)
	targets, occasional := c.rng(targetStream, i), c.rng(occurrenceStream, i)
	epoch, group := -1, -1
	var p routine
	for j, at := range plan.times {
		if epoch+1 < len(a.Profiles) && at >= a.Profiles[epoch+1].At {
			for epoch+1 < len(a.Profiles) && at >= a.Profiles[epoch+1].At {
				epoch++
			}
			p = w.routine(a.Profiles[epoch])
			group = -1
		}
		if epoch >= 0 && (group < 0 || stages.Float64() >= d.Persistence) {
			group = p.groups.sample(stages)
		}
		occasionalDraw := occasional.Float64() < a.Occasional
		var id int
		if occasionalDraw {
			id = plan.market.sample(occasional)
		} else {
			id = p.targets[group].sample(targets)
		}
		st := stageInfo{Group: group, Occasional: occasionalDraw, Version: epoch}
		root := request{At: at, Agent: i, Sequence: j, Capability: id, Origin: "any"}
		if d.Professional > 0 {
			root.Sequence = plan.sequence[j]
			a.Stages[root.Sequence] = st
		} else {
			a.Stages = append(a.Stages, st)
		}
		w.Requests = append(w.Requests, root)
	}
}
