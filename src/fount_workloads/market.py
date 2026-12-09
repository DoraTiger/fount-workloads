"""Generate per-node supply, demand, qualities and contacts for a service market."""
from collections import defaultdict
from dataclasses import dataclass
from itertools import combinations
import random

from .freeze import freeze
from .freeze_network import freeze as freeze_network


@dataclass(frozen=True)
class MarketRecipe:
    change: str
    reverse_ranking: bool
    intermediate_roles: list
    group_size: int
    qualities_bp: tuple
    broker_quality_bp: int
    mean_bp: int
    warmup_seconds: int
    cycle_seconds: int
    overlap_seconds: int
    drift_horizon_seconds: int
    markets_per_caller: int | None

    scale_bp: int
    loading: float
    first_release_seconds: int | None
    switch_delay_seconds: int | None
    target_requests: int | None
    quality_seed: str | None
    demand_seed: str | None
    shuffle_qualities: bool
    shuffle_every_rounds: int

    def validate(self, nodes, tps, seconds):
        for key, value in vars(self).items():
            if key in {"change", "intermediate_roles", "loading", "qualities_bp", "reverse_ranking", "shuffle_qualities"}:
                continue
            if key in {"quality_seed", "demand_seed"}:
                if value is not None and not isinstance(value, str):
                    raise ValueError(f"{key} must be a string or null")
            elif value is None and key in {"markets_per_caller", "first_release_seconds", "switch_delay_seconds", "target_requests"}:
                continue
            elif type(value) is not int or value < 0:
                raise ValueError(f"{key} must be a nonnegative integer")
        if any(type(v) is not int or v <= 0 for v in (nodes, tps, seconds)):
            raise ValueError("nodes, tps and seconds must be positive integers")
        if type(self.reverse_ranking) is not bool or type(self.shuffle_qualities) is not bool:
            raise ValueError("reverse_ranking and shuffle_qualities must be boolean")
        if type(self.loading) not in (int, float) or not -1 <= self.loading <= 1:
            raise ValueError("loading must be in [-1, 1]")
        if max(self.mean_bp, self.broker_quality_bp) > 10000:
            raise ValueError("quality must be in [0, 10000] basis points")
        if self.change not in {"stable", "version", "capability", "quality"}:
            raise ValueError("unknown market change")
        levels = self.qualities_bp
        if not levels or sorted(set(levels)) != list(levels) or any(
            type(v) is not int or not 0 <= v <= 10000 for v in levels
        ):
            raise ValueError("qualities_bp must be increasing distinct integer basis points")
        roles = self.intermediate_roles
        if not isinstance(roles, list) or any(
            not isinstance(role, str) or not role.isascii() or not role.isalpha()
            or role in {"a", "c", "d"} for role in roles
        ) or len(set(roles)) != len(roles):
            raise ValueError("intermediate_roles requires distinct alphabetic names other than a, c and d")
        available = self.group_size - len(roles) - len(levels) - 1
        if available < 1 or nodes < self.group_size or nodes % self.group_size:
            raise ValueError("use complete groups with room for a broker, providers and a caller")
        if self.markets_per_caller is not None and not 1 <= self.markets_per_caller <= available:
            raise ValueError("markets_per_caller exceeds the eligible markets")
        if min(seconds, tps, self.cycle_seconds) < 1 or min(self.warmup_seconds, self.overlap_seconds, self.drift_horizon_seconds) < 0:
            raise ValueError("invalid rate or duration")


def build_market(size, tps, seconds, seed, recipe, network_recipe):
    """Build the shared corpus and initial network for a market."""
    recipe.validate(size, tps, seconds)
    first_release = recipe.warmup_seconds if recipe.first_release_seconds is None else recipe.first_release_seconds
    switch_delay = recipe.warmup_seconds if recipe.switch_delay_seconds is None else recipe.switch_delay_seconds
    if recipe.change == "version" and first_release == 0:
        raise ValueError("a successor must be published after its predecessor")
    peers = [f"p{i:03}" for i in range(size)]
    quality_seed = seed if recipe.quality_seed is None else recipe.quality_seed
    demand_seed = seed if recipe.demand_seed is None else recipe.demand_seed
    width = recipe.group_size
    depth = len(recipe.intermediate_roles)
    warmup = recipe.warmup_seconds * tps
    inverse = dict(zip(recipe.qualities_bp, reversed(recipe.qualities_bp)))
    nodes = {p: [] for p in peers}
    edges, deps, contracts = [], {}, {}
    cycle_seconds = recipe.cycle_seconds
    cycle_slots = cycle_seconds * tps
    sibling = recipe.change == "capability"
    for start in range(0, len(peers), width):
        group = peers[start:start+width]
        later_offers = defaultdict(list)
        edges.extend(combinations(group, 2))
        if start + width < len(peers) or len(peers) > 2 * width:
            edges.append((group[0], peers[(start+width) % len(peers)]))
        for j, broker in enumerate(group):
            market = start+j
            a, c, d = (f"{role}{market}" for role in "acd")
            intermediates = [f"{role}{market}" for role in recipe.intermediate_roles]
            chain = [a, *intermediates, c]
            deps.update(zip(chain, chain[1:]))
            deps.update({c: None, d: None})
            contracts.update({a:a, c:c, d:c})
            def publish(owner, cap, q, second=0, generation=1, prior=None):
                version = f"{owner}.{cap}.{generation}"
                event = dict(kind="publish", capability=cap, quality_bp=q, version=version,
                             at_ns=second * 1_000_000_000)
                if prior:
                    event["predecessor"] = prior
                cycle = second // cycle_seconds
                stream = later_offers[owner, cycle] if cycle else nodes[owner]
                stream.append(event)
                return version
            publish(broker,a,recipe.broker_quality_bp)
            for offset, cap in enumerate(intermediates, 1):
                contracts[cap] = cap
                publish(group[(j + offset) % width], cap, recipe.broker_quality_bp)
            qualities = list(recipe.qualities_bp)
            if recipe.shuffle_qualities:
                random.Random(f"{quality_seed}quality/{market}").shuffle(qualities)
            for pos, q in enumerate(qualities, 1):
                owner = group[(j + depth + pos) % width]
                old = publish(owner,c,q)
                publish(owner,d, inverse[q] if sibling and recipe.reverse_ranking else q)
                if sibling:
                    for cycle, second in enumerate(range(cycle_seconds, seconds, cycle_seconds), 1):
                        other = f"{d}g{cycle+1}"
                        deps[other], contracts[other] = None, c
                        reversed_order = recipe.reverse_ranking and cycle % 2 == 0
                        publish(owner, other, inverse[q] if reversed_order else q, second)
                elif recipe.change == "version":
                    reverse = recipe.reverse_ranking
                    for cycle, second in enumerate(range(first_release, seconds, cycle_seconds)):
                        new_quality = inverse[q] if reverse and cycle % 2 == 0 else q
                        new = publish(owner, c, new_quality, second, cycle+2, old)
                        release_cycle = second // cycle_seconds
                        stream = later_offers[owner, release_cycle] if release_cycle else nodes[owner]
                        stream.append(dict(kind="withdraw", capability=c, version=old,
                                           at_ns=(second + recipe.overlap_seconds) * 1_000_000_000))
                        old = new
        for i,p in enumerate(group):
            markets = [start + j for j in range(width) if (i - j) % width > depth + len(recipe.qualities_bp)]
            markets = markets[:recipe.markets_per_caller]
            count = len(markets)
            shuffle_interval = count * recipe.shuffle_every_rounds
            rng = random.Random(f"{demand_seed}schedule/{p}")
            for slot in range(seconds * tps):
                if slot and slot % cycle_slots == 0:
                    nodes[p].extend(later_offers[p, slot // cycle_slots])
                if shuffle_interval and slot % shuffle_interval == 0:
                    rng.shuffle(markets)
                target=warmup <= slot < warmup + (count if recipe.target_requests is None else recipe.target_requests)
                role="a" if slot<warmup else ("d" if sibling else "c")
                cap=f"{role}{markets[slot%count]}"
                if role == "d" and slot >= cycle_slots + switch_delay * tps:
                    cap += f"g{1 + (slot - switch_delay * tps) // cycle_slots}"
                nodes[p].append(dict(kind="request",capability=cap,
                                     id=f"{p}.{'target' if target else 'load'}.{slot}"))
    corpus=freeze(dict(seed=seed, nodes=nodes, capabilities=deps, contracts=contracts,
                       quality=dict(mean_bp=recipe.mean_bp,scale_bp=recipe.scale_bp,loadings=dict.fromkeys(deps,recipe.loading))))
    if recipe.change == "quality" and recipe.reverse_ranking:
        leaf_caps = {f"c{market}" for market in range(size)}
        for node in corpus["nodes"].values():
            deltas = {}
            for offer in node["events"]:
                if offer["kind"] == "publish" and offer["capability"] in leaf_caps:
                    quality = offer["quality_bp"]
                    if inverse[quality] != quality:
                        deltas[offer["capability"]] = inverse[quality] - quality
            if deltas:
                baseline = dict.fromkeys(deltas, 0)
                node["quality_changes"] = [
                    dict(at_ns=second * 1_000_000_000, delta_bp=deltas if cycle % 2 else baseline)
                    for cycle, second in enumerate(range(cycle_seconds, max(recipe.drift_horizon_seconds, seconds), cycle_seconds), 1)]
    topology = network_recipe["topology"]
    if "layout" in topology:
        if topology["layout"] != "grouped" or set(topology) != {"layout", "seed"}:
            raise ValueError("grouped topology requires layout and seed")
        network_recipe = dict(network_recipe, topology=dict(seed=topology["seed"], edges=edges))
    network = freeze_network(corpus, network_recipe)
    return corpus, network
