package config

import (
	"errors"
	"fmt"
	"math"
	"time"
)

func (c Config) scaled(x int, e float64) int {
	return int(math.Round(float64(x) * math.Pow(float64(c.Agents)/float64(c.Scale.Base), e)))
}

func InUnitInterval(x float64) bool { return x >= 0 && x <= 1 }

func triple(v []float64) bool {
	return len(v) == 3 && InUnitInterval(v[0]) && InUnitInterval(v[1]) && InUnitInterval(v[2]) && math.Abs(v[0]+v[1]+v[2]-1) < 1e-9
}

func (c Config) Resolve() (Dimensions, error) {
	var z Dimensions
	s, w, t, a, p, q, d := c.Scale, c.Workflow, c.Topology, c.Affinity, c.Supply, c.Quality, c.Demand
	if c.Version != 1 || c.Agents < 2 || c.Agents > 1_000_000 || c.Duration <= 0 || c.Duration > math.MaxInt64/int64(time.Second) {
		return z, errors.New("expected version 1, 2..1000000 agents and a positive duration_seconds representable in ns")
	}
	if s.Base < 1 || !InUnitInterval(s.CapabilityExponent) || !InUnitInterval(s.GroupExponent) || !InUnitInterval(s.CommunityExponent) {
		return z, errors.New("scale: positive base_agents and exponents in [0,1] required")
	}
	scaled := c.scaled
	z = Dimensions{
		Capabilities: scaled(s.Capabilities, s.CapabilityExponent),
		Groups:       scaled(s.Groups, s.GroupExponent),
		Communities:  scaled(s.Communities, s.CommunityExponent),
		Providers:    int(math.Round(p.Ratio * float64(c.Agents))),
		Requesters:   int(math.Round(d.Ratio * float64(c.Agents))),
	}
	if z.Capabilities < 1 || z.Capabilities > 1_000_000 || z.Groups < 1 || z.Groups > z.Capabilities || z.Communities < 1 || z.Communities > c.Agents {
		return z, fmt.Errorf("infeasible scaled dimensions %+v", z)
	}
	if len(w.Templates) == 0 && (w.Depth < 0 || w.Depth > z.Capabilities || w.Inputs < 1 || w.Inputs > z.Capabilities || !InUnitInterval(w.Entry)) || !InUnitInterval(w.Global) {
		return z, errors.New("invalid workflow depth, inputs, entry or dependency probability")
	}
	if t.Edges == nil && (!(t.Degree >= 0 && t.Degree <= float64(c.Agents-1)) || !InUnitInterval(t.Skew) || !InUnitInterval(t.Mixing) || (z.Communities == 1 && t.Mixing > 0)) {
		return z, errors.New("invalid topology: check mean_degree, degree_skew, mixing_ratio and community count")
	}
	if !InUnitInterval(c.Coverage.Tolerance) {
		return z, errors.New("coverage.tolerance must be in [0,1]")
	}
	if x := c.Coverage.Target; len(x) > 0 && (!weightsOK(x, 4) || math.Abs(x[0]+x[1]+x[2]+x[3]-1) > 1e-9) {
		return z, errors.New("coverage.target requires four nonnegative shares summing to 1 for 0, 1, 2-4 and 5+ candidates")
	}
	if a.Primary < 0 {
		return z, errors.New("affinity: negative primary_groups_per_community")
	}
	if a.Related < 0 {
		return z, errors.New("affinity: negative related_capabilities_per_community")
	}
	if a.Groups < 1 || a.Common < 1 {
		return z, errors.New("affinity: positive groups and capabilities required")
	}
	if len(p.Sizes) > 0 {
		z.Providers = 0
		if len(p.Sizes) != c.Agents || len(p.Range) > 0 {
			return z, errors.New("supply: agent_counts require one count per agent and exclude per_provider_range")
		}
		for _, k := range p.Sizes {
			if k < 0 || k > z.Capabilities {
				return z, errors.New("supply: invalid agent_counts")
			}
			if k > 0 {
				z.Providers++
			}
		}
	}
	if !InUnitInterval(p.Specialization) || !InUnitInterval(p.Ratio) || !InUnitInterval(p.Local) || !InUnitInterval(p.Related) || p.Local+p.Related > 1 ||
		p.Minimum < 1 || p.Minimum > z.Providers {
		return z, errors.New("supply: check ratios, per_provider and minimum_providers against scaled market")
	}
	if c.CI.Counts != nil {
		if err := c.CI.Validate(); err != nil {
			return z, err
		}
	}
	if !triple(q.Weights) || !triple(q.Scopes) || !InUnitInterval(q.Dynamic) || !InUnitInterval(q.Persistence) ||
		!(q.Dispersion >= 0 && q.Dispersion <= 100) || !(math.Abs(q.Baseline) <= 100) || !(q.Rate >= 0 && q.Rate <= 1e9) {
		return z, errors.New("invalid quality parameters: both weight triples must sum to 1")
	}
	if q.Type != "step" && q.Type != "ramp" && q.Type != "temporary" || q.Type != "step" && (q.Seconds <= 0 || q.Seconds > math.MaxInt64/int64(time.Second)) {
		return z, errors.New("quality: expected step, ramp or temporary with valid duration")
	}
	if len(q.Schedule) == 0 && q.Dynamic*q.Rate > 0 && (q.Dispersion == 0 || q.Weights[0]*q.Scopes[0]+q.Weights[1]*q.Scopes[1]+c.ComponentWeight(2)*q.Scopes[2] == 0) {
		return z, errors.New("quality: no active component can change")
	}
	if !InUnitInterval(d.Professional) || !InUnitInterval(d.Ratio) || !InUnitInterval(d.Persistence) || !InUnitInterval(d.Local) || !InUnitInterval(d.Related) || d.Local+d.Related > 1 ||
		!(d.Concentration > 0 && d.Concentration <= 1e6) || !(d.Drift >= 0 && d.Drift <= 1e9) || !(d.Rate >= 0 && d.Rate <= 1e9) ||
		d.Arrival != "fixed" && d.Arrival != "poisson" || d.Mode != "per_agent" && d.Mode != "global" {
		return z, errors.New("invalid demand rates, ratios, concentration, arrival or rate_mode")
	}
	if len(d.Rates) > 0 {
		z.Requesters = 0
		for _, v := range d.Rates {
			if v > 0 {
				z.Requesters++
			}
		}
	}
	if z.Requesters == 0 && d.Mode == "global" && d.Rate > 0 {
		return z, errors.New("global request rate requires an active requester")
	}
	return z, c.checkOptions(z)
}

func weightsOK(v []float64, n int) bool {
	if len(v) != n {
		return false
	}
	sum := 0.0
	for _, x := range v {
		if !(x >= 0) {
			return false
		}
		sum += x
	}
	return sum > 0 && !math.IsInf(sum, 0)
}

func ValidShift(x float64) bool { return x != 0 && math.Abs(x) <= 100 }

func (c Config) checkOptions(z Dimensions) error {
	w, t, q, p, d := c.Workflow, c.Topology, c.Quality, c.Supply, c.Demand
	if len(w.Templates) > 0 {
		if len(w.Templates) != z.Capabilities || len(w.BranchWeights) > 0 {
			return errors.New("workflow.templates must match scaled capabilities and exclude branch_weights")
		}
	} else if len(w.BranchWeights) > 0 && !weightsOK(w.BranchWeights, w.Inputs) {
		return errors.New("workflow.branch_weights: one nonnegative weight per branch count required")
	}
	if t.Edges == nil {
		n, h := int64(c.Agents), int64(z.Communities)
		k, r := n/h, n%h
		inside := (h-r)*k*(k-1)/2 + r*k*(k+1)/2
		outside := n*(n-1)/2 - inside
		m := float64(n) * t.Degree / 2
		if m*(1-t.Mixing) > float64(inside)+1e-8 || m*t.Mixing > float64(outside)+1e-8 {
			return fmt.Errorf("topology: requested %.2f internal and %.2f cross edges exceed capacity (%d internal, %d cross)", m*(1-t.Mixing), m*t.Mixing, inside, outside)
		}
	}
	if len(p.Range) > 0 {
		if len(p.Range) != 2 || p.Range[0] < 1 || p.Range[1] < p.Range[0] || p.Range[1] > z.Capabilities {
			return errors.New("supply.per_provider_range requires [min,max] within capability count")
		}
	} else if len(p.Sizes) == 0 && (p.Count < 1 || p.Count > z.Capabilities || int64(z.Providers)*int64(p.Count) < int64(p.Minimum)*int64(z.Capabilities)) {
		return errors.New("supply: infeasible per_provider and minimum_providers")
	}
	if len(p.Quotas) > 0 && (len(p.Quotas) != z.Capabilities || len(p.Popularity) > 0) || len(p.Popularity) > 0 && !weightsOK(p.Popularity, z.Capabilities) {
		return errors.New("supply: specify one of provider_counts and popularity, one entry per capability")
	}
	if len(q.Types) > 0 && !triple(q.Types) {
		return errors.New("quality.type_weights must sum to 1")
	}
	if len(q.DurationRange) > 0 {
		if len(q.DurationRange) != 2 || q.DurationRange[0] < 1 || q.DurationRange[1] < q.DurationRange[0] || int64(q.DurationRange[1]) > math.MaxInt64/int64(time.Second) {
			return errors.New("quality: invalid duration_range_seconds")
		}
	} else if len(q.Types) > 0 && (q.Seconds <= 0 || q.Seconds > math.MaxInt64/int64(time.Second)) {
		return errors.New("quality: invalid change_seconds for mixed changes")
	}
	if len(q.Difficulty) > 0 && len(q.Difficulty) != z.Capabilities {
		return errors.New("quality: one baseline per capability required")
	}
	for _, x := range q.Difficulty {
		if !(math.Abs(x) <= 100) {
			return errors.New("invalid capability baseline")
		}
	}
	for _, x := range q.Shifts {
		if !ValidShift(x) {
			return errors.New("quality: invalid shift")
		}
	}
	if x := d.Scope; len(x) > 0 {
		if len(x) != 3 || x[0] < 0 || x[1] < 0 || x[2] < 0 || x[0] == 0 && d.Local > 0 || x[1] == 0 && d.Related > 0 || x[2] == 0 && d.Local+d.Related < 1 {
			return errors.New("demand.personal_scope: expected [] or [core, related, exploration] with nonnegative limits and positive capacity for each enabled source")
		}
	}
	if len(d.Activity) > 0 && (len(d.Rates) > 0 || len(d.Activity) != 2 || !(d.Activity[0] > 0 && d.Activity[1] >= d.Activity[0] && d.Activity[1] <= 1e9)) {
		return errors.New("demand: invalid activity_range or conflicting activity_weights")
	}
	if len(d.Rates) > 0 && !weightsOK(d.Rates, c.Agents) || len(d.Popularity) > 0 && !weightsOK(d.Popularity, z.Capabilities) {
		return errors.New("demand: invalid activity_weights or popularity")
	}
	if !(d.Within > 0 && d.Within <= 1e6) || !InUnitInterval(d.Dynamic) || !InUnitInterval(d.Strength) || !InUnitInterval(d.Public) {
		return errors.New("demand: invalid concentration, public or drift parameter")
	}
	seen := map[[2]int64]bool{}
	for j, e := range append(append([]ProfileSpec{}, d.Profiles...), d.Schedule...) {
		key := [2]int64{int64(e.Agent), e.At}
		if seen[key] || e.Agent < 0 || e.Agent >= c.Agents || !weightsOK(e.Weights, z.Capabilities) || e.At < 0 || e.At >= c.Duration || e.Strength != nil && !InUnitInterval(*e.Strength) || (j < len(d.Profiles)) != (e.At == 0) {
			return fmt.Errorf("demand: invalid or duplicate profile for agent %d at %ds", e.Agent, e.At)
		}
		seen[key] = true
	}
	return nil
}

func (p CI) Validate() error {
	if !triple(p.Counts) || !InUnitInterval(p.Publishers) || !InUnitInterval(p.Share) || !InUnitInterval(p.Persistence) ||
		!(p.Rate >= 0 && p.Rate <= 1e9) || p.Overlap < 0 || p.Overlap > math.MaxInt64/int64(time.Second) {
		return errors.New("ci: expected three probabilities summing to 1, ratios in [0,1], a nonnegative rate and a valid overlap")
	}
	return nil
}

// Split only the former capability variance. Agent and group effects are unchanged.
func (c Config) ComponentWeight(scope int) float64 {
	switch scope {
	case 2:
		return c.Quality.Weights[2] * (1 - c.CI.Share)
	case 3:
		return c.Quality.Weights[2] * c.CI.Share
	default:
		return c.Quality.Weights[scope]
	}
}
