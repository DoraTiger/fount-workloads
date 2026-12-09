"""Expand reusable capability families, provider sets and demand phases into events."""
from bisect import bisect_right
from collections import defaultdict
from itertools import combinations
import random


def capability(role, market, generation):
    name = f"{role}{market}"
    return name if generation == 0 else f"{name}g{generation + 1}"


def expand_groups(settings):
    spec = settings["groups"]
    size, tps, seconds = (settings[k] for k in ("nodes", "tps", "seconds"))
    width = spec["size"]
    if any(type(v) is not int or v <= 0 for v in (size, tps, seconds, width)) or size % width:
        raise ValueError("use positive sizes, rate and duration, with complete groups")
    sets, families, demand = (spec[k] for k in ("provider_sets", "capabilities", "demand"))
    phases = demand["phases"]
    starts = [p["from_seconds"] for p in phases]
    if not starts or starts[0] != 0 or starts != sorted(set(starts)) or any(type(s) is not int for s in starts):
        raise ValueError("demand phases must start at zero and increase in whole seconds")
    if demand["markets"] not in ("all", "without_own_supply"):
        raise ValueError("unknown demand market selection")
    shuffle = demand["shuffle_every_rounds"]
    if type(shuffle) is not int or shuffle < 0:
        raise ValueError("shuffle_every_rounds must be a nonnegative integer")
    seed = settings["seed"]
    peers = [f"p{i:03}" for i in range(size)]
    events = {p: [] for p in peers}
    edges, deps, contracts = [], {}, {}
    release_times = {}
    for phase in phases:
        if phase["target"] not in families:
            raise ValueError(f"unknown demand target {phase['target']}")
        for key in ("switch_delay", "tag_rounds"):
            if type(phase.get(key, 0)) is not int or phase.get(key, 0) < 0:
                raise ValueError(f"{key} must be a nonnegative integer")
    for role, family in families.items():
        if family["providers"] not in sets or family.get("contract", role) not in families:
            raise ValueError(f"unknown provider set or contract for {role}")
        first = family["publish_at"]
        interval = family.get("repeat_every")
        if type(first) is not int or first < 0 or (interval is not None and (type(interval) is not int or interval <= 0)):
            raise ValueError(f"invalid publication time for {role}")
        release_times[role] = list(range(first, seconds, interval)) if interval else ([first] if first < seconds else [])

    for start in range(0, size, width):
        group = peers[start:start + width]
        edges.extend(combinations(group, 2))
        if start + width < size or size > 2 * width:
            edges.append((group[0], peers[(start + width) % size]))
        suppliers = defaultdict(set)
        due = defaultdict(list)
        for j in range(width):
            market = start + j
            for set_name, placement in sets.items():
                offsets = placement["offsets"]
                qualities = list(placement["qualities_bp"])
                if len(qualities) != len(offsets) or not offsets or len(set(offsets)) != len(offsets) or any(
                        type(k) is not int or not 0 <= k < width for k in offsets):
                    raise ValueError(f"invalid offsets or qualities for {set_name}")
                if placement.get("shuffle_qualities", False):
                    random.Random(f"{seed}quality/{market}").shuffle(qualities)
                for offset, quality in zip(offsets, qualities):
                    owner = group[(j + offset) % width]
                    for role, family in families.items():
                        if family["providers"] != set_name:
                            continue
                        suppliers[owner].add(market)
                        for gen, second in enumerate(release_times[role]):
                            cap = capability(role, market, gen)
                            required = family.get("requires", [])
                            if isinstance(required, str):
                                required = [required]
                            deps[cap] = [capability(target, market, 0) for target in required]
                            contracts[cap] = capability(family.get("contract", role), market, 0)
                            due[owner, second].append(dict(kind="publish", capability=cap,
                                quality_bp=quality, version=f"{owner}.{cap}.1", at_ns=second * 10**9))
        for owner in group:
            markets = [m for m in range(start, start + width)
                       if demand["markets"] == "all" or m not in suppliers[owner]]
            if not markets:
                raise ValueError(f"{owner} has no eligible demand markets")
            rng = random.Random(f"{seed}schedule/{owner}")
            count = len(markets)
            for slot in range(seconds * tps):
                second = slot // tps
                if slot % tps == 0:
                    events[owner].extend(due[owner, second])
                if shuffle and slot % (count * shuffle) == 0:
                    rng.shuffle(markets)
                phase = phases[bisect_right(starts, second) - 1]
                role = phase["target"]
                # A delay applies to later generations; the initial release is immediately eligible.
                releases = release_times[role]
                if not releases or second < releases[0]:
                    raise ValueError(f"{role} requested before publication")
                lag = phase.get("switch_delay", 0)
                gen = max(0, bisect_right(releases, second - lag) - 1)
                rounds = phase.get("tag_rounds", 0)
                tagged = slot - phase["from_seconds"] * tps < rounds * count
                cap = capability(role, markets[slot % count], gen)
                events[owner].append(dict(kind="request", capability=cap,
                    id=f"{owner}.{'target' if tagged else 'load'}.{slot}"))
    profile = settings["market"]
    corpus = dict(seed=seed, nodes=events, capabilities=deps, contracts=contracts,
                  quality=dict(mean_bp=profile["mean_bp"], scale_bp=profile["scale_bp"],
                               loadings=dict.fromkeys(deps, profile["loading"])))
    network = settings["network"].copy()
    if network["topology"].get("layout") == "grouped":
        network["topology"] = dict(seed=network["topology"]["seed"], edges=[list(edge) for edge in edges])
    return dict(mode="explicit", corpus=corpus, network=network)
