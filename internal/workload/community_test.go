package workload

import (
	"reflect"
	"slices"
	"testing"

	"github.com/DoraTiger/fount-workloads/internal/config"
)

// Only the business environment changes. The requested targets may differ.
func pairedMarkets(t *testing.T, c config.Config) (*Workload, *Workload) {
	t.Helper()
	c.Affinity.Primary = 0
	a := market(t, c)
	c.Affinity.Primary = 2
	b := market(t, c)
	if !reflect.DeepEqual(a.Capabilities, b.Capabilities) || len(a.Requests) != len(b.Requests) {
		t.Fatal("workflow or request count changed")
	}
	for i, x := range a.Communities {
		y := b.Communities[i]
		if !slices.Equal(x.Groups, y.Groups) || len(x.Common) != len(y.Common) || len(x.Related) != len(y.Related) {
			t.Fatalf("changed group membership or capacity %d", i)
		}
	}
	for i, x := range a.Agents {
		y := b.Agents[i]
		if x.Community != y.Community || !slices.Equal(x.Contacts, y.Contacts) || len(x.Services) != len(y.Services) {
			t.Fatalf("changed contact network or service count %d", i)
		}
	}
	for i, x := range a.Requests {
		y := b.Requests[i]
		if x.Agent != y.Agent || x.Sequence != y.Sequence || x.At != y.At {
			t.Fatalf("request clock changed at %d", i)
		}
	}
	return a, b
}

func TestPrimaryGroups(t *testing.T) {
	c := coverageScenario(t, "combined", 1000)
	if c.Affinity.Primary != 2 {
		t.Fatal("expected two primary groups by default")
	}
	a, b := pairedMarkets(t, c)
	for _, h := range b.Communities {
		if len(h.Primary) != 2 || len(h.Representatives) != 12 {
			t.Fatal(h)
		}
	}
	// Neither the network realization nor the known service quality selects
	// a business environment.
	c.Topology.Mixing = .4
	c.Quality.Baseline = 2
	if !reflect.DeepEqual(b.Communities, market(t, c).Communities) {
		t.Fatal("community pools depend on network edges or quality")
	}
	c.Affinity.Primary = -1
	if _, err := generate(c); err == nil {
		t.Fatal("negative primary group count accepted")
	}
	c = a.Config
	data, err := config.EffectiveYAML(c)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := config.Read(data)
	if err != nil || !reflect.DeepEqual(c, restored) {
		t.Fatalf("legacy selection lost on YAML round trip: %v", err)
	}
	c.Affinity.Groups = 1
	c.Affinity.Primary = 2
	c.Affinity.Common = 1
	w := market(t, c)
	if len(w.Communities[0].Primary) != 1 || len(w.Communities[0].Common) != 1 {
		t.Fatal("market bounds ignored")
	}
	w.Communities[0].Representatives[0] = -1
	if err := w.Validate(); err == nil {
		t.Fatal("invalid representative accepted")
	}
	b.Stats.Report.Professional.ByCommunity[0].Full++
	if _, err := b.CheckedStats(); err == nil {
		t.Fatal("corrupt professional counts accepted")
	}
}

func TestInputPreference(t *testing.T) {
	// Input 2 is shared, 3 is already selected, 4 belongs to a secondary
	// group, 5 belongs to an unrelated group and 6 is only transitive.
	w := &Workload{Capabilities: []Capability{
		{Inputs: []int{2, 3, 4, 5}}, {Inputs: []int{2}}, {Inputs: []int{6}}, {}, {Group: 1}, {Group: 2}, {},
	}}
	h := community{Groups: []int{0, 1}, Primary: []int{0}, Common: []int{0, 1, 3}, inside: map[int]bool{0: true, 1: true, 3: true}}
	r := rng(w.Config, partnerStream, 0)
	wins := 0
	for range 2000 {
		ids := h.preferredInputs(w, h.Common, r)
		if len(ids) != 2 || !slices.Contains(ids, 2) || !slices.Contains(ids, 4) {
			t.Fatal(ids)
		}
		if ids[0] == 2 {
			wins++
		}
	}
	// First choice probability is (1+1/4)/(1+1/4+1/4) = 5/6.
	if wins < 1550 || wins > 1770 {
		t.Fatalf("unexpected weighted choices %d", wins)
	}
	w.Config.Affinity.Related = 2
	h.fillRelated(w, [][]int{{0, 1, 2, 3, 6}, {4}, {5}}, 0)
	if !slices.Contains(h.Related, 2) || !slices.Contains(h.Related, 4) {
		t.Fatal(h.Related)
	}
}

func TestProfessionalCounts(t *testing.T) {
	w := &Workload{
		Capabilities: []Capability{{Inputs: []int{1, 2, 3}}, {}, {}, {}, {Inputs: []int{1}}},
		Communities:  []community{{inside: map[int]bool{1: true}, Related: []int{2}}, {}},
		Agents: []Agent{
			{Services: []service{{Capability: 0}, {Capability: 3}, {Capability: 4}}, Contacts: []int{1}},
			{Services: []service{{Capability: 1}}, Contacts: []int{0}},
			{Community: 1, Services: []service{{Capability: 2}}},
		},
		Stats: Statistics{Providers: []int{1, 1, 1, 1, 1}},
	}
	p := w.professionalStats()
	if p.Inputs != 4 || p.Common != 2 || p.Related != 1 || p.Candidates != (coverage{Single: 2, Outside: 1, NoExternal: 1}) || p.Self != 1 || p.Composite != 2 || p.Full != 1 || *p.InPool != .75 || *p.OneHop != .5 || p.ByCommunity[1].InPool != nil || p.ByCommunity[1].OneHop != nil {
		t.Fatal(p)
	}
}
