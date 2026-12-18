package main

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"math"

	"go.yaml.in/yaml/v3"
)

//go:embed defaults.yaml
var defaults []byte

type coveragePolicy struct {
	Target    []float64 `json:"target" yaml:"target"`
	Tolerance float64   `json:"tolerance" yaml:"tolerance"`
}

type config struct {
	CI       ciConfig       `json:"ci,omitzero" yaml:"ci"`
	Coverage coveragePolicy `json:"coverage" yaml:"coverage"`
	Version  int            `json:"version" yaml:"version"`
	Seed     uint64         `json:"seed" yaml:"seed"`
	Agents   int            `json:"agents" yaml:"agents"`
	Duration int64          `json:"duration_seconds" yaml:"duration_seconds"`
	Scale    scale          `json:"scale" yaml:"scale"`
	Workflow workflow       `json:"workflow" yaml:"workflow"`
	Topology topology       `json:"topology" yaml:"topology"`
	Affinity affinity       `json:"affinity" yaml:"affinity"`
	Supply   supply         `json:"supply" yaml:"supply"`
	Quality  quality        `json:"quality" yaml:"quality"`
	Demand   demand         `json:"demand" yaml:"demand"`
}

type scale struct {
	Mode               string  `json:"mode" yaml:"mode"`
	Base               int     `json:"base_agents" yaml:"base_agents"`
	Capabilities       int     `json:"capabilities" yaml:"capabilities"`
	Groups             int     `json:"groups" yaml:"groups"`
	Communities        int     `json:"communities" yaml:"communities"`
	CapabilityExponent float64 `json:"capability_exponent" yaml:"capability_exponent"`
	GroupExponent      float64 `json:"group_exponent" yaml:"group_exponent"`
	CommunityExponent  float64 `json:"community_exponent" yaml:"community_exponent"`
}

type workflow struct {
	Templates     []business `json:"templates" yaml:"templates"`
	BranchWeights []float64  `json:"branch_weights" yaml:"branch_weights"`
	Depth         int        `json:"max_depth" yaml:"max_depth"`
	Inputs        int        `json:"max_inputs" yaml:"max_inputs"`
	Entry         float64    `json:"entry_ratio" yaml:"entry_ratio"`
	Global        float64    `json:"global_dependency_probability" yaml:"global_dependency_probability"`
}

type topology struct {
	Edges  *[][]int `json:"edges" yaml:"edges"`
	Degree float64  `json:"mean_degree" yaml:"mean_degree"`
	Skew   float64  `json:"degree_skew" yaml:"degree_skew"`
	Mixing float64  `json:"mixing_ratio" yaml:"mixing_ratio"`
}

type affinity struct {
	Primary        int  `json:"primary_groups_per_community,omitempty" yaml:"primary_groups_per_community"`
	Related        int  `json:"related_capabilities_per_community" yaml:"related_capabilities_per_community"`
	RequireRelated bool `json:"require_related" yaml:"require_related"`
	Groups         int  `json:"groups_per_community" yaml:"groups_per_community"`
	Common         int  `json:"capabilities_per_community" yaml:"capabilities_per_community"`
}

type supply struct {
	Sizes          []int     `json:"agent_counts" yaml:"agent_counts"`
	Range          []int     `json:"per_provider_range" yaml:"per_provider_range"`
	Quotas         []int     `json:"provider_counts" yaml:"provider_counts"`
	Popularity     []float64 `json:"popularity" yaml:"popularity"`
	Specialization float64   `json:"specialization" yaml:"specialization"`
	Ratio          float64   `json:"provider_ratio" yaml:"provider_ratio"`
	Count          int       `json:"per_provider" yaml:"per_provider"`
	Minimum        int       `json:"minimum_providers" yaml:"minimum_providers"`
	Local          float64   `json:"local_ratio" yaml:"local_ratio"`
	Related        float64   `json:"related_ratio" yaml:"related_ratio"`
}

type quality struct {
	Shifts        []float64       `json:"shifts" yaml:"shifts"`
	Schedule      []plannedChange `json:"schedule" yaml:"schedule"`
	Types         []float64       `json:"type_weights" yaml:"type_weights"`
	DurationRange []int           `json:"duration_range_seconds" yaml:"duration_range_seconds"`
	Difficulty    []float64       `json:"capability_baselines" yaml:"capability_baselines"`
	Baseline      float64         `json:"baseline" yaml:"baseline"`
	Dispersion    float64         `json:"dispersion" yaml:"dispersion"`
	Weights       []float64       `json:"weights" yaml:"weights"`
	Dynamic       float64         `json:"dynamic_ratio" yaml:"dynamic_ratio"`
	Rate          float64         `json:"changes_per_second" yaml:"changes_per_second"`
	Scopes        []float64       `json:"scope_weights" yaml:"scope_weights"`
	Type          string          `json:"change_type" yaml:"change_type"`
	Seconds       int64           `json:"change_seconds" yaml:"change_seconds"`
	Persistence   float64         `json:"persistence" yaml:"persistence"`
}

type demand struct {
	Professional  float64       `json:"professional_ratio,omitempty" yaml:"professional_ratio"`
	Scope         []int         `json:"personal_scope,omitempty" yaml:"personal_scope"`
	Activity      []float64     `json:"activity_range" yaml:"activity_range"`
	Rates         []float64     `json:"activity_weights" yaml:"activity_weights"`
	Within        float64       `json:"within_concentration" yaml:"within_concentration"`
	Public        float64       `json:"public_ratio" yaml:"public_ratio"`
	Popularity    []float64     `json:"popularity" yaml:"popularity"`
	Dynamic       float64       `json:"dynamic_ratio" yaml:"dynamic_ratio"`
	Strength      float64       `json:"drift_strength" yaml:"drift_strength"`
	Profiles      []profileSpec `json:"profiles" yaml:"profiles"`
	Schedule      []profileSpec `json:"schedule" yaml:"schedule"`
	Ratio         float64       `json:"requester_ratio" yaml:"requester_ratio"`
	Arrival       string        `json:"arrival" yaml:"arrival"`
	Mode          string        `json:"rate_mode" yaml:"rate_mode"`
	Rate          float64       `json:"requests_per_second" yaml:"requests_per_second"`
	Local         float64       `json:"local_ratio" yaml:"local_ratio"`
	Related       float64       `json:"related_ratio" yaml:"related_ratio"`
	Concentration float64       `json:"concentration" yaml:"concentration"`
	Persistence   float64       `json:"persistence" yaml:"persistence"`
	Drift         float64       `json:"drift_per_second" yaml:"drift_per_second"`
}

type dimensions struct {
	Capabilities int `json:"capabilities" yaml:"capabilities"`
	Groups       int `json:"groups" yaml:"groups"`
	Communities  int `json:"communities" yaml:"communities"`
	Providers    int `json:"providers" yaml:"providers"`
	Requesters   int `json:"requesters" yaml:"requesters"`
}

func readConfig(data []byte) (config, error) {
	var c config
	if err := yaml.Unmarshal(defaults, &c); err != nil {
		return c, err
	}
	// Presets supply the exponents before strict decoding so individual
	// exponents in a scenario (including explicit zeros) still override them.
	var preset struct {
		Scale    struct{ Mode string }
		Topology struct {
			Degree *float64 `yaml:"mean_degree"`
			Mixing *float64 `yaml:"mixing_ratio"`
		}
	}
	if err := yaml.Unmarshal(data, &preset); err != nil {
		return c, err
	}
	if preset.Scale.Mode != "" {
		c.Scale.Mode = preset.Scale.Mode
	}
	switch c.Scale.Mode {
	case "combined":
		c.Scale.CapabilityExponent, c.Scale.GroupExponent, c.Scale.CommunityExponent = .5, .25, .5
	case "fixed":
		c.Scale.CapabilityExponent, c.Scale.GroupExponent, c.Scale.CommunityExponent = 0, 0, .5
	case "diversified":
		c.Scale.CapabilityExponent, c.Scale.GroupExponent, c.Scale.CommunityExponent = 1, .5, 1
	default:
		return c, fmt.Errorf("scale: unknown mode %q", c.Scale.Mode)
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	c.Version = 0
	if err := dec.Decode(&c); err != nil {
		return c, fmt.Errorf("configuration: %w", err)
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return c, errors.New("expected a single YAML document")
	}
	// Adapt only omitted budgets. Explicit impossible topologies still fail.
	if preset.Topology.Degree == nil {
		c.Topology.Degree = min(16, float64(c.Agents)/2)
	}
	if preset.Topology.Mixing == nil && c.Scale.Base > 0 && c.scaled(c.Scale.Communities, c.Scale.CommunityExponent) > 1 {
		c.Topology.Mixing = .2
	}
	return c, nil
}

func (c config) scaled(x int, e float64) int {
	return int(math.Round(float64(x) * math.Pow(float64(c.Agents)/float64(c.Scale.Base), e)))
}

func unit(x float64) bool { return x >= 0 && x <= 1 }

func triple(v []float64) bool {
	return len(v) == 3 && unit(v[0]) && unit(v[1]) && unit(v[2]) && math.Abs(v[0]+v[1]+v[2]-1) < 1e-9
}

func (c config) resolve() (dimensions, error) {
	var z dimensions
	s, w, t, a, p, q, d := c.Scale, c.Workflow, c.Topology, c.Affinity, c.Supply, c.Quality, c.Demand
	if c.Version != 1 || c.Agents < 2 || c.Agents > 1_000_000 || c.Duration <= 0 || c.Duration > math.MaxInt64/second {
		return z, errors.New("expected version 1, 2..1000000 agents and a positive duration_seconds representable in ns")
	}
	if s.Base < 1 || !unit(s.CapabilityExponent) || !unit(s.GroupExponent) || !unit(s.CommunityExponent) {
		return z, errors.New("scale: positive base_agents and exponents in [0,1] required")
	}
	scaled := c.scaled
	z = dimensions{
		Capabilities: scaled(s.Capabilities, s.CapabilityExponent),
		Groups:       scaled(s.Groups, s.GroupExponent),
		Communities:  scaled(s.Communities, s.CommunityExponent),
		Providers:    int(math.Round(p.Ratio * float64(c.Agents))),
		Requesters:   int(math.Round(d.Ratio * float64(c.Agents))),
	}
	if z.Capabilities < 1 || z.Capabilities > 1_000_000 || z.Groups < 1 || z.Groups > z.Capabilities || z.Communities < 1 || z.Communities > c.Agents {
		return z, fmt.Errorf("infeasible scaled dimensions %+v", z)
	}
	if len(w.Templates) == 0 && (w.Depth < 0 || w.Depth > z.Capabilities || w.Inputs < 1 || w.Inputs > z.Capabilities || !unit(w.Entry)) || !unit(w.Global) {
		return z, errors.New("invalid workflow depth, inputs, entry or dependency probability")
	}
	if t.Edges == nil && (!(t.Degree >= 0 && t.Degree <= float64(c.Agents-1)) || !unit(t.Skew) || !unit(t.Mixing) || (z.Communities == 1 && t.Mixing > 0)) {
		return z, errors.New("invalid topology: check mean_degree, degree_skew, mixing_ratio and community count")
	}
	if !unit(c.Coverage.Tolerance) {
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
	if !unit(p.Specialization) || !unit(p.Ratio) || !unit(p.Local) || !unit(p.Related) || p.Local+p.Related > 1 ||
		p.Minimum < 1 || p.Minimum > z.Providers {
		return z, errors.New("supply: check ratios, per_provider and minimum_providers against scaled market")
	}
	if c.CI.Counts != nil {
		if err := c.CI.validate(); err != nil {
			return z, err
		}
	}
	if !triple(q.Weights) || !triple(q.Scopes) || !unit(q.Dynamic) || !unit(q.Persistence) ||
		!(q.Dispersion >= 0 && q.Dispersion <= 100) || !(math.Abs(q.Baseline) <= 100) || !(q.Rate >= 0 && q.Rate <= 1e9) {
		return z, errors.New("invalid quality parameters: both weight triples must sum to 1")
	}
	if q.Type != "step" && q.Type != "ramp" && q.Type != "temporary" || q.Type != "step" && (q.Seconds <= 0 || q.Seconds > math.MaxInt64/second) {
		return z, errors.New("quality: expected step, ramp or temporary with valid duration")
	}
	if len(q.Schedule) == 0 && q.Dynamic*q.Rate > 0 && (q.Dispersion == 0 || q.Weights[0]*q.Scopes[0]+q.Weights[1]*q.Scopes[1]+c.componentWeight(2)*q.Scopes[2] == 0) {
		return z, errors.New("quality: no active component can change")
	}
	if !unit(d.Professional) || !unit(d.Ratio) || !unit(d.Persistence) || !unit(d.Local) || !unit(d.Related) || d.Local+d.Related > 1 ||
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

func validShift(x float64) bool { return x != 0 && math.Abs(x) <= 100 }

func (c config) checkOptions(z dimensions) error {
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
		if len(q.DurationRange) != 2 || q.DurationRange[0] < 1 || q.DurationRange[1] < q.DurationRange[0] || int64(q.DurationRange[1]) > math.MaxInt64/second {
			return errors.New("quality: invalid duration_range_seconds")
		}
	} else if len(q.Types) > 0 && (q.Seconds <= 0 || q.Seconds > math.MaxInt64/second) {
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
		if !validShift(x) {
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
	if !(d.Within > 0 && d.Within <= 1e6) || !unit(d.Dynamic) || !unit(d.Strength) || !unit(d.Public) {
		return errors.New("demand: invalid concentration, public or drift parameter")
	}
	seen := map[[2]int64]bool{}
	for j, e := range append(append([]profileSpec{}, d.Profiles...), d.Schedule...) {
		key := [2]int64{int64(e.Agent), e.At}
		if seen[key] || e.Agent < 0 || e.Agent >= c.Agents || !weightsOK(e.Weights, z.Capabilities) || e.At < 0 || e.At >= c.Duration || e.Strength != nil && !unit(*e.Strength) || (j < len(d.Profiles)) != (e.At == 0) {
			return fmt.Errorf("demand: invalid or duplicate profile for agent %d at %ds", e.Agent, e.At)
		}
		seen[key] = true
	}
	return nil
}
