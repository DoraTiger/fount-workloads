package config

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"

	"go.yaml.in/yaml/v3"
)

//go:embed defaults.yaml
var defaults []byte

func Defaults() []byte { return bytes.Clone(defaults) }

type CoveragePolicy struct {
	Target    []float64 `json:"target" yaml:"target"`
	Tolerance float64   `json:"tolerance" yaml:"tolerance"`
}

type Config struct {
	CI       CI             `json:"ci,omitzero" yaml:"ci"`
	Coverage CoveragePolicy `json:"coverage" yaml:"coverage"`
	Version  int            `json:"version" yaml:"version"`
	Seed     uint64         `json:"seed" yaml:"seed"`
	Agents   int            `json:"agents" yaml:"agents"`
	Duration int64          `json:"duration_seconds" yaml:"duration_seconds"`
	Scale    Scale          `json:"scale" yaml:"scale"`
	Workflow Workflow       `json:"workflow" yaml:"workflow"`
	Topology Topology       `json:"topology" yaml:"topology"`
	Affinity Affinity       `json:"affinity" yaml:"affinity"`
	Supply   Supply         `json:"supply" yaml:"supply"`
	Quality  Quality        `json:"quality" yaml:"quality"`
	Demand   Demand         `json:"demand" yaml:"demand"`
}

type Scale struct {
	Mode               string  `json:"mode" yaml:"mode"`
	Base               int     `json:"base_agents" yaml:"base_agents"`
	Capabilities       int     `json:"capabilities" yaml:"capabilities"`
	Groups             int     `json:"groups" yaml:"groups"`
	Communities        int     `json:"communities" yaml:"communities"`
	CapabilityExponent float64 `json:"capability_exponent" yaml:"capability_exponent"`
	GroupExponent      float64 `json:"group_exponent" yaml:"group_exponent"`
	CommunityExponent  float64 `json:"community_exponent" yaml:"community_exponent"`
}

type Workflow struct {
	Templates     []Business `json:"templates" yaml:"templates"`
	BranchWeights []float64  `json:"branch_weights" yaml:"branch_weights"`
	Depth         int        `json:"max_depth" yaml:"max_depth"`
	Inputs        int        `json:"max_inputs" yaml:"max_inputs"`
	Entry         float64    `json:"entry_ratio" yaml:"entry_ratio"`
	Global        float64    `json:"global_dependency_probability" yaml:"global_dependency_probability"`
}

type Topology struct {
	Edges  *[][]int `json:"edges" yaml:"edges"`
	Degree float64  `json:"mean_degree" yaml:"mean_degree"`
	Skew   float64  `json:"degree_skew" yaml:"degree_skew"`
	Mixing float64  `json:"mixing_ratio" yaml:"mixing_ratio"`
}

type Affinity struct {
	Primary        int  `json:"primary_groups_per_community,omitempty" yaml:"primary_groups_per_community"`
	Related        int  `json:"related_capabilities_per_community" yaml:"related_capabilities_per_community"`
	RequireRelated bool `json:"require_related" yaml:"require_related"`
	Groups         int  `json:"groups_per_community" yaml:"groups_per_community"`
	Common         int  `json:"capabilities_per_community" yaml:"capabilities_per_community"`
}

type Supply struct {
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

type Quality struct {
	Shifts        []float64       `json:"shifts" yaml:"shifts"`
	Schedule      []PlannedChange `json:"schedule" yaml:"schedule"`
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

type Demand struct {
	Professional  float64       `json:"professional_ratio,omitempty" yaml:"professional_ratio"`
	Scope         []int         `json:"personal_scope,omitempty" yaml:"personal_scope"`
	Activity      []float64     `json:"activity_range" yaml:"activity_range"`
	Rates         []float64     `json:"activity_weights" yaml:"activity_weights"`
	Within        float64       `json:"within_concentration" yaml:"within_concentration"`
	Public        float64       `json:"public_ratio" yaml:"public_ratio"`
	Popularity    []float64     `json:"popularity" yaml:"popularity"`
	Dynamic       float64       `json:"dynamic_ratio" yaml:"dynamic_ratio"`
	Strength      float64       `json:"drift_strength" yaml:"drift_strength"`
	Profiles      []ProfileSpec `json:"profiles" yaml:"profiles"`
	Schedule      []ProfileSpec `json:"schedule" yaml:"schedule"`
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

type Dimensions struct {
	Capabilities int `json:"capabilities" yaml:"capabilities"`
	Groups       int `json:"groups" yaml:"groups"`
	Communities  int `json:"communities" yaml:"communities"`
	Providers    int `json:"providers" yaml:"providers"`
	Requesters   int `json:"requesters" yaml:"requesters"`
}

type CI struct {
	Counts      []float64 `json:"count_weights" yaml:"count_weights"`
	Publishers  float64   `json:"publisher_ratio" yaml:"publisher_ratio"`
	Rate        float64   `json:"publications_per_second" yaml:"publications_per_second"`
	Overlap     int64     `json:"overlap_seconds" yaml:"overlap_seconds"`
	Share       float64   `json:"residual_share" yaml:"residual_share"`
	Persistence float64   `json:"persistence" yaml:"persistence"`
	Schedule    []CIPlan  `json:"schedule" yaml:"schedule"`
}

type CIPlan struct {
	At         int64  `json:"at_seconds" yaml:"at_seconds"`
	Agent      int    `json:"agent" yaml:"agent"`
	Capability int    `json:"capability" yaml:"capability"`
	Action     string `json:"action" yaml:"action"`
	ID         int    `json:"ci_id" yaml:"ci_id"`
	Source     int    `json:"source_ci,omitempty" yaml:"source_ci,omitempty"`
}

type PlannedChange struct {
	At       int64   `json:"at_seconds" yaml:"at_seconds"`
	Agent    int     `json:"agent" yaml:"agent"`
	Scope    string  `json:"scope" yaml:"scope"`
	Target   int     `json:"target" yaml:"target"`
	CI       int     `json:"ci_id,omitempty" yaml:"ci_id,omitempty"`
	Type     string  `json:"type" yaml:"type"`
	Duration int64   `json:"duration_seconds" yaml:"duration_seconds"`
	Shift    float64 `json:"shift" yaml:"shift"`
}

type ProfileSpec struct {
	Agent    int       `json:"agent" yaml:"agent"`
	At       int64     `json:"at_seconds" yaml:"at_seconds"`
	Weights  []float64 `json:"weights" yaml:"weights"`
	Strength *float64  `json:"strength" yaml:"strength"`
}

type Requirement struct {
	Output string `json:"output" yaml:"output"`
	Depth  int    `json:"depth" yaml:"depth"`
	Source *int   `json:"source_group" yaml:"source_group"`
}
type Business struct {
	Group  int           `json:"group" yaml:"group"`
	Output string        `json:"output" yaml:"output"`
	Top    bool          `json:"top" yaml:"top"`
	Entry  bool          `json:"entry" yaml:"entry"`
	Inputs []Requirement `json:"inputs" yaml:"inputs"`
}

func Read(data []byte) (Config, error) {
	var c Config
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
