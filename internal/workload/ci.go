package workload

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"

	"github.com/DoraTiger/fount-workloads/internal/config"
)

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

func ciScore(c config.Config, factors [3]float64, residual float64) float64 {
	return math.Sqrt(c.ComponentWeight(0))*factors[0] + math.Sqrt(c.ComponentWeight(1))*factors[1] +
		math.Sqrt(c.ComponentWeight(2))*factors[2] + math.Sqrt(c.ComponentWeight(3))*residual
}

func logit(q config.Quality, id int, score float64) float64 {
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
func (w *Workload) instances(verify bool) error {
	c := w.Config
	p := c.CI
	if err := p.Validate(); err != nil {
		return err
	}
	var r ciReport
	var parallel, successor moments
	var gap float64
	var events []ciEvent
	plans := make([][]config.CIPlan, c.Agents)
	for j, x := range p.Schedule {
		if x.Agent < 0 || x.Agent >= c.Agents || x.At < 0 || x.At >= c.Duration || x.ID < 1 || x.Source < 0 || x.Action != "publish" && x.Source != 0 {
			return fmt.Errorf("ci.schedule[%d]: invalid agent, time, ci_id or source_ci", j)
		}
		x.At *= Second
		plans[x.Agent] = append(plans[x.Agent], x)
	}
	var providers []int
	for i, a := range w.Agents {
		if len(a.Services) > 0 {
			providers = append(providers, i)
		}
	}
	rng(c, ciProviderStream, 0).Shuffle(len(providers), func(i, j int) { providers[i], providers[j] = providers[j], providers[i] })
	selected := make([]bool, c.Agents)
	for _, i := range providers[:int(math.Round(p.Publishers*float64(len(providers))))] {
		selected[i] = true
	}
	for i, a := range w.Agents {
		pairs := make(map[int]*ciPair, len(a.Services))
		multi, published := false, false
		for j, s := range a.Services {
			id := s.Capability
			n := 1 + weightedIndex(objectRNG(c, ciCountStream, i, id), p.Counts)
			r.Counts[n-1]++
			r.Initial += n
			multi = multi || n > 1
			pair := &ciPair{factors: w.Analysis.Agents[i].Factors[j], active: n, states: make([]ciState, n), noise: objectRNG(c, ciResidualStream, i, id)}
			pairs[id] = pair
			initial := make([]instance, n)
			for k := range initial {
				v := pair.noise.NormFloat64()
				score := ciScore(c, pair.factors, v)
				for _, other := range pair.states[:k] {
					parallel.add(score, ciScore(c, pair.factors, other.residual))
				}
				initial[k] = instance{k + 1, logit(c.Quality, id, score)}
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
		slices.SortStableFunc(plan, func(x, y config.CIPlan) int { return cmp.Compare(x.At, y.At) })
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
func (w *Workload) activeCI(x Change) bool {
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

func (w *Workload) rollouts(a Agent, pairs map[int]*ciPair, r *ciReport, verify bool) ([]config.CIPlan, error) {
	c := w.Config
	i, p := a.ID, c.CI
	var plan []config.CIPlan
	clock, target, implementation := rng(c, ciTimeStream, i), rng(c, ciTargetStream, i), rng(c, ciVersionStream, i)
	// One slot per parallel implementation. The successor takes over
	// that slot after the overlap. Other capabilities remain independent.
	end, overlap := c.Duration*Second, p.Overlap*Second
	for t := clock.ExpFloat64() / p.Rate; t < float64(c.Duration); t += clock.ExpFloat64() / p.Rate {
		at := int64(t * float64(Second))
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
		plan = append(plan, config.CIPlan{At: at, Agent: i, Capability: id, Action: "publish", ID: pair.next, Source: old})
		pair.busyUntil = at + min(overlap, end-at)
		if pair.busyUntil < end {
			plan = append(plan, config.CIPlan{At: pair.busyUntil, Agent: i, Capability: id, Action: "retire", ID: old})
		}
	}
	return plan, nil
}

func (pair *ciPair) apply(c config.Config, x config.CIPlan, r *ciReport, successor *moments, gap *float64) (ciEvent, error) {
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
			prev, cur := ciScore(c, pair.factors, old.residual), ciScore(c, pair.factors, v)
			successor.add(prev, cur)
			*gap += math.Abs(cur-prev) * c.Quality.Dispersion
			r.Successors++
		}
		pair.states = append(pair.states, ciState{v, "active"})
		pair.active++
		z := logit(c.Quality, x.Capability, ciScore(c, pair.factors, v))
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
