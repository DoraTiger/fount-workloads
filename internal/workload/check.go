package workload

import (
	"fmt"
	"math"
	"reflect"
	"slices"

	"github.com/DoraTiger/fount-workloads/internal/config"
)

// The analysis is derived from the frozen records, never from another
// market generation. Verify the v5 CI substreams against the stored factors.
func (w Workload) CheckedStats() (Statistics, error) {
	old := w.Stats
	if !CheckedFormat(w.Format) {
		return old, nil
	}
	z, err := w.Config.Resolve()
	if err != nil {
		return old, err
	}
	if z != w.Size || len(w.Analysis.Agents) != len(w.Agents) {
		return old, fmt.Errorf("invalid market or analysis dimensions")
	}
	if err := w.checkGraph(); err != nil {
		return old, err
	}
	if err := w.checkChanges(); err != nil {
		return old, err
	}

	w.Stats = Statistics{Roots: len(w.Requests), Changes: len(w.Changes), Providers: old.Providers}
	m := &w.Stats.Report
	r := old.Report
	m.Repairs, m.SupplyFallbacks, m.DemandFallbacks = r.Repairs, r.SupplyFallbacks, r.DemandFallbacks
	m.DynamicProviders, m.Proposals, m.Skipped, m.NoEffect = r.DynamicProviders, r.Proposals, r.Skipped, r.NoEffect
	if m.Proposals != m.Skipped+m.NoEffect+len(w.Changes) || m.Skipped < 0 || m.NoEffect < 0 || m.DynamicProviders > z.Providers || m.DynamicProviders < 0 || m.Repairs < 0 || m.SupplyFallbacks < 0 || m.DemandFallbacks < 0 {
		return old, fmt.Errorf("inconsistent generation counters")
	}
	if (r.Fit != nil) != (len(w.Config.Coverage.Target) != 0) {
		return old, fmt.Errorf("missing or unexpected calibration")
	}
	if r.Fit != nil {
		fit := *r.Fit
		if len(w.Requests) == 0 || gap(fit.Expected, w.Config.Coverage.Target) > 1e-6 || math.Abs(fit.Before.dot(ones)-1) > 1e-6 {
			return old, fmt.Errorf("invalid calibration estimates")
		}
		m.Fit = &fit
	}
	w.Communities = slices.Clone(w.Communities)
	for h := range w.Communities {
		c := &w.Communities[h]
		c.inside = map[int]bool{}
		groups := map[int]bool{}
		for _, g := range c.Groups {
			if g < 0 || g >= z.Groups || groups[g] {
				return old, fmt.Errorf("community %d: invalid group %d", h, g)
			}
			groups[g] = true
		}
		for _, id := range c.Common {
			c.inside[id] = true
		}
		if len(c.Related) == 0 {
			m.EmptyRelated++
		}
	}

	original := w.Analysis.Agents
	w.Analysis.Agents = slices.Clone(original)
	p := w.Config.Supply
	providers, total := 0, 0
	for i, a := range w.Agents {
		for _, v := range a.Contacts {
			if v > i {
				w.Stats.Edges++
				if a.Community != w.Agents[v].Community {
					w.Stats.Cross++
				}
			}
		}
		k := len(a.Services)
		if k > 0 {
			providers++
		}
		total += k
		if len(p.Sizes) > 0 && k != p.Sizes[i] || k > 0 && len(p.Range) > 0 && (k < p.Range[0] || k > p.Range[1]) || k > 0 && len(p.Range) == 0 && len(p.Sizes) == 0 && k != p.Count {
			return old, fmt.Errorf("agent %d: supply capacity mismatch", i)
		}
		info := &w.Analysis.Agents[i]
		if len(info.Factors) != k || info.Rate < 0 || !config.InUnitInterval(info.Occasional) {
			return old, fmt.Errorf("agent %d: invalid factors or demand", i)
		}
		if err := w.checkScope(i, *info); err != nil {
			return old, err
		}
		info.Coverage = coverage{}
		info.Stages = slices.Clone(info.Stages)
		for j, s := range a.Services {
			switch w.Communities[a.Community].category(s.Capability) {
			case 0:
				w.Stats.Local++
			case 1:
				w.Stats.Related++
			}
			if w.Format == CurrentFormat {
				continue
			}
			q := w.Config.Quality
			score := latentScore(q.Weights, info.Factors[j])
			if s.LegacyLogit == nil || math.Abs(*s.LegacyLogit-logit(q, s.Capability, score)) > 1e-10 {
				return old, fmt.Errorf("agent %d: inconsistent initial quality for %d", i, s.Capability)
			}
		}
		for j, prof := range info.Profiles {
			if j == 0 && prof.At != 0 || j > 0 && prof.At < info.Profiles[j-1].At || prof.At >= w.Config.Duration*Second {
				return old, fmt.Errorf("agent %d: invalid profile time", i)
			}
			sum := 0.0
			for _, v := range prof.Regular {
				if v.ID < 0 || v.ID >= z.Capabilities || v.Probability <= 0 {
					return old, fmt.Errorf("agent %d: invalid profile", i)
				}
				if info.Scope != nil {
					if kind := info.Scope.kind(v.ID); kind == "" || kind == "exploration" {
						return old, fmt.Errorf("agent %d: profile target %d outside regular scope", i, v.ID)
					}
				}
				sum += v.Probability
			}
			if math.Abs(sum-1) > 1e-8 {
				return old, fmt.Errorf("agent %d: invalid preference mass", i)
			}
		}
	}
	if edges := w.Config.Topology.Edges; edges != nil {
		if len(*edges) != w.Stats.Edges {
			return old, fmt.Errorf("explicit edge count mismatch")
		}
		seen := map[[2]int]bool{}
		for j, e := range *edges {
			if len(e) != 2 || e[0] < 0 || e[0] >= len(w.Agents) || !slices.Contains(w.Agents[e[0]].Contacts, e[1]) {
				return old, fmt.Errorf("topology.edges[%d] missing", j)
			}
			key := [2]int{min(e[0], e[1]), max(e[0], e[1])}
			if seen[key] {
				return old, fmt.Errorf("topology.edges[%d] duplicated", j)
			}
			seen[key] = true
		}
	}
	quotas, err := w.quotas(total)
	if err != nil {
		return old, err
	}
	if providers != z.Providers || (len(p.Quotas) > 0 || len(p.Popularity) > 0) && !slices.Equal(quotas, old.Providers) {
		return old, fmt.Errorf("inconsistent supply quotas")
	}
	for _, x := range w.Requests {
		info := &w.Analysis.Agents[x.Agent]
		if x.Sequence >= len(info.Stages) || info.Rate <= 0 || x.Origin != "professional" && old.Providers[x.Capability] == 1 && w.has(x.Agent, x.Capability) {
			return old, fmt.Errorf("invalid target or stage for request %d/%d", x.Agent, x.Sequence)
		}
		st := &info.Stages[x.Sequence]
		if x.Origin == "professional" {
			if st.Version != -1 || st.Group != -1 || st.Occasional || !w.has(x.Agent, x.Capability) || len(w.Capabilities[x.Capability].Inputs) == 0 {
				return old, fmt.Errorf("agent %d: invalid professional root", x.Agent)
			}
			st.Self = false
			continue
		}
		v := st.Version
		if st.Group < -1 || st.Group >= z.Groups || (st.Group == -1) != (v == -1) || st.Occasional && info.Occasional == 0 || !st.Occasional && info.Occasional == 1 {
			return old, fmt.Errorf("invalid demand source on request %d/%d", x.Agent, x.Sequence)
		}
		if v < -1 || v >= len(info.Profiles) || v >= 0 && info.Profiles[v].At > x.At || v+1 < len(info.Profiles) && info.Profiles[v+1].At <= x.At || !st.Occasional && (v < 0 || st.Group != w.Capabilities[x.Capability].Group) {
			return old, fmt.Errorf("invalid profile on request %d/%d", x.Agent, x.Sequence)
		}
		if info.Scope != nil {
			if st.Occasional {
				if !slices.Contains(info.Scope.Exploration, x.Capability) {
					return old, fmt.Errorf("agent %d: invalid exploration target", x.Agent)
				}
			} else if !slices.ContainsFunc(info.Profiles[v].Regular, func(p preference) bool { return p.ID == x.Capability }) {
				return old, fmt.Errorf("agent %d: target not in active profile", x.Agent)
			}
		}
		st.Self = false
	}
	if w.Format == CurrentFormat {
		if err := w.instances(true); err != nil {
			return old, err
		}
	}
	w.summarize()
	if o := m.Origins; o != nil && (o.Professional != min(o.Target, o.Eligible) || o.Any == 0 && m.Fit != nil) {
		return old, fmt.Errorf("invalid origin counts or calibration")
	}
	if w.Format == FormatV3 && w.Config.Affinity.Primary == 0 {
		w.Stats.Report.Professional = w.professionalStats()
	}
	for i, x := range w.Analysis.Agents {
		src := original[i]
		if x.Coverage != src.Coverage || !slices.Equal(x.Stages, src.Stages) || len(x.Stages) != x.Coverage.Multiple+x.Coverage.Single+x.Coverage.Outside+x.Coverage.NoExternal {
			return old, fmt.Errorf("agent %d: inconsistent coverage or stages", i)
		}
	}
	// Early v3 documents did not store business statistics.
	if w.Format == FormatV3 && old.Report.Business == nil {
		old.Report.Business = m.Business
	}
	if w.Format == FormatV3 && w.Config.Affinity.Primary == 0 && old.Report.Professional == nil {
		old.Report.Professional = m.Professional
	}
	if !reflect.DeepEqual(old, w.Stats) {
		return old, fmt.Errorf("stored statistics disagree with frozen inputs")
	}
	return w.Stats, nil
}

func (w Workload) checkChanges() error {
	type key struct {
		agent  int
		scope  string
		target int
		ci     int
	}
	until := map[key]int64{}
	for j, x := range w.Changes {
		k := key{x.Agent, x.Scope, x.Target, x.CI}
		if w.Config.Quality.Dispersion == 0 || w.Config.ComponentWeight(slices.Index(scopes, x.Scope)) == 0 || x.At < until[k] || x.Type == "step" && x.Duration != 0 || x.Delta == 0 {
			return fmt.Errorf("invalid or overlapping quality change %d", j)
		}
		until[k] = x.At + min(math.MaxInt64-x.At, x.Duration)
	}
	return nil
}

func (w Workload) checkGraph() error {
	templates := w.Config.Workflow.Templates
	for id, c := range w.Capabilities {
		if c.Output == "" {
			return fmt.Errorf("capability %d: missing output", id)
		}
		if len(templates) == 0 {
			if c.Depth > w.Config.Workflow.Depth || len(c.Inputs) > w.Config.Workflow.Inputs {
				return fmt.Errorf("capability %d exceeds workflow bounds", id)
			}
			continue
		}
		t := templates[id]
		if c.Group != t.Group || c.Entry != t.Entry || c.Output != t.Output || len(c.Inputs) != len(t.Inputs) {
			return fmt.Errorf("capability %d: template mismatch", id)
		}
		// Match constrained slots first. Unconstrained slots may share across groups.
		used := map[int]bool{}
		for _, fixed := range []bool{true, false} {
			for _, req := range t.Inputs {
				if (req.Source != nil) != fixed {
					continue
				}
				found := false
				for _, v := range c.Inputs {
					x := w.Capabilities[v]
					if !used[v] && !templates[v].Top && x.Output == req.Output && x.Depth == req.Depth && (!fixed || x.Group == *req.Source) {
						used[v] = true
						found = true
						break
					}
				}
				if !found {
					return fmt.Errorf("capability %d: incompatible dependency", id)
				}
			}
		}
	}
	return nil
}

func (w *Workload) checkPrimary(c community) error {
	cfg := w.Config.Affinity
	if cfg.Primary == 0 {
		if len(c.Primary)+len(c.Representatives) != 0 {
			return fmt.Errorf("unexpected primary business groups")
		}
		return nil
	}
	if len(c.Groups) != min(cfg.Groups, w.Size.Groups) || len(c.Primary) != min(cfg.Primary, len(c.Groups)) || len(c.Representatives) == 0 || len(c.Representatives) > (min(cfg.Common, len(w.Capabilities))+1)/2 {
		return fmt.Errorf("invalid primary groups or representative count")
	}
	for i, g := range c.Primary {
		if !slices.Contains(c.Groups, g) || i > 0 && g <= c.Primary[i-1] {
			return fmt.Errorf("invalid primary group %d", g)
		}
	}
	for j, id := range c.Representatives {
		if id < 0 || id >= len(w.Capabilities) || !slices.Contains(c.Common, id) || !slices.Contains(c.Primary, w.Capabilities[id].Group) || slices.Contains(c.Representatives[:j], id) {
			return fmt.Errorf("invalid representative %d", id)
		}
	}
	return nil
}
