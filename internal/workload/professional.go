package workload

// Each (agent, held service, direct input) is counted once. No provider
// selection or runtime request is implied. Community indices match the market.
type professionalCounts struct {
	Inputs     int      `json:"direct_inputs"`
	Common     int      `json:"common"`
	Related    int      `json:"related"`
	Candidates coverage `json:"initial_candidates"`
	Self       int      `json:"self_capable"`
	Composite  int      `json:"composite_services"`
	Full       int      `json:"fully_covered"`
	InPool     *float64 `json:"community_coverage"`
	OneHop     *float64 `json:"one_hop_coverage"`
}

type professionalReport struct {
	professionalCounts
	ByCommunity []professionalCounts `json:"by_community"`
}

func (w *Workload) professionalStats() *professionalReport {
	p := &professionalReport{ByCommunity: make([]professionalCounts, len(w.Communities))}
	for i, a := range w.Agents {
		s := &p.ByCommunity[a.Community]
		for _, service := range a.Services {
			inputs := w.Capabilities[service.Capability].Inputs
			if len(inputs) == 0 {
				continue
			}
			w.countInputs(s, i, inputs)
		}
	}
	for i := range p.ByCommunity {
		s := &p.ByCommunity[i]
		s.rates()
		p.Inputs += s.Inputs
		p.Common += s.Common
		p.Related += s.Related
		p.Candidates.Multiple += s.Candidates.Multiple
		p.Candidates.Single += s.Candidates.Single
		p.Candidates.Outside += s.Candidates.Outside
		p.Candidates.NoExternal += s.Candidates.NoExternal
		p.Self += s.Self
		p.Composite += s.Composite
		p.Full += s.Full
	}
	p.rates()
	return p
}

func (s *professionalCounts) rates() {
	s.InPool = ratio(s.Common+s.Related, s.Inputs)
	s.OneHop = ratio(s.Candidates.Single+s.Candidates.Multiple, s.Inputs)
}

func (w *Workload) initialCandidates(i, id int) int {
	n := 0
	for _, peer := range w.Agents[i].Contacts {
		if w.has(peer, id) {
			n++
		}
	}
	return n
}

func (w *Workload) countInputs(s *professionalCounts, i int, inputs []int) {
	h := w.Communities[w.Agents[i].Community]
	s.Composite++
	full := true
	for _, id := range inputs {
		s.Inputs++
		switch h.category(id) {
		case 0:
			s.Common++
		case 1:
			s.Related++
		}
		external := w.Stats.Providers[id]
		if w.has(i, id) {
			s.Self++
			external--
		}
		n := w.initialCandidates(i, id)
		s.Candidates.record(n, external)
		if n == 0 {
			full = false
		}
	}
	if full {
		s.Full++
	}
}
