package main

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"slices"
	"time"
)

const second = int64(time.Second)

// A stream belongs to a stage and optionally an agent. Never share a
// sequential generator between the supply, quality and request stages.
const (
	workflowStream        = 1
	networkStream         = 2
	affinityStream        = 3
	supplyStream          = 4
	qualityStream         = 5
	changeStream          = 6
	activityStream        = 7
	timeStream            = 8
	stageStream           = 10
	targetStream          = 11
	driftStream           = 12
	dynamicStream         = 13
	occurrenceStream      = 14
	structureStream       = 15
	activityWeightStream  = 16
	profileStream         = 17
	driftActiveStream     = 18
	qualityGroupStream    = 19
	qualityCapStream      = 20
	changeValueStream     = 21
	changeScopeStream     = 22
	changeTypeStream      = 23
	changeDurationStream  = 24
	quotaStream           = 25
	relatedStream         = 26
	partnerStream         = 27
	coreStream            = 28
	personalRelatedStream = 29
	exploreStream         = 30
	originStream          = 31
	localPreferenceStream = 32
	localRootStream       = 33
	ciCountStream         = 34
	ciResidualStream      = 35
	ciProviderStream      = 36
	ciTimeStream          = 37
	ciTargetStream        = 38
	ciVersionStream       = 39
)

func (c config) rng(stage, id int) *rand.Rand {
	return rand.New(rand.NewPCG(c.Seed, uint64(stage)<<32|uint64(id)))
}

type capability struct {
	Output string `json:"output,omitempty" yaml:"output"`
	ID     int    `json:"id"`
	Group  int    `json:"group"`
	Depth  int    `json:"depth"`
	Inputs []int  `json:"inputs"`
	Entry  bool   `json:"entry"`
}

type community struct {
	Primary         []int `json:"primary_groups,omitempty"`
	Representatives []int `json:"representatives,omitempty"`
	Groups          []int `json:"groups"`
	Common          []int `json:"common"`
	Related         []int `json:"related"`
	inside          map[int]bool
}

type agent struct {
	ID        int       `json:"id"`
	Community int       `json:"community"`
	Contacts  []int     `json:"contacts"`
	Services  []service `json:"services"`
}

type service struct {
	Capability  int        `json:"capability"`
	LegacyLogit *float64   `json:"initial_logit,omitempty"`
	CIs         []instance `json:"cis,omitempty"`
}

type statistics struct {
	Report     metrics `json:"report" yaml:"report"`
	Edges      int     `json:"edges"`
	Cross      int     `json:"cross_edges"`
	Providers  []int   `json:"providers_per_capability"`
	Local      int     `json:"local_services"`
	Related    int     `json:"related_services"`
	Roots      int     `json:"requests"`
	Self       int     `json:"self_capable"`
	Multiple   int     `json:"multiple"`
	Single     int     `json:"single"`
	Outside    int     `json:"outside"`
	NoExternal int     `json:"no_external"`
	Changes    int     `json:"changes"`
}

type workload struct {
	Analysis     analysis     `json:"analysis" yaml:"analysis"`
	Format       string       `json:"format"`
	Config       config       `json:"config"`
	Size         dimensions   `json:"size"`
	Capabilities []capability `json:"capabilities"`
	Communities  []community  `json:"communities"`
	Agents       []agent      `json:"agents"`
	Lifecycle    []ciEvent    `json:"ci_events,omitempty"`
	Changes      []change     `json:"changes"`
	Requests     []request    `json:"requests"`
	Stats        statistics   `json:"statistics"`
}

func generate(c config) (*workload, error) {
	z, err := c.resolve()
	if err != nil {
		return nil, err
	}
	w := &workload{Format: currentFormat, Config: c, Size: z, Agents: make([]agent, c.Agents), Changes: []change{}, Requests: []request{}}
	w.Analysis.Agents = make([]agentAnalysis, c.Agents)
	if err := w.workflow(); err != nil {
		return nil, err
	}
	if err := w.network(); err != nil {
		return nil, err
	}
	if err := w.affinities(); err != nil {
		return nil, err
	}
	if err := w.assign(); err != nil {
		return nil, err
	}
	if err := w.quality(); err != nil {
		return nil, err
	}
	if err := w.instances(false); err != nil {
		return nil, err
	}
	if err := w.demand(); err != nil {
		return nil, err
	}
	w.Stats.Changes = len(w.Changes)
	w.Stats.Roots = len(w.Requests)
	w.summarize()
	if err := w.validate(); err != nil {
		return nil, err
	}
	return w, nil
}

// Poisson edge proposals with weighted endpoints implement the simple
// DC-SBM projection without walking all n*(n-1)/2 pairs.
func (w *workload) network() error {
	n, h := len(w.Agents), w.Size.Communities
	t := w.Config.Topology
	r := w.Config.rng(networkStream, 0)
	weights := make([]float64, n)
	for i := range w.Agents {
		w.Agents[i] = agent{ID: i, Community: i % h, Contacts: []int{}, Services: []service{}}
		weights[i] = 1 + t.Skew*(2*r.Float64()-1)
	}
	if t.Edges != nil {
		for j, e := range *t.Edges {
			if len(e) != 2 || e[0] < 0 || e[0] >= n || e[1] < 0 || e[1] >= n || e[0] == e[1] || slices.Contains(w.Agents[e[0]].Contacts, e[1]) {
				return fmt.Errorf("topology.edges[%d]: invalid or duplicate edge %v", j, e)
			}
			a, b := &w.Agents[e[0]], &w.Agents[e[1]]
			a.Contacts = append(a.Contacts, b.ID)
			b.Contacts = append(b.Contacts, a.ID)
			w.Stats.Edges++
			if a.Community != b.Community {
				w.Stats.Cross++
			}
		}
		for i := range w.Agents {
			slices.Sort(w.Agents[i].Contacts)
		}
		return nil
	}
	if t.Degree > 0 && (h == n && t.Mixing < 1 || h == 1 && t.Mixing > 0) {
		return fmt.Errorf("topology: no eligible pairs for edge budget")
	}
	pick := func(g int) int {
		for {
			i := g + h*r.IntN((n-1-g)/h+1)
			if r.Float64()*(1+t.Skew) < weights[i] {
				return i
			}
		}
	}
	budget := float64(n) * t.Degree / 2
	for x := r.ExpFloat64(); x < budget; x += r.ExpFloat64() {
		a := r.IntN(n) % h
		b := a
		if r.Float64() < t.Mixing {
			for b == a {
				a, b = r.IntN(n)%h, r.IntN(n)%h
			}
		}
		i, j := pick(a), pick(b)
		if i == j || slices.Contains(w.Agents[i].Contacts, j) {
			continue
		}
		w.Agents[i].Contacts = append(w.Agents[i].Contacts, j)
		w.Agents[j].Contacts = append(w.Agents[j].Contacts, i)
		w.Stats.Edges++
		if a != b {
			w.Stats.Cross++
		}
	}
	for i := range w.Agents {
		slices.Sort(w.Agents[i].Contacts)
	}
	return nil
}

func (w *workload) affinities() error {
	r := w.Config.rng(affinityStream, 0)
	groups := make([][]int, w.Size.Groups)
	for _, id := range r.Perm(w.Size.Capabilities) {
		g := w.Capabilities[id].Group
		groups[g] = append(groups[g], id)
	}
	for g, ids := range groups {
		if len(ids) == 0 {
			return fmt.Errorf("workflow.templates: no capability in group %d", g)
		}
	}
	cursor := make([]int, len(groups))
	loads := make([]int, len(groups))
	primaryLoads := make([]int, len(groups))
	seen := map[string]bool{}
	k := min(len(groups), w.Config.Affinity.Groups)
	for h := range w.Size.Communities {
		a := community{inside: make(map[int]bool)}
		// Balance frequencies, randomize ties and prefer unused combinations.
		for attempt := 0; attempt < 16; attempt++ {
			order := r.Perm(len(groups))
			slices.SortStableFunc(order, func(i, j int) int { return loads[i] - loads[j] })
			a.Groups = order[:k:k]
			slices.Sort(a.Groups)
			key := fmt.Sprint(a.Groups)
			if !seen[key] || k == len(groups) {
				seen[key] = true
				break
			}
		}
		for _, g := range a.Groups {
			loads[g]++
		}

		r.Shuffle(k, func(i, j int) { a.Groups[i], a.Groups[j] = a.Groups[j], a.Groups[i] })
		cfg := w.Config.Affinity
		if cfg.Primary > 0 {
			order := slices.Clone(a.Groups)
			slices.SortStableFunc(order, func(i, j int) int { return primaryLoads[i] - primaryLoads[j] })
			a.Primary = order[:min(k, cfg.Primary)]
			for _, g := range a.Primary {
				primaryLoads[g]++
			}
			a.take(groups, cursor, a.Primary, (min(cfg.Common, len(w.Capabilities))+1)/2)
			a.Representatives = slices.Clone(a.Common)
			if len(a.Common) < cfg.Common {
				for _, id := range a.preferredInputs(w, a.Representatives, w.Config.rng(partnerStream, h)) {
					a.inside[id] = true
					a.Common = append(a.Common, id)
					if len(a.Common) == cfg.Common {
						break
					}
				}
			}
			a.take(groups, cursor, a.Primary, cfg.Common)
			slices.Sort(a.Primary)
		}
		a.take(groups, cursor, a.Groups, cfg.Common)
		a.fillRelated(w, groups, h)
		if len(a.Related) == 0 {
			w.Stats.Report.EmptyRelated++
			if w.Config.Affinity.RequireRelated {
				return fmt.Errorf("affinity: community %d has no related capabilities outside its common set", h)
			}
		}
		slices.Sort(a.Common)
		slices.Sort(a.Groups)
		w.Communities = append(w.Communities, a)
	}
	return nil
}

func (w *workload) has(i, id int) bool {
	return slices.ContainsFunc(w.Agents[i].Services, func(s service) bool { return s.Capability == id })
}

// take rotates each shuffled group across communities. A previous pass may
// already have selected some of its members as workflow inputs.
func (a *community) take(groups [][]int, cursor, order []int, limit int) {
	for len(a.Common) < limit {
		before := len(a.Common)
		for _, g := range order {
			ids := groups[g]
			for range ids {
				id := ids[cursor[g]%len(ids)]
				cursor[g]++
				if !a.inside[id] {
					a.inside[id] = true
					a.Common = append(a.Common, id)
					break
				}
			}
			if len(a.Common) == limit {
				return
			}
		}
		if len(a.Common) == before {
			return
		}
	}
}

// Each parent contributes unit mass split among its direct inputs.
// Independent exponential arrival times give a weighted order without
// replacement. Draw in first-seen order so map iteration never affects a seed.
func (a community) preferredInputs(w *workload, parents []int, r *rand.Rand) []int {
	var ids []int
	weights := map[int]float64{}
	for _, parent := range parents {
		inputs := w.Capabilities[parent].Inputs
		for _, id := range inputs {
			if a.inside[id] || !slices.Contains(a.Groups, w.Capabilities[id].Group) {
				continue
			}
			if weights[id] == 0 {
				ids = append(ids, id)
			}
			weights[id] += 1 / float64(len(inputs))
		}
	}
	for _, id := range ids {
		weights[id] = r.ExpFloat64() / weights[id]
	}
	slices.SortStableFunc(ids, func(i, j int) int { return cmp.Compare(weights[i], weights[j]) })
	return ids
}

// The related cap never feeds back into common membership. A smaller cap
// takes a prefix of the same priorities (the full pool needs no ordering).
func (a *community) fillRelated(w *workload, groups [][]int, h int) {
	for _, g := range a.Groups {
		for _, id := range groups[g] {
			if !a.inside[id] {
				a.Related = append(a.Related, id)
			}
		}
	}
	limit := w.Config.Affinity.Related
	if len(a.Related) <= limit {
		return
	}
	rng := w.Config.rng(relatedStream, h)
	rng.Shuffle(len(a.Related), func(i, j int) { a.Related[i], a.Related[j] = a.Related[j], a.Related[i] })
	if len(a.Primary) == 0 || limit == 0 {
		a.Related = slices.Clone(a.Related[:limit])
		return
	}
	ids := a.preferredInputs(w, a.Common, rng)
	if len(ids) >= limit {
		a.Related = ids[:limit]
		return
	}
	used := make(map[int]bool, len(ids))
	for _, id := range ids {
		used[id] = true
	}
	for _, primary := range []bool{true, false} {
		for _, id := range a.Related {
			if !used[id] && primary == slices.Contains(a.Primary, w.Capabilities[id].Group) {
				ids = append(ids, id)
				if len(ids) == limit {
					a.Related = ids
					return
				}
			}
		}
	}
}
