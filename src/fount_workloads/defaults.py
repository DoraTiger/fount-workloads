"""Built-in workload settings. The graph configuration is also the public YAML export."""
import yaml


GRAPH_DEFAULTS = """# Node population and load. Each node issues tps × seconds root requests.
nodes: 16
seed: s01
tps: 2
seconds: 4

# Capability graph and provider placement
graph:
  # Depth counts edges. Branches limits the children of each capability.
  capabilities: 12
  depth: 3
  branches: 3
  roots: 2
  shared_downstream: true
  providers: 2

# Root demand per node
requests:
  # Sample two capabilities independently for each node.
  capabilities: 2
  # Assign three quarters of the requests to the first sampled capability.
  weights: [3, 1]
  by_node:
    # Choose both targets and their shares for this node.
    p000: {capabilities: [k003, k007], weights: [1, 1]}
"""

# Settings specific to other recipe types and to the shared network/quality model.
RECIPE_DEFAULTS = """# Market and behavior recipes. The quality profile also applies to other modes.
market:
  change: stable            # stable, capability, version or quality
  reverse_ranking: false    # Exchange high and low quality ranks on changes.
  intermediate_roles: []    # Ordered roles between a and c; [b] generates a -> b -> c.
  group_size: 8             # Number of nodes in each market group.
  qualities_bp: [6500, 8200, 9700]  # Ascending leaf offer qualities; one supplier per entry.
  broker_quality_bp: 10000
  mean_bp: 8200             # Mean of the underlying provider profile.
  scale_bp: 0               # Profile deviation in basis points. Offers use the levels above.
  loading: 1              # Shared provider factor loading for market capabilities.
  warmup_seconds: 2         # Duration of initial composite demand.
  first_release_seconds: null  # First successor publication; null follows warmup.
  switch_delay_seconds: null   # Delay before demanding a new capability; null follows warmup.
  cycle_seconds: 30         # Interval between successive changes.
  overlap_seconds: 0        # Time before withdrawing a replaced version.
  drift_horizon_seconds: 120   # Minimum horizon for scheduling private quality changes.
  markets_per_caller: null  # null uses all markets where the caller has no supply role.
  target_requests: null     # Tagged requests after warmup; null marks one round.
  quality_seed: null        # null inherits the top-level seed.
  demand_seed: null
  shuffle_qualities: true
  shuffle_every_rounds: 1   # 0 preserves visit order; positive values set reshuffle interval.

network:
  topology:
    seed: native-linked
    layout: null            # Grouped markets use grouped links; graph/services use complete links.
    # Replace layout with edges for fixed links, or edge_count and skew for sampling.
    # Sampled topologies accept shuffle_nodes (default true) to permute degree ranks.
  malicious:
    seed: native-honest
    # Selected nodes may use endorse_allies: true or a random_report mapping
    # with numerator, denominator and limit, as in the report settings below.
    share_bp: 0             # Selected fraction in basis points; alternatively specify nodes.

# Used by behaviors mode.
target_markets: null        # null targets one market per group, rotating the broker.
endorsement_seed: first-visit-endorsement
report_seed: first-visit-report
report: {numerator: 1, denominator: 8, limit: 16}

# Used by explicit mode. Set corpus and network to recipe paths or mappings.
corpus: null

# Used by services mode. Names are local to this recipe.
# A list fixes the providers; count samples distinct providers from the pool.
services:
  k000: {requires: k001, providers: [p001]}
  k001: {providers: {count: 2, pool: [p002, p003, p004]}}
# Each selected caller repeats its root cycle for the configured window.
demand:
  - callers: [p000]
    cycle: [k000, k001]

# Used by groups mode. See examples/groups.yaml for a runnable configuration.
# groups.size controls peer group size.
# groups.provider_sets.<name>: offsets, qualities_bp, shuffle_qualities
# groups.capabilities.<name>: providers, requires, contract, publish_at, repeat_every
# groups.demand: markets, shuffle_every_rounds, phases
# Each phase sets from_seconds, target and optionally switch_delay and tag_rounds.
groups: null
"""


def full_defaults_text():
    mode = "# Recipe modes: graph, groups, market, behaviors, services and explicit. For catalogue, start from examples/open-market/document-market.yaml.\nmode: graph\n"
    return mode + "\n" + GRAPH_DEFAULTS + "\n" + RECIPE_DEFAULTS


def settings_defaults():
    return yaml.safe_load(full_defaults_text())
