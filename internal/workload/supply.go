package workload

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

func (w *Workload) assign() error {
	c := w.Config
	cfg := c.Supply
	r := rng(c, supplyStream, 0)
	providers := r.Perm(c.Agents)[:w.Size.Providers]
	if len(cfg.Sizes) > 0 {
		providers = slices.DeleteFunc(r.Perm(c.Agents), func(id int) bool { return cfg.Sizes[id] == 0 })
	}
	sizes := make([]int, len(providers))
	qr := rng(c, quotaStream, 0)
	total := 0
	for j := range sizes {
		sizes[j] = cfg.Count
		if len(cfg.Sizes) > 0 {
			sizes[j] = cfg.Sizes[providers[j]]
		}
		if len(cfg.Range) > 0 {
			sizes[j] = cfg.Range[0] + qr.IntN(cfg.Range[1]-cfg.Range[0]+1)
		}
		total += sizes[j]
	}
	quotas, err := w.quotas(total)
	if err != nil {
		return err
	}
	counts := make([]int, w.Size.Capabilities)
	market := make([]int, len(counts))
	for i := range market {
		market[i] = i
	}
	for j, i := range providers {
		a := &w.Agents[i]
		com := &w.Communities[a.Community]
		primary := com.Groups[r.IntN(len(com.Groups))]
		held := func(v int) bool { return w.has(i, v) }
		for range sizes[j] {
			x := r.Float64()
			var pool []int
			switch {
			case x < cfg.Local:
				pool = com.Common
			case x < cfg.Local+cfg.Related:
				pool = com.Related
			default:
				pool = market
			}
			id := -1
			if x < cfg.Local+cfg.Related && r.Float64() < cfg.Specialization {
				id = pickUnused(r, pool, func(v int) bool { return held(v) || w.Capabilities[v].Group != primary })
			}
			if id < 0 {
				id = pickUnused(r, pool, held)
			}
			if id < 0 {
				w.Stats.Report.SupplyFallbacks++
				id = pickUnused(r, market, held)
			}
			if id < 0 {
				return fmt.Errorf("supply: insufficient capabilities for agent %d", i)
			}
			counts[id]++
			a.Services = append(a.Services, service{Capability: id})
		}
	}
	for id := range counts {
		for counts[id] < quotas[id] {
			if !w.repair(id, providers, counts, quotas) {
				return fmt.Errorf("supply: no feasible assignment for capability %d with quota %d", id, quotas[id])
			}
			w.Stats.Report.Repairs++
		}
	}
	for _, a := range w.Agents {
		com := &w.Communities[a.Community]
		for _, s := range a.Services {
			if com.inside[s.Capability] {
				w.Stats.Local++
			} else if slices.Contains(com.Related, s.Capability) {
				w.Stats.Related++
			}
		}
	}
	w.Stats.Providers = counts
	return nil
}

// Explicit counts are exact. Popularity splits spare slots after the
// minimum has been reserved, with saturation at the number of providers.
func (w *Workload) quotas(total int) ([]int, error) {
	cfg := w.Config.Supply
	n := w.Size.Capabilities
	need := make([]int, n)
	if len(cfg.Quotas) > 0 {
		sum := 0
		for id, v := range cfg.Quotas {
			if v < cfg.Minimum || v > w.Size.Providers {
				return nil, fmt.Errorf("supply: invalid provider_counts[%d]", id)
			}
			sum += v
		}
		if sum != total {
			return nil, fmt.Errorf("supply: provider_counts sum %d, capacity %d", sum, total)
		}
		return cfg.Quotas, nil
	}
	for i := range need {
		need[i] = cfg.Minimum
	}
	left := total - n*cfg.Minimum
	if left < 0 {
		return nil, fmt.Errorf("supply: capacity %d below required %d", total, n*cfg.Minimum)
	}
	if len(cfg.Popularity) == 0 {
		return need, nil
	}
	for left > 0 {
		var sum float64
		for id, x := range cfg.Popularity {
			if need[id] < w.Size.Providers {
				sum += x
			}
		}
		if sum <= 0 {
			return nil, errors.New("supply: positive popularity weights cannot absorb remaining slots")
		}
		budget := left
		best := -1
		largest := -1.0
		for id, x := range cfg.Popularity {
			if need[id] >= w.Size.Providers || x == 0 {
				continue
			}
			share := (x / sum) * float64(budget)
			k := min(left, w.Size.Providers-need[id], int(math.Floor(share)))
			need[id] += k
			left -= k
			if need[id] < w.Size.Providers && share-float64(k) > largest {
				best = id
				largest = share - float64(k)
			}
		}
		if left > 0 && best >= 0 {
			need[best]++
			left--
		}
	}
	return need, nil
}

// Find an alternating path from a deficit to a surplus. Every move
// preserves the row count and never duplicates a service on an agent.
func (w *Workload) repair(id int, providers, counts, need []int) bool {
	type move struct{ agent, index, add int }
	path := map[int]move{id: {}}
	queue := []int{id}
	visited := make(map[int]bool)
	for len(queue) > 0 {
		add := queue[0]
		queue = queue[1:]
		for _, i := range providers {
			if visited[i] || w.has(i, add) {
				continue
			}
			visited[i] = true
			for j, s := range w.Agents[i].Services {
				drop := s.Capability
				if _, ok := path[drop]; ok {
					continue
				}
				path[drop] = move{i, j, add}
				if counts[drop] > need[drop] {
					counts[drop]--
					counts[id]++
					for drop != id {
						m := path[drop]
						w.Agents[m.agent].Services[m.index].Capability = m.add
						drop = m.add
					}
					return true
				}
				queue = append(queue, drop)
			}
		}
	}
	return false
}
