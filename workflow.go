package main

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
)

type requirement struct {
	Output string `json:"output" yaml:"output"`
	Depth  int    `json:"depth" yaml:"depth"`
	Source *int   `json:"source_group" yaml:"source_group"`
}
type business struct {
	Group  int           `json:"group" yaml:"group"`
	Output string        `json:"output" yaml:"output"`
	Top    bool          `json:"top" yaml:"top"`
	Entry  bool          `json:"entry" yaml:"entry"`
	Inputs []requirement `json:"inputs" yaml:"inputs"`
}

func weightedIndex(r *rand.Rand, weights []float64) int {
	var sum float64
	for _, weight := range weights {
		sum += weight
	}
	x := r.Float64() * sum
	for j, weight := range weights {
		x -= weight
		if x < 0 {
			return j
		}
	}
	for j := len(weights) - 1; j >= 0; j-- {
		if weights[j] > 0 {
			return j
		}
	}
	return -1
}

// Plan depths and branch counts before choosing any concrete dependency.
// A layer reserves enough input slots to cover the preceding layer.
func (w *workload) plan() ([]business, error) {
	cfg := w.Config.Workflow
	if len(cfg.Templates) > 0 {
		return cfg.Templates, nil
	}
	n, g := w.Size.Capabilities, w.Size.Groups
	r := w.Config.rng(structureStream, 0)
	plan := make([]business, n)
	var middle []int
	tops := 0
	for j := range g {
		count := (n-1-j)/g + 1
		height := min(cfg.Depth, count-1)
		ids := r.Perm(count)
		layers := make([][]int, height+1)
		for depth := range layers {
			// Prefer a narrower top if two inputs per parent are possible.
			width := len(ids) / (height + 1 - depth)
			if cfg.Inputs > 1 && (len(cfg.BranchWeights) == 0 || cfg.BranchWeights[1] > 0) && len(ids)%(height+1-depth) != 0 {
				width++
			}
			for _, v := range ids[:width] {
				id := v*g + j
				layers[depth] = append(layers[depth], id)
				plan[id] = business{Group: j, Output: "result", Top: depth == height, Entry: depth == height && height > 0}
				if plan[id].Entry {
					tops++
				} else if depth > 0 {
					middle = append(middle, id)
				}
			}
			ids = ids[width:]
		}
		for d := 1; d <= height; d++ {
			parents := layers[d]
			pool := []int{}
			for depth, layer := range layers[:d] {
				for range layer {
					pool = append(pool, depth)
				}
			}
			for rank, id := range parents {
				minInputs := 1
				if rank+len(parents) < len(layers[d-1]) {
					minInputs++
				}
				maxInputs := min(len(pool), cfg.Inputs)
				if maxInputs < minInputs {
					return nil, fmt.Errorf("workflow: cannot cover layer %d", d-1)
				}
				branches := 0
				if len(cfg.BranchWeights) > 0 {
					idx := weightedIndex(r, cfg.BranchWeights[minInputs-1:maxInputs])
					if idx < 0 {
						return nil, fmt.Errorf("workflow: branch_weights do not allow %d..%d inputs for capability %d", minInputs, maxInputs, id)
					}
					branches = minInputs + idx
				} else {
					branches = minInputs + r.IntN(maxInputs-minInputs+1)
				}
				for range minInputs {
					plan[id].Inputs = append(plan[id].Inputs, requirement{Output: "result", Depth: d - 1})
				}
				if branches > minInputs {
					available := slices.Clone(pool[:len(pool)-minInputs])
					for len(plan[id].Inputs) < branches {
						k := r.IntN(len(available))
						plan[id].Inputs = append(plan[id].Inputs, requirement{Output: "result", Depth: available[k]})
						available[k] = available[len(available)-1]
						available = available[:len(available)-1]
					}
				}
			}
		}
	}
	r.Shuffle(len(middle), func(i, j int) { middle[i], middle[j] = middle[j], middle[i] })
	extra := int(math.Round(cfg.Entry*float64(n))) - tops
	for _, id := range middle[:max(0, min(extra, len(middle)))] {
		plan[id].Entry = true
	}
	return plan, nil
}

type resultKind struct {
	depth  int
	output string
}
type bucket struct {
	group int
	kind  resultKind
}
type slot struct {
	parent int
	fixed  bool
}

func (w *workload) workflow() error {
	plan, err := w.plan()
	if err != nil {
		return err
	}
	r := w.Config.rng(workflowStream, 0)
	w.Capabilities = make([]capability, len(plan))
	candidates := map[bucket][]int{}
	global := map[resultKind][]int{}
	needs := map[bucket][]slot{}
	var order []bucket
	seen := map[bucket]bool{}
	register := func(b bucket) {
		if !seen[b] {
			order = append(order, b)
			seen[b] = true
		}
	}
	for id, t := range plan {
		if t.Group < 0 || t.Group >= w.Size.Groups || t.Output == "" || t.Entry && len(t.Inputs) == 0 || t.Top && len(t.Inputs) > 0 && !t.Entry {
			return fmt.Errorf("workflow: invalid group, output or entry for capability %d", id)
		}
		c := capability{ID: id, Group: t.Group, Output: t.Output, Entry: t.Entry, Inputs: []int{}}
		for _, need := range t.Inputs {
			group := t.Group
			if need.Source != nil {
				group = *need.Source
			}
			if need.Depth < 0 || need.Depth >= len(plan) || group < 0 || group >= w.Size.Groups || need.Output == "" {
				return fmt.Errorf("workflow: invalid input of capability %d", id)
			}
			c.Depth = max(c.Depth, need.Depth+1)
			b := bucket{group, resultKind{need.Depth, need.Output}}
			register(b)
			needs[b] = append(needs[b], slot{id, need.Source != nil})
		}
		w.Capabilities[id] = c
		if !t.Top {
			b := bucket{t.Group, resultKind{c.Depth, c.Output}}
			register(b)
			candidates[b] = append(candidates[b], id)
			global[b.kind] = append(global[b.kind], id)
		}
	}
	// Assign all first uses before allowing any global sharing.
	type extra struct {
		bucket bucket
		slot   slot
	}
	var spare [2][]extra
	for _, b := range order {
		ids, slots := candidates[b], needs[b]
		if len(ids) == 0 || len(ids) > len(slots) {
			return fmt.Errorf("workflow: group %d output %q depth %d: %d candidates for %d slots", b.group, b.kind.output, b.kind.depth, len(ids), len(slots))
		}
		r.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
		r.Shuffle(len(slots), func(i, j int) { slots[i], slots[j] = slots[j], slots[i] })
		used := map[int]int{}
		for k, s := range slots {
			used[s.parent]++
			if used[s.parent] > len(ids) {
				return fmt.Errorf("workflow: too few distinct %q inputs for capability %d", b.kind.output, s.parent)
			}
			if k < len(ids) {
				c := &w.Capabilities[s.parent]
				c.Inputs = append(c.Inputs, ids[k])
			} else {
				priority := 1
				if s.fixed {
					priority = 0
				}
				spare[priority] = append(spare[priority], extra{b, s})
			}
		}
	}
	for _, slots := range spare {
		for _, item := range slots {
			s, b := item.slot, item.bucket
			pool := candidates[b]
			if !s.fixed && r.Float64() < w.Config.Workflow.Global {
				pool = global[b.kind]
			}
			c := &w.Capabilities[s.parent]
			v := pickUnused(r, pool, func(id int) bool { return slices.Contains(c.Inputs, id) })
			if v < 0 {
				return fmt.Errorf("workflow: no compatible input for %d", s.parent)
			}
			c.Inputs = append(c.Inputs, v)
		}
	}
	for i := range w.Capabilities {
		slices.Sort(w.Capabilities[i].Inputs)
	}
	return nil
}

// Uniform over all eligible items, including when only a few remain.
func pickUnused(r *rand.Rand, pool []int, excluded func(int) bool) int {
	if len(pool) == 0 {
		return -1
	}
	for range 8 {
		v := pool[r.IntN(len(pool))]
		if !excluded(v) {
			return v
		}
	}
	selected, count := -1, 0
	for _, v := range pool {
		if !excluded(v) {
			count++
			if r.IntN(count) == 0 {
				selected = v
			}
		}
	}
	return selected
}
