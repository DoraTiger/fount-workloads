package workload

import (
	"math/rand/v2"

	"github.com/DoraTiger/fount-workloads/internal/config"
)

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

func rng(c config.Config, stage, id int) *rand.Rand {
	return rand.New(rand.NewPCG(c.Seed, uint64(stage)<<32|uint64(id)))
}

// Agent and object identifiers are both below 2^20. Keep their bits
// separate from the stage tag and from each other.
func objectRNG(c config.Config, stage, agent, id int) *rand.Rand {
	return rand.New(rand.NewPCG(c.Seed, uint64(stage)<<48|uint64(agent)<<24|uint64(id)))
}
