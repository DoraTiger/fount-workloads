package main

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
)

type ciConfig struct {
	Counts      []float64 `json:"count_weights" yaml:"count_weights"`
	Publishers  float64   `json:"publisher_ratio" yaml:"publisher_ratio"`
	Rate        float64   `json:"publications_per_second" yaml:"publications_per_second"`
	Overlap     int64     `json:"overlap_seconds" yaml:"overlap_seconds"`
	Share       float64   `json:"residual_share" yaml:"residual_share"`
	Persistence float64   `json:"persistence" yaml:"persistence"`
	Schedule    []ciPlan  `json:"schedule" yaml:"schedule"`
}

type ciPlan struct {
	At         int64  `json:"at_seconds" yaml:"at_seconds"`
	Agent      int    `json:"agent" yaml:"agent"`
	Capability int    `json:"capability" yaml:"capability"`
	Action     string `json:"action" yaml:"action"`
	ID         int    `json:"ci_id" yaml:"ci_id"`
	Source     int    `json:"source_ci,omitempty" yaml:"source_ci,omitempty"`
}

type instance struct {
	ID    int     `json:"ci_id"`
	Logit float64 `json:"initial_logit"`
}

type ciEvent struct {
	Kind       string   `json:"kind"`
	At         int64    `json:"at_ns"`
	Agent      int      `json:"agent"`
	Capability int      `json:"capability"`
	ID         int      `json:"ci_id"`
	Logit      *float64 `json:"initial_logit,omitempty"`
}

type ciReport struct {
	Counts         [3]int   `json:"pairs_by_count"`
	Initial        int      `json:"initial"`
	MultiProviders int      `json:"providers_with_parallel_cis"`
	Publishers     int      `json:"actual_publishers"`
	Skipped        int      `json:"skipped_busy"`
	Published      int      `json:"published"`
	Successors     int      `json:"successors"`
	Withdrawn      int      `json:"withdrawn"`
	Resumed        int      `json:"resumed"`
	Retired        int      `json:"retired"`
	Final          int      `json:"final_active"`
	Parallel       *float64 `json:"parallel_correlation"`
	Successor      *float64 `json:"successor_correlation"`
	Gap            *float64 `json:"mean_successor_logit_gap"`
}

func (p ciConfig) validate() error {
	if !triple(p.Counts) || !unit(p.Publishers) || !unit(p.Share) || !unit(p.Persistence) ||
		!(p.Rate >= 0 && p.Rate <= 1e9) || p.Overlap < 0 || p.Overlap > math.MaxInt64/second {
		return errors.New("ci: expected three probabilities summing to 1, ratios in [0,1], a nonnegative rate and a valid overlap")
	}
	return nil
}

// Split only the former capability variance. Agent and group effects are unchanged.
func (c config) componentWeight(scope int) float64 {
	switch scope {
	case 2:
		return c.Quality.Weights[2] * (1 - c.CI.Share)
	case 3:
		return c.Quality.Weights[2] * c.CI.Share
	default:
		return c.Quality.Weights[scope]
	}
}

func (c config) ciScore(factors [3]float64, residual float64) float64 {
	return math.Sqrt(c.componentWeight(0))*factors[0] + math.Sqrt(c.componentWeight(1))*factors[1] +
		math.Sqrt(c.componentWeight(2))*factors[2] + math.Sqrt(c.componentWeight(3))*residual
}

func (q quality) logit(id int, score float64) float64 {
	beta := q.Baseline
	if len(q.Difficulty) > 0 {
		beta = q.Difficulty[id]
	}
	return beta + q.Dispersion*score
}

type ciState struct {
	residual float64
	status   string
}

type ciPair struct {
	factors   [3]float64
	states    []ciState
	active    int
	slots     []int
	next      int
	busyUntil int64
	noise     *rand.Rand
}

// Only initial baselines take part in inheritance. Ongoing quality changes
// remain separate time functions, even if they started before publication.
func (w *workload) instances(verify bool) error {
	c := w.Config
	p := c.CI
	if err := p.validate(); err != nil {
		return err
	}
	var r ciReport
	var parallel, successor moments
	var gap float64
	var events []ciEvent
	plans := make([][]ciPlan, c.Agents)
	for j, x := range p.Schedule {
		if x.Agent < 0 || x.Agent >= c.Agents || x.At < 0 || x.At >= c.Duration || x.ID < 1 || x.Source < 0 || x.Action != "publish" && x.Source != 0 {
			return fmt.Errorf("ci.schedule[%d]: invalid agent, time, ci_id or source_ci", j)
		}
		x.At *= second
		plans[x.Agent] = append(plans[x.Agent], x)
	}
	var providers []int
	for i, a := range w.Agents {
		if len(a.Services) > 0 {
			providers = append(providers, i)
		}
	}
	c.rng(ciProviderStream, 0).Shuffle(len(providers), func(i, j int) { providers[i], providers[j] = providers[j], providers[i] })
	selected := make([]bool, c.Agents)
	for _, i := range providers[:int(math.Round(p.Publishers*float64(len(providers))))] {
		selected[i] = true
	}
	for i, a := range w.Agents {
		pairs := make(map[int]*ciPair, len(a.Services))
		multi, published := false, false
		for j, s := range a.Services {
			id := s.Capability
			n := 1 + weightedIndex(c.objectRNG(ciCountStream, i, id), p.Counts)
			r.Counts[n-1]++
			r.Initial += n
			multi = multi || n > 1
			pair := &ciPair{factors: w.Analysis.Agents[i].Factors[j], active: n, states: make([]ciState, n), noise: c.objectRNG(ciResidualStream, i, id)}
			pairs[id] = pair
			initial := make([]instance, n)
			for k := range initial {
				v := pair.noise.NormFloat64()
				score := c.ciScore(pair.factors, v)
				for _, other := range pair.states[:k] {
					parallel.add(score, c.ciScore(pair.factors, other.residual))
				}
				initial[k] = instance{k + 1, c.Quality.logit(id, score)}
				pair.states[k] = ciState{v, "active"}
			}
			if verify {
				if s.LegacyLogit != nil || !slices.Equal(initial, s.CIs) {
					return fmt.Errorf("agent %d capability %d: invalid initial CIs", i, id)
				}
			} else {
				a.Services[j].CIs = initial
			}
		}
		if multi {
			r.MultiProviders++
		}
		plan := plans[i]
		if len(p.Schedule) == 0 && selected[i] && p.Rate > 0 {
			var err error
			plan, err = w.rollouts(a, pairs, &r, verify)
			if err != nil {
				return err
			}
		}
		slices.SortStableFunc(plan, func(x, y ciPlan) int { return cmp.Compare(x.At, y.At) })
		for _, x := range plan {
			e, err := pairs[x.Capability].apply(c, x, &r, &successor, &gap)
			if err != nil {
				return err
			}
			published = published || x.Action == "publish"
			events = append(events, e)
		}
		if published {
			r.Publishers++
		}
		for _, pair := range pairs {
			r.Final += pair.active
		}
	}
	slices.SortStableFunc(events, func(a, b ciEvent) int { return cmp.Or(cmp.Compare(a.At, b.At), cmp.Compare(a.Agent, b.Agent)) })
	if verify {
		if !reflect.DeepEqual(events, w.Lifecycle) {
			return errors.New("CI lifecycle disagrees with frozen inputs")
		}
	} else {
		w.Lifecycle = events
	}
	// Mirroring a single pair always yields -1 for unequal values.
	if parallel.n >= 4 {
		r.Parallel = parallel.corr()
	}
	if r.Successors >= 2 {
		r.Successor = successor.corr()
	}
	if r.Successors > 0 {
		gap /= float64(r.Successors)
		r.Gap = &gap
	}
	w.Stats.Report.CI = &r
	return nil
}

// At tied times all lifecycle transitions precede a quality change.
func (w *workload) activeCI(x change) bool {
	if x.Agent < 0 || x.Agent >= len(w.Agents) {
		return false
	}
	active := false
	for _, s := range w.Agents[x.Agent].Services {
		if s.Capability == x.Target {
			active = x.CI <= len(s.CIs)
			break
		}
	}
	for _, e := range w.Lifecycle {
		if e.At > x.At {
			break
		}
		if e.Agent == x.Agent && e.Capability == x.Target && e.ID == x.CI {
			active = e.Kind == "ci_publish" || e.Kind == "ci_resume"
		}
	}
	return active
}

// Provider-level spread uses the mean logit of the currently active CIs.
// The mean is descriptive and never used to route a request.
func ciEndpoints(initial []instance, events []ciEvent, shift func(int) float64) (float64, float64) {
	var start, end float64
	var count int
	for _, ci := range initial {
		start += ci.Logit
	}
	if len(events) == 0 {
		for _, ci := range initial {
			end += ci.Logit + shift(ci.ID)
		}
		count = len(initial)
	} else {
		type state struct {
			base   float64
			active bool
		}
		states := make([]state, len(initial))
		for j, ci := range initial {
			states[j] = state{ci.Logit, true}
		}
		for _, e := range events {
			if e.Kind == "ci_publish" {
				states = append(states, state{*e.Logit, true})
			} else {
				states[e.ID-1].active = e.Kind == "ci_resume"
			}
		}
		for j, x := range states {
			if x.active {
				end += x.base + shift(j+1)
				count++
			}
		}
	}
	return start / float64(len(initial)), end / float64(count)
}

func (w *workload) rollouts(a agent, pairs map[int]*ciPair, r *ciReport, verify bool) ([]ciPlan, error) {
	c := w.Config
	i, p := a.ID, c.CI
	var plan []ciPlan
	clock, target, implementation := c.rng(ciTimeStream, i), c.rng(ciTargetStream, i), c.rng(ciVersionStream, i)
	// One slot per parallel implementation. The successor takes over
	// that slot after the overlap. Other capabilities remain independent.
	end, overlap := c.Duration*second, p.Overlap*second
	for t := clock.ExpFloat64() / p.Rate; t < float64(c.Duration); t += clock.ExpFloat64() / p.Rate {
		at := int64(t * float64(second))
		if at < 0 || at >= end {
			break
		}
		id := a.Services[target.IntN(len(a.Services))].Capability
		pair := pairs[id]
		k := implementation.IntN(pair.active)
		if at < pair.busyUntil {
			r.Skipped++
			continue
		}
		if verify && r.Published+len(plan) >= len(w.Lifecycle) {
			return nil, errors.New("missing CI events")
		}
		if pair.slots == nil {
			pair.slots = make([]int, pair.active)
			for j := range pair.slots {
				pair.slots[j] = j + 1
			}
			pair.next = pair.active
		}
		old := pair.slots[k]
		pair.next++
		pair.slots[k] = pair.next
		plan = append(plan, ciPlan{at, i, id, "publish", pair.next, old})
		pair.busyUntil = at + min(overlap, end-at)
		if pair.busyUntil < end {
			plan = append(plan, ciPlan{pair.busyUntil, i, id, "retire", old, 0})
		}
	}
	return plan, nil
}

func (pair *ciPair) apply(c config, x ciPlan, r *ciReport, successor *moments, gap *float64) (ciEvent, error) {
	invalid := func() error {
		return fmt.Errorf("ci: invalid %s for agent %d capability %d CI %d at %dns", x.Action, x.Agent, x.Capability, x.ID, x.At)
	}
	if pair == nil {
		return ciEvent{}, invalid()
	}
	e := ciEvent{Kind: "ci_" + x.Action, At: x.At, Agent: x.Agent, Capability: x.Capability, ID: x.ID}
	if x.Action == "publish" {
		if x.ID != len(pair.states)+1 || x.Source > len(pair.states) {
			return ciEvent{}, invalid()
		}
		v := pair.noise.NormFloat64()
		if x.Source > 0 {
			old := pair.states[x.Source-1]
			if old.status != "active" {
				return ciEvent{}, invalid()
			}
			rho := c.CI.Persistence
			v = rho*old.residual + math.Sqrt(1-rho*rho)*v
			prev, cur := c.ciScore(pair.factors, old.residual), c.ciScore(pair.factors, v)
			successor.add(prev, cur)
			*gap += math.Abs(cur-prev) * c.Quality.Dispersion
			r.Successors++
		}
		pair.states = append(pair.states, ciState{v, "active"})
		pair.active++
		z := c.Quality.logit(x.Capability, c.ciScore(pair.factors, v))
		e.Logit = &z
		r.Published++
	} else {
		if x.ID > len(pair.states) {
			return ciEvent{}, invalid()
		}
		st := &pair.states[x.ID-1]
		switch x.Action {
		case "withdraw":
			if st.status != "active" {
				return ciEvent{}, invalid()
			}
			st.status = "withdrawn"
			pair.active--
			r.Withdrawn++
		case "resume":
			if st.status != "withdrawn" {
				return ciEvent{}, invalid()
			}
			st.status = "active"
			pair.active++
			r.Resumed++
		case "retire":
			if st.status == "retired" {
				return ciEvent{}, invalid()
			}
			if st.status == "active" {
				pair.active--
			}
			st.status = "retired"
			r.Retired++
		default:
			return ciEvent{}, invalid()
		}
		if pair.active == 0 {
			return ciEvent{}, fmt.Errorf("%w: cannot remove last active CI", invalid())
		}
	}
	return e, nil
}
