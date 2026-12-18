package workload

import (
	"cmp"
	"fmt"
	"math"
	"slices"
)

type analysis struct {
	Agents []agentAnalysis `json:"agents" yaml:"agents"`
}

type agentAnalysis struct {
	Scope      *personalScope `json:"personal_scope,omitempty"`
	Factors    [][3]float64   `json:"quality_factors" yaml:"quality_factors"`
	Rate       float64        `json:"rate" yaml:"rate"`
	Occasional float64        `json:"occasional_probability" yaml:"occasional_probability"`
	Profiles   []profile      `json:"profiles" yaml:"profiles"`
	Stages     []stageInfo    `json:"stages" yaml:"stages"`
	Coverage   coverage       `json:"coverage" yaml:"coverage"`
}

type coverage struct {
	Multiple   int `json:"multiple" yaml:"multiple"`
	Single     int `json:"single" yaml:"single"`
	Outside    int `json:"outside" yaml:"outside"`
	NoExternal int `json:"no_external" yaml:"no_external"`
}

func (v *coverage) record(n, external int) {
	switch {
	case external == 0:
		v.NoExternal++
	case n == 0:
		v.Outside++
	case n == 1:
		v.Single++
	default:
		v.Multiple++
	}
}

type qualitySpread struct {
	InitialGap float64 `json:"initial_logit_gap" yaml:"initial_logit_gap"`
	FinalGap   float64 `json:"final_logit_gap" yaml:"final_logit_gap"`
	Moved      int     `json:"providers_changing_rank" yaml:"providers_changing_rank"`
}
type metrics struct {
	CI               *ciReport           `json:"ci,omitempty"`
	Origins          *originReport       `json:"root_origins,omitempty"`
	Personal         *scopeReport        `json:"personal_scope,omitempty"`
	Professional     *professionalReport `json:"professional_dependencies,omitempty"`
	Business         *businessReport     `json:"business,omitempty"`
	Fit              *fitReport          `json:"calibration" yaml:"calibration"`
	BySource         map[string]coverage `json:"by_source"`
	Bins             [4]int              `json:"candidate_bins"`
	Reach            map[int]int         `json:"entry_dependencies"`
	Spread           []qualitySpread     `json:"quality_by_capability" yaml:"quality_by_capability"`
	NoEffect         int                 `json:"unchanged_proposals" yaml:"unchanged_proposals"`
	Depths           map[int]int         `json:"depths" yaml:"depths"`
	Branches         map[int]int         `json:"branches" yaml:"branches"`
	Entries          int                 `json:"entries" yaml:"entries"`
	Nested           int                 `json:"nested_entries" yaml:"nested_entries"`
	Shared           int                 `json:"shared_inputs" yaml:"shared_inputs"`
	Degree           float64             `json:"mean_degree" yaml:"mean_degree"`
	Mixing           *float64            `json:"mixing_ratio" yaml:"mixing_ratio"`
	Degrees          map[int]int         `json:"degrees" yaml:"degrees"`
	Components       int                 `json:"components" yaml:"components"`
	Isolated         int                 `json:"isolated" yaml:"isolated"`
	GroupSets        int                 `json:"distinct_group_sets" yaml:"distinct_group_sets"`
	CommonSets       int                 `json:"distinct_common_sets" yaml:"distinct_common_sets"`
	EmptyRelated     int                 `json:"empty_related" yaml:"empty_related"`
	SupplyFallbacks  int                 `json:"supply_fallbacks" yaml:"supply_fallbacks"`
	DemandFallbacks  int                 `json:"demand_fallback_requesters" yaml:"demand_fallback_requesters"`
	Repairs          int                 `json:"quota_repairs" yaml:"quota_repairs"`
	PortfolioSizes   map[int]int         `json:"portfolio_sizes" yaml:"portfolio_sizes"`
	MeanSuccess      float64             `json:"mean_initial_success" yaml:"mean_initial_success"`
	Within           *float64            `json:"within_group_correlation" yaml:"within_group_correlation"`
	Across           *float64            `json:"cross_group_correlation" yaml:"cross_group_correlation"`
	DynamicProviders int                 `json:"dynamic_providers" yaml:"dynamic_providers"`
	ChangedProviders int                 `json:"changed_providers" yaml:"changed_providers"`
	Proposals        int                 `json:"change_proposals" yaml:"change_proposals"`
	Skipped          int                 `json:"overlapping_changes" yaml:"overlapping_changes"`
	ProfileChanges   int                 `json:"profile_changes" yaml:"profile_changes"`
	Candidates       map[int]int         `json:"initial_candidates" yaml:"initial_candidates"`
	ByCommunity      []coverage          `json:"by_community" yaml:"by_community"`
	ByCategory       map[string]coverage `json:"by_target" yaml:"by_target"`
	BySelf           [2]coverage         `json:"by_self" yaml:"by_self"`
	Requested        []int               `json:"requests_per_capability" yaml:"requests_per_capability"`
	Occasional       int                 `json:"occasional_requests" yaml:"occasional_requests"`
	StagePairs       int                 `json:"stage_pairs" yaml:"stage_pairs"`
	StageRepeats     int                 `json:"same_stage_group" yaml:"same_stage_group"`
	TargetPairs      int                 `json:"target_pairs" yaml:"target_pairs"`
	TargetRepeats    int                 `json:"same_target_group" yaml:"same_target_group"`
	Continuity       *continuityReport   `json:"continuity,omitempty" yaml:"continuity,omitempty"`
}

type continuityReport struct {
	ProfessionalPairs   int      `json:"professional_stage_pairs" yaml:"professional_stage_pairs"`
	ProfessionalRepeats int      `json:"same_professional_stage_group" yaml:"same_professional_stage_group"`
	AnyRate             *float64 `json:"any_stage_rate" yaml:"any_stage_rate"`
	ProfessionalRate    *float64 `json:"professional_stage_rate" yaml:"professional_stage_rate"`
	TargetRate          *float64 `json:"target_rate" yaml:"target_rate"`
}

type moments struct{ n, sum, squares, products float64 }

func (m *moments) add(x, y float64) {
	// Count each unordered pair symmetrically.
	m.n += 2
	m.sum += x + y
	m.squares += x*x + y*y
	m.products += 2 * x * y
}
func (m moments) corr() *float64 {
	if m.n == 0 {
		return nil
	}
	variance := m.squares - m.sum*m.sum/m.n
	if variance <= 1e-12*m.n {
		return nil
	}
	r := (m.products - m.sum*m.sum/m.n) / variance
	return &r
}

func (w *Workload) summarize() {
	s := &w.Stats
	m := &s.Report
	m.Reach = map[int]int{}
	m.Spread = w.qualitySpread()
	m.Depths = map[int]int{}
	m.Branches = map[int]int{}
	parents := make([]int, len(w.Capabilities))
	for _, c := range w.Capabilities {
		m.Depths[c.Depth]++
		m.Branches[len(c.Inputs)]++
		for _, id := range c.Inputs {
			parents[id]++
		}
	}
	for id, c := range w.Capabilities {
		if parents[id] > 1 {
			m.Shared++
		}
		if c.Entry {
			m.Entries++
			if parents[id] > 0 {
				m.Nested++
			}
		}
	}
	m.Degree = 2 * float64(s.Edges) / float64(len(w.Agents))
	if s.Edges > 0 {
		x := float64(s.Cross) / float64(s.Edges)
		m.Mixing = &x
	}
	m.Degrees = map[int]int{}
	m.PortfolioSizes = map[int]int{}
	visited := make([]bool, len(w.Agents))
	var within, across moments
	var pairs int
	var levels []float64
	for i, a := range w.Agents {
		m.Degrees[len(a.Contacts)]++
		m.PortfolioSizes[len(a.Services)]++
		if !visited[i] {
			m.Components++
			visited[i] = true
			stack := []int{i}
			for len(stack) > 0 {
				v := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				for _, u := range w.Agents[v].Contacts {
					if !visited[u] {
						visited[u] = true
						stack = append(stack, u)
					}
				}
			}
		}
		levels = levels[:0]
		for j, v := range a.Services {
			var level float64
			if w.Format == CurrentFormat {
				// One representative per capability keeps the cross-capability estimates provider-weighted.
				residual := objectRNG(w.Config, ciResidualStream, i, v.Capability).NormFloat64()
				level = ciScore(w.Config, w.Analysis.Agents[i].Factors[j], residual)
				for _, x := range v.CIs {
					pairs++
					m.MeanSuccess += 1 / (1 + math.Exp(-x.Logit))
				}
			} else {
				level = *v.LegacyLogit
				if w.Format == FormatV4 {
					level = latentScore(w.Config.Quality.Weights, w.Analysis.Agents[i].Factors[j])
				}
				pairs++
				m.MeanSuccess += 1 / (1 + math.Exp(-*v.LegacyLogit))
			}
			levels = append(levels, level)
			for k, other := range a.Services[:j] {
				if w.Capabilities[other.Capability].Group == w.Capabilities[v.Capability].Group {
					within.add(level, levels[k])
				} else {
					across.add(level, levels[k])
				}
			}
		}
		m.ProfileChanges += max(0, len(w.Analysis.Agents[i].Profiles)-1)
	}
	m.MeanSuccess /= float64(pairs)
	m.Within = within.corr()
	m.Across = across.corr()
	m.Isolated = m.Degrees[0]
	groups, common := map[string]bool{}, map[string]bool{}
	for _, a := range w.Communities {
		groups[fmt.Sprint(a.Groups)] = true
		common[fmt.Sprint(a.Common)] = true
	}
	m.GroupSets = len(groups)
	m.CommonSets = len(common)
	changed := map[int]bool{}
	for _, e := range w.Changes {
		changed[e.Agent] = true
	}
	m.ChangedProviders = len(changed)
	m.Candidates = map[int]int{}
	m.ByCommunity = make([]coverage, len(w.Communities))
	m.BySource = map[string]coverage{"regular_local": {}, "regular_related": {}, "regular_other": {}, "market": {}}
	m.ByCategory = map[string]coverage{"local": {}, "related": {}, "other": {}}
	m.Requested = make([]int, len(w.Capabilities))
	prev := make([]int, len(w.Agents))
	// Zero means unseen. Store the Any sequence and professional group plus one.
	var lastAny, lastProfessional []int
	if w.Format == FormatV4 || w.Format == CurrentFormat {
		m.Continuity = &continuityReport{}
		lastAny = make([]int, len(w.Agents))
		lastProfessional = make([]int, len(w.Agents))
	}
	var overall coverage
	if w.Format == FormatV4 || w.Format == CurrentFormat || w.Config.Demand.Professional > 0 {
		m.Origins = &originReport{Target: w.professionalTarget(s.Roots)}
		for i, a := range w.Analysis.Agents {
			if len(a.Stages) > 0 && w.hasComposite(i) {
				m.Origins.Eligible += len(a.Stages)
			}
		}
	}
	if len(w.Config.Demand.Scope) > 0 {
		m.Personal = w.scopeStats()
	}
	for _, r := range w.Requests {
		i, id := r.Agent, r.Capability
		a := &w.Agents[i]
		community := &w.Communities[a.Community]
		g := w.Capabilities[id].Group
		info := &w.Analysis.Agents[i]
		stage := &info.Stages[r.Sequence]
		if stage.Occasional {
			m.Occasional++
		}
		if r.Sequence > 0 {
			m.TargetPairs++
			if prev[i] == g {
				m.TargetRepeats++
			}
		}
		if c := m.Continuity; c != nil && r.Origin == "professional" {
			if last := lastProfessional[i]; last != 0 {
				c.ProfessionalPairs++
				if last == g+1 {
					c.ProfessionalRepeats++
				}
			}
			lastProfessional[i] = g + 1
		} else {
			// In v3 only immediately adjacent records were compared.
			prior := r.Sequence - 1
			if m.Continuity != nil {
				prior = lastAny[i] - 1
				lastAny[i] = r.Sequence + 1
			}
			if prior >= 0 && stage.Group >= 0 && info.Stages[prior].Version == stage.Version {
				last := info.Stages[prior]
				m.StagePairs++
				if last.Group == stage.Group {
					m.StageRepeats++
				}
			}
		}
		prev[i] = g
		external := s.Providers[id]
		self := 0
		if w.has(i, id) {
			s.Self++
			self = 1
			external--
			stage.Self = true
		}
		count := w.initialCandidates(i, id)
		stage.Candidates = count
		m.Candidates[count]++
		m.Bins[candidateBin(count)]++
		m.Requested[id]++
		overall.record(count, external)
		if o := m.Origins; o != nil {
			if r.Origin == "professional" {
				o.Professional++
				w.countInputs(&o.Inputs, i, w.Capabilities[id].Inputs)
			} else {
				o.Any++
				o.AnyCandidates.record(count, external)
				o.AnyBins[candidateBin(count)]++
			}
		}
		if m.Personal != nil && r.Origin != "professional" {
			kind := info.Scope.kind(id)
			v := m.Personal.ByKind[kind]
			v.record(count, external)
			m.Personal.ByKind[kind] = v
		}
		info.Coverage.record(count, external)
		m.BySelf[self].record(count, external)
		m.ByCommunity[a.Community].record(count, external)
		key := []string{"local", "related", "other"}[community.category(id)]
		source := "regular_" + key
		if r.Origin == "professional" {
			source = "professional"
		} else if stage.Occasional {
			source = "market"
		}
		src := m.BySource[source]
		src.record(count, external)
		m.BySource[source] = src
		v := m.ByCategory[key]
		v.record(count, external)
		m.ByCategory[key] = v
	}
	if c := m.Continuity; c != nil {
		c.AnyRate = ratio(m.StageRepeats, m.StagePairs)
		c.ProfessionalRate = ratio(c.ProfessionalRepeats, c.ProfessionalPairs)
		c.TargetRate = ratio(m.TargetRepeats, m.TargetPairs)
	}
	bins, denom := m.Bins, s.Roots
	if o := m.Origins; o != nil {
		o.Inputs.rates()
		o.Share = ratio(o.Professional, s.Roots)
		bins, denom = o.AnyBins, o.Any
	}
	if f := m.Fit; f != nil && denom > 0 {
		for j, n := range bins {
			f.Actual[j] = float64(n) / float64(denom)
		}
		f.WithinTolerance = gap(f.Actual, w.Config.Coverage.Target) <= w.Config.Coverage.Tolerance
	}
	s.Multiple = overall.Multiple
	s.Single = overall.Single
	s.Outside = overall.Outside
	s.NoExternal = overall.NoExternal
	m.Business = w.businessStats()
	if w.Format == FormatV4 || w.Format == CurrentFormat || w.Config.Affinity.Primary > 0 {
		m.Professional = w.professionalStats()
	}
}

// Compare the unmodified initial state with the final in-window instant.
// The comparison excludes temporary changes that already ended.
func (w *Workload) qualitySpread() []qualitySpread {
	type key struct {
		agent  int
		scope  string
		target int
		ci     int
	}
	delta := map[key]float64{}
	last := w.Config.Duration*Second - 1
	for _, e := range w.Changes {
		elapsed := last - e.At
		if e.Type == "temporary" && elapsed >= e.Duration {
			continue
		}
		value := e.Delta
		if e.Type == "ramp" && elapsed < e.Duration {
			value *= float64(elapsed) / float64(e.Duration)
		}
		delta[key{e.Agent, e.Scope, e.Target, e.CI}] += value
	}
	type pairKey struct{ agent, cap int }
	events := map[pairKey][]ciEvent{}
	for _, e := range w.Lifecycle {
		k := pairKey{e.Agent, e.Capability}
		events[k] = append(events[k], e)
	}
	type score struct {
		id             int
		initial, final float64
	}
	byCap := make([][]score, len(w.Capabilities))
	for i, a := range w.Agents {
		for _, v := range a.Services {
			id := v.Capability
			shift := delta[key{i, "agent", i, 0}] + delta[key{i, "group", w.Capabilities[id].Group, 0}] + delta[key{i, "capability", id, 0}]
			var initial, final float64
			if w.Format != CurrentFormat {
				initial = *v.LegacyLogit
				final = initial
			} else {
				initial, final = ciEndpoints(v.CIs, events[pairKey{i, id}], func(ci int) float64 { return delta[key{i, "ci", id, ci}] })
			}
			byCap[id] = append(byCap[id], score{i, initial, final + shift})
		}
	}
	result := make([]qualitySpread, len(byCap))
	for id, values := range byCap {
		slices.SortStableFunc(values, func(a, b score) int { return cmp.Compare(b.initial, a.initial) })
		result[id].InitialGap = values[0].initial - values[len(values)-1].initial
		order := make([]int, len(values))
		for j, x := range values {
			order[j] = x.id
		}
		slices.SortStableFunc(values, func(a, b score) int { return cmp.Compare(b.final, a.final) })
		result[id].FinalGap = values[0].final - values[len(values)-1].final
		for j, x := range values {
			if x.id != order[j] {
				result[id].Moved++
			}
		}
	}
	return result
}

// Validate the actual artifact before publishing it or deriving node files.
func (w *Workload) Validate() error {
	n, m := len(w.Agents), len(w.Capabilities)
	if n != w.Config.Agents || n == 0 || m != w.Size.Capabilities || m == 0 || len(w.Communities) != w.Size.Communities || len(w.Stats.Providers) != m {
		return fmt.Errorf("inconsistent workload dimensions")
	}
	for id, c := range w.Capabilities {
		depth := 0
		for j, v := range c.Inputs {
			if v < 0 || v >= m || w.Capabilities[v].Depth >= c.Depth || slices.Contains(c.Inputs[:j], v) {
				return fmt.Errorf("invalid dependency of capability %d", id)
			}
			depth = max(depth, 1+w.Capabilities[v].Depth)
		}
		if c.ID != id || c.Depth != depth || c.Entry && depth == 0 || c.Group < 0 || c.Group >= w.Size.Groups {
			return fmt.Errorf("invalid capability %d", id)
		}
	}
	if CheckedFormat(w.Format) {
		for h, c := range w.Communities {
			seen := map[int]bool{}
			if err := w.checkPrimary(c); err != nil {
				return fmt.Errorf("community %d: %w", h, err)
			}
			if len(c.Common) > w.Config.Affinity.Common || len(c.Related) > w.Config.Affinity.Related || w.Config.Affinity.RequireRelated && len(c.Related) == 0 {
				return fmt.Errorf("invalid pool sizes in community %d", h)
			}
			for _, pool := range [][]int{c.Common, c.Related} {
				for _, id := range pool {
					if id < 0 || id >= m || seen[id] || !slices.Contains(c.Groups, w.Capabilities[id].Group) {
						return fmt.Errorf("invalid pool member %d in community %d", id, h)
					}
					seen[id] = true
				}
			}
		}
	}
	counts := make([]int, m)
	for i, a := range w.Agents {
		if a.ID != i || a.Community < 0 || a.Community >= len(w.Communities) {
			return fmt.Errorf("invalid agent %d", i)
		}
		for j, id := range a.Contacts {
			if id < 0 || id >= n || id == i || j > 0 && id <= a.Contacts[j-1] || !slices.Contains(w.Agents[id].Contacts, i) {
				return fmt.Errorf("invalid contact %d of agent %d", id, i)
			}
		}
		for j, s := range a.Services {
			if s.Capability < 0 || s.Capability >= m || slices.ContainsFunc(a.Services[:j], func(v service) bool { return s.Capability == v.Capability }) {
				return fmt.Errorf("invalid supply of agent %d", i)
			}
			if w.Format != CurrentFormat && (s.LegacyLogit == nil || len(s.CIs) > 0) {
				return fmt.Errorf("invalid legacy service on agent %d", i)
			}
			counts[s.Capability]++
		}
	}
	if !slices.Equal(counts, w.Stats.Providers) || slices.Min(counts) < w.Config.Supply.Minimum {
		return fmt.Errorf("inconsistent provider counts")
	}
	seq := make([]int, n)
	end := w.Config.Duration * Second
	professional, eligible := 0, 0
	for j, r := range w.Requests {
		if r.Agent < 0 || r.Agent >= n || r.At < 0 || r.At >= end || r.Sequence != seq[r.Agent] || r.Capability < 0 || r.Capability >= m || j > 0 && (r.At < w.Requests[j-1].At || r.At == w.Requests[j-1].At && r.Agent < w.Requests[j-1].Agent) {
			return fmt.Errorf("invalid request %d", j)
		}
		if w.Format == FormatV4 || w.Format == CurrentFormat || w.Config.Demand.Professional > 0 {
			switch r.Origin {
			case "professional":
				if !w.has(r.Agent, r.Capability) || len(w.Capabilities[r.Capability].Inputs) == 0 {
					return fmt.Errorf("request %d: local root must be a held composite", j)
				}
				professional++
			case "any":
			default:
				return fmt.Errorf("invalid request origin at %d", j)
			}
		} else if r.Origin != "" {
			return fmt.Errorf("unexpected request origin at %d", j)
		}
		seq[r.Agent]++
	}
	if w.Format == FormatV4 || w.Format == CurrentFormat || w.Config.Demand.Professional > 0 {
		for i, n := range seq {
			if n > 0 && w.hasComposite(i) {
				eligible += n
			}
		}
		if professional != min(eligible, w.professionalTarget(len(w.Requests))) {
			return fmt.Errorf("inconsistent professional root count")
		}
	}
	if w.Format != CurrentFormat && (len(w.Lifecycle) > 0 || w.Config.CI.Counts != nil || w.Stats.Report.CI != nil) {
		return fmt.Errorf("unexpected CI data in legacy workload")
	}
	for j, e := range w.Changes {
		if e.Scope == "ci" {
			if w.Format != CurrentFormat || e.CI <= 0 || !w.activeCI(e) {
				return fmt.Errorf("invalid CI quality target at change %d", j)
			}
		} else if e.CI != 0 {
			return fmt.Errorf("unexpected ci_id at change %d", j)
		}
		if e.Agent < 0 || e.Agent >= n || e.At < 0 || e.At >= end || j > 0 && w.Changes[j-1].At > e.At || !slices.Contains(shapes, e.Type) || !slices.Contains(scopes, e.Scope) || e.Type != "step" && e.Duration <= 0 {
			return fmt.Errorf("invalid quality change %d", j)
		}
		if !slices.ContainsFunc(w.Agents[e.Agent].Services, func(s service) bool {
			return e.Scope == "agent" && e.Agent == e.Target || (e.Scope == "capability" || e.Scope == "ci") && e.Target == s.Capability || e.Scope == "group" && e.Target == w.Capabilities[s.Capability].Group
		}) {
			return fmt.Errorf("unmatched change %d", j)
		}
	}
	s := w.Stats
	if s.Roots != len(w.Requests) || s.Changes != len(w.Changes) || s.Roots != s.Multiple+s.Single+s.Outside+s.NoExternal {
		return fmt.Errorf("inconsistent workload statistics")
	}
	return nil
}
