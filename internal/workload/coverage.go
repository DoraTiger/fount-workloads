package workload

import (
	"fmt"
	"math"
	"slices"
)

func (c community) category(id int) int {
	if c.inside[id] {
		return 0
	}
	if slices.Contains(c.Related, id) {
		return 1
	}
	return 2
}

func candidateBin(n int) int {
	switch {
	case n < 2:
		return n
	case n < 5:
		return 2
	default:
		return 3
	}
}

type shares [4]float64
type fitReport struct {
	Before          shares `json:"before" yaml:"before"`
	Expected        shares `json:"expected" yaml:"expected"`
	Actual          shares `json:"actual" yaml:"actual"`
	Multipliers     shares `json:"multipliers" yaml:"multipliers"`
	WithinTolerance bool   `json:"within_tolerance" yaml:"within_tolerance"`
}

// Within a cell only the candidate mix may change. The cell keeps its
// requester, preference period, source and expected number of requests.
type cell struct {
	mass  shares
	count float64
}

func (x shares) dot(y shares) float64 {
	return x[0]*y[0] + x[1]*y[1] + x[2]*y[2] + x[3]*y[3]
}

var ones = shares{1, 1, 1, 1}

func gap(x shares, target []float64) float64 {
	var worst float64
	for j, v := range x {
		worst = max(worst, math.Abs(v-target[j]))
	}
	return worst
}

// Iterative proportional fitting alternates between the four global
// column targets and the fixed row totals. No zeros gain support.
func fitCoverage(cells []cell, target []float64) (*fitReport, error) {
	var n float64
	for _, r := range cells {
		n += r.count
	}
	if n == 0 {
		return nil, fmt.Errorf("coverage: no planned requests")
	}
	f := &fitReport{Multipliers: ones}
	for iter := 0; iter < 500; iter++ {
		var totals shares
		for _, r := range cells {
			z := r.mass.dot(f.Multipliers)
			if !(z > 0) {
				return nil, fmt.Errorf("coverage: target %v leaves an active source with no eligible targets (mass %v)", target, r.mass)
			}
			for k, m := range r.mass {
				totals[k] += r.count * (m * f.Multipliers[k] / z)
			}
		}
		for k := range totals {
			totals[k] /= n
		}
		if iter == 0 {
			f.Before = totals
		}
		f.Expected = totals
		if gap(totals, target) <= 1e-6 {
			return f, nil
		}
		for k, v := range totals {
			if target[k] == 0 {
				f.Multipliers[k] = 0
				continue
			}
			if v == 0 {
				return nil, fmt.Errorf("coverage: no support for bin %d (target %.6g, observed %v)", k, target[k], totals)
			}
			f.Multipliers[k] *= target[k] / v
		}
		peak := slices.Max(f.Multipliers[:])
		if math.IsInf(peak, 0) {
			break
		}
		for k := range f.Multipliers {
			f.Multipliers[k] /= peak
		}
	}
	return nil, fmt.Errorf("coverage: target %v not reached, last expected shares %v", target, f.Expected)
}

// Collect cells before fitting, then apply the same four multipliers
// to the original distributions. Never mutate a shared market prior.
func (w *Workload) coverageCells(plan *plannedRequests, weights *shares) []cell {
	i := plan.agent
	a := &w.Analysis.Agents[i]
	owner := w.Agents[i]
	com := w.Communities[owner.Community]
	candidates := make([]int, len(w.Capabilities))
	for _, peer := range owner.Contacts {
		for _, s := range w.Agents[peer].Services {
			candidates[s.Capability]++
		}
	}
	bin := func(id int) int { return candidateBin(candidates[id]) }
	var cells []cell
	if a.Occasional > 0 {
		var market distribution
		var mass shares
		prev := 0.0
		for j, id := range plan.market.ids {
			p := (plan.market.cumulative[j] - prev) / plan.market.total
			prev = plan.market.cumulative[j]
			k := bin(id)
			if weights == nil {
				mass[k] += p
			} else {
				market.add(id, p*weights[k])
			}
		}
		if weights == nil {
			cells = append(cells, cell{mass, float64(len(plan.times)) * a.Occasional})
		} else {
			plan.market = market
		}
	}
	// Personal related targets can come from the unused common pool.
	// Keep their mass separate from the core, and explicit targets separate
	// by community category, so calibration preserves both classifications.
	row := func(id int) int {
		category := com.category(id)
		if a.Scope != nil {
			switch a.Scope.kind(id) {
			case "related":
				return 3 + category
			case "explicit":
				return 6 + category
			}
		}
		return category
	}
	start := 0
	for j, p := range a.Profiles {
		end := len(plan.times)
		if j+1 < len(a.Profiles) {
			end, _ = slices.BinarySearch(plan.times, a.Profiles[j+1].At)
		}
		count := float64(end-start) * (1 - a.Occasional)
		start = end
		if count == 0 {
			continue
		}
		var rows [9]shares
		for _, v := range p.Regular {
			rows[row(v.ID)][bin(v.ID)] += v.Probability
		}
		if weights == nil {
			for _, r := range rows {
				if sum := r.dot(ones); sum > 0 {
					for j := range r {
						r[j] /= sum
					}
					cells = append(cells, cell{r, count * sum})
				}
			}
			continue
		}
		var adjusted []preference
		for _, v := range p.Regular {
			r := rows[row(v.ID)]
			sum := r.dot(ones)
			for j := range r {
				r[j] /= sum
			}
			v.Probability = (v.Probability / sum * weights[bin(v.ID)] / r.dot(*weights)) * sum
			if v.Probability > 0 {
				adjusted = append(adjusted, v)
			}
		}
		a.Profiles[j].Regular = adjusted
	}
	return cells
}
