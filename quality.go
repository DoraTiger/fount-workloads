package main

import (
	"cmp"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
)

type plannedChange struct {
	At       int64   `json:"at_seconds" yaml:"at_seconds"`
	Agent    int     `json:"agent" yaml:"agent"`
	Scope    string  `json:"scope" yaml:"scope"`
	Target   int     `json:"target" yaml:"target"`
	CI       int     `json:"ci_id,omitempty" yaml:"ci_id,omitempty"`
	Type     string  `json:"type" yaml:"type"`
	Duration int64   `json:"duration_seconds" yaml:"duration_seconds"`
	Shift    float64 `json:"shift" yaml:"shift"`
}

type change struct {
	At       int64   `json:"at_ns" yaml:"at_ns"`
	Agent    int     `json:"agent" yaml:"agent"`
	Scope    string  `json:"scope" yaml:"scope"`
	Target   int     `json:"target" yaml:"target"`
	CI       int     `json:"ci_id,omitempty" yaml:"ci_id,omitempty"`
	Type     string  `json:"type" yaml:"type"`
	Duration int64   `json:"duration_ns" yaml:"duration_ns"`
	Delta    float64 `json:"delta_logit" yaml:"delta_logit"`
}

type component struct {
	scope     int
	target    int
	ci        int
	value     float64
	busyUntil int64
}

var scopes = []string{"agent", "group", "capability", "ci"}
var shapes = []string{"step", "ramp", "temporary"}

// Agent and object identifiers are both below 2^20. Keep their bits
// separate from the stage tag and from each other.
func (c config) objectRNG(stage, agent, id int) *rand.Rand {
	return rand.New(rand.NewPCG(c.Seed, uint64(stage)<<48|uint64(agent)<<24|uint64(id)))
}

func latentScore(weights []float64, factors [3]float64) float64 {
	var score float64
	for j, v := range factors {
		score += math.Sqrt(weights[j]) * v
	}
	return score
}

func (w *workload) quality() error {
	c, q := w.Config, w.Config.Quality
	plans := make(map[int][]plannedChange)
	for j, e := range q.Schedule {
		scope := slices.Index(scopes, e.Scope)
		if e.Agent < 0 || e.Agent >= c.Agents || len(w.Agents[e.Agent].Services) == 0 || scope < 0 || c.componentWeight(scope) == 0 || e.CI < 0 || (scope == 3) != (e.CI > 0) || q.Dispersion == 0 || e.At < 0 || e.At >= c.Duration || !slices.Contains(shapes, e.Type) || !validShift(e.Shift) || e.Type != "step" && (e.Duration <= 0 || e.Duration > math.MaxInt64/second) {
			return fmt.Errorf("quality.schedule[%d]: invalid time, mode, shift, provider or disabled scope", j)
		}
		plans[e.Agent] = append(plans[e.Agent], e)
	}
	eligible := make([]int, 0, w.Size.Providers)
	for i, a := range w.Agents {
		if len(a.Services) > 0 {
			eligible = append(eligible, i)
		}
	}
	r := c.rng(dynamicStream, 0)
	r.Shuffle(len(eligible), func(i, j int) { eligible[i], eligible[j] = eligible[j], eligible[i] })
	for j, i := range eligible {
		var parts [3][]*component
		groups := make(map[int]*component)
		draw := func(scope, id int) *component {
			stage := [3]int{qualityStream, qualityGroupStream, qualityCapStream}[scope]
			z := c.objectRNG(stage, i, id).NormFloat64()
			v := &component{scope: scope, target: id, value: z}
			parts[scope] = append(parts[scope], v)
			return v
		}
		base := draw(0, i)
		services := w.Agents[i].Services
		for _, s := range services {
			g := w.Capabilities[s.Capability].Group
			if groups[g] == nil {
				groups[g] = draw(1, g)
			}
			z := [3]float64{base.value, groups[g].value, draw(2, s.Capability).value}
			w.Analysis.Agents[i].Factors = append(w.Analysis.Agents[i].Factors, z)
		}
		for _, xs := range parts {
			slices.SortFunc(xs, func(a, b *component) int { return cmp.Compare(a.target, b.target) })
		}
		if len(q.Schedule) > 0 {
			changes := plans[i]
			if len(changes) == 0 {
				continue
			}
			slices.SortStableFunc(changes, func(a, b plannedChange) int { return cmp.Compare(a.At, b.At) })
			w.Stats.Report.DynamicProviders++
			targets := map[[2]int]*component{}
			for _, p := range changes {
				scope := slices.Index(scopes, p.Scope)
				var part *component
				if scope == 3 {
					key := [2]int{p.Target, p.CI}
					if targets[key] == nil {
						targets[key] = &component{scope: scope, target: p.Target, ci: p.CI}
					}
					part = targets[key]
				} else {
					for _, v := range parts[scope] {
						if v.target == p.Target {
							part = v
							break
						}
					}
				}
				if part == nil || !w.applyChange(i, part, p.At*second, p.Type, p.Duration, p.Shift) {
					return fmt.Errorf("quality.schedule: missing or overlapping %s %d for agent %d at %ds", p.Scope, p.Target, i, p.At)
				}
			}
		} else if j < int(math.Round(q.Dynamic*float64(len(eligible)))) && q.Rate > 0 {
			w.Stats.Report.DynamicProviders++
			w.changes(i, parts)
		}
	}
	slices.SortStableFunc(w.Changes, func(a, b change) int {
		return cmp.Or(cmp.Compare(a.At, b.At), cmp.Compare(a.Agent, b.Agent), cmp.Compare(a.Scope, b.Scope), cmp.Compare(a.Target, b.Target), cmp.Compare(a.CI, b.CI))
	})
	return nil
}

func (w *workload) applyChange(i int, part *component, at int64, kind string, duration int64, shift float64) bool {
	w.Stats.Report.Proposals++
	if at < part.busyUntil {
		w.Stats.Report.Skipped++
		return false
	}
	q := w.Config.Quality
	delta := q.Dispersion * math.Sqrt(w.Config.componentWeight(part.scope)) * shift
	if delta == 0 {
		w.Stats.Report.NoEffect++
		return true
	}
	e := change{Agent: i, At: at, Scope: scopes[part.scope], Target: part.target, CI: part.ci, Type: kind, Delta: delta}
	if kind != "step" {
		e.Duration = duration * second
		part.busyUntil = at + min(math.MaxInt64-at, e.Duration)
	}
	if kind != "temporary" {
		part.value += shift
	}
	w.Changes = append(w.Changes, e)
	return true
}

func (w *workload) changes(i int, parts [3][]*component) {
	c, q := w.Config, w.Config.Quality
	clock, scope := c.rng(changeStream, i), c.rng(changeScopeStream, i)
	val, kind, duration := c.rng(changeValueStream, i), c.rng(changeTypeStream, i), c.rng(changeDurationStream, i)
	weights := slices.Clone(q.Scopes)
	for j := range q.Weights {
		if c.componentWeight(j) == 0 {
			weights[j] = 0
		}
	}
	for t := clock.ExpFloat64() / q.Rate; t < float64(c.Duration); t += clock.ExpFloat64() / q.Rate {
		j := weightedIndex(scope, weights)
		p := parts[j][scope.IntN(len(parts[j]))]
		mode := q.Type
		if len(q.Types) > 0 {
			mode = shapes[weightedIndex(kind, q.Types)]
		}
		seconds := q.Seconds
		if len(q.DurationRange) > 0 {
			seconds = int64(q.DurationRange[0] + duration.IntN(q.DurationRange[1]-q.DurationRange[0]+1))
		}
		var shift float64
		if len(q.Shifts) > 0 {
			shift = q.Shifts[val.IntN(len(q.Shifts))]
		} else {
			shift = (q.Persistence-1)*p.value + math.Sqrt(1-q.Persistence*q.Persistence)*val.NormFloat64()
		}
		w.applyChange(i, p, int64(t*float64(second)), mode, seconds, shift)
	}
}
