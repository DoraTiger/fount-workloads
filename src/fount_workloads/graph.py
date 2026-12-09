"""Generate an abstract layered DAG and resolve its provider placement."""
from fractions import Fraction
from math import gcd, isfinite
import random


def node_demand(settings, nodes, caps):
    config = settings["requests"]
    if not isinstance(config, dict) or set(config) != {"capabilities", "weights", "by_node"}:
        raise ValueError("requests accepts capabilities, weights and by_node")
    overrides = config["by_node"]
    if not isinstance(overrides, dict) or set(overrides) - set(nodes):
        raise ValueError("requests.by_node requires known node IDs")
    slots = settings["tps"] * settings["seconds"]
    schedules = []
    for node in nodes:
        entry = overrides.get(node, {})
        if not isinstance(entry, dict) or set(entry) - {"capabilities", "weights"}:
            raise ValueError(f"invalid request settings for {node}")
        selected = entry.get("capabilities", config["capabilities"])
        rng = random.Random(f'{settings["seed"]}/demand/{node}')
        if type(selected) is int and 1 <= selected <= len(caps):
            selected = rng.sample(caps, selected)
        if (not isinstance(selected, list) or not selected or any(c not in caps for c in selected)
                or len(set(selected)) != len(selected)):
            raise ValueError(f"{node}: capabilities must be a valid count or distinct capability IDs")
        weights = entry.get("weights", config["weights"])
        if weights is None:
            weights = [1] * len(selected)
        if (not isinstance(weights, list) or len(weights) != len(selected)
                or any(type(w) not in (int, float) or not isfinite(w) or w < 0 for w in weights)
                or not any(weights)):
            raise ValueError(f"{node}: supply one nonnegative weight per capability and a positive total")
        shares = [Fraction(str(w)) for w in weights]
        total = sum(shares)
        quotas = [slots * share / total for share in shares]
        counts = [int(q) for q in quotas]
        order = list(range(len(counts)))
        rng.shuffle(order)
        order.sort(key=lambda i: quotas[i] - counts[i], reverse=True)
        for i in order[:slots - sum(counts)]:
            counts[i] += 1
        divisor = gcd(*counts)
        cycle = [cap for cap, count in zip(selected, counts) for _ in range(count // divisor)]
        rng.shuffle(cycle)
        schedules.append(dict(callers=[node], cycle=cycle))
    return schedules


def graph_recipe(settings):
    graph = settings["graph"]
    if not isinstance(graph, dict) or set(graph) != {"capabilities", "depth", "branches", "providers", "roots", "shared_downstream"}:
        raise ValueError("graph requires capabilities, depth, branches, providers, roots and shared_downstream")
    n, depth, fan, replicas = (graph[k] for k in ("capabilities", "depth", "branches", "providers"))
    placement_pool = None
    if isinstance(replicas, dict):
        if set(replicas) != {"count", "pool"}:
            raise ValueError("graph.providers accepts a count or {count, pool}")
        placement_pool = replicas["pool"]
        replicas = replicas["count"]
    if any(type(v) is not int for v in (n, depth, fan, replicas)) or min(n, fan, replicas) < 1 or not 0 <= depth < n:
        raise ValueError("use positive counts and a dependency depth in [0, capabilities)")
    if any(type(settings[k]) is not int or settings[k] < 1 for k in ("tps", "seconds")):
        raise ValueError("tps and seconds must be positive integers")
    size = settings["nodes"]
    if type(size) is not int or size < 1 or replicas > size:
        raise ValueError("nodes must be positive and at least the provider count")
    nodes = [f"p{i:03}" for i in range(size)]
    peers = nodes.copy()
    if placement_pool is not None:
        if (not isinstance(placement_pool, list) or any(node not in peers for node in placement_pool)
                or len(set(placement_pool)) != len(placement_pool) or len(placement_pool) < replicas):
            raise ValueError("provider pool must contain enough distinct provider node IDs")
        peers = list(placement_pool)
    if replicas == 1 and depth and len(peers) < 2:
        raise ValueError("single-provider dependencies require at least two eligible peers")
    roots = graph["roots"]
    if type(roots) is not int or not 1 <= roots <= n - depth:
        raise ValueError("graph.roots must leave enough capabilities for the requested depth")
    if type(graph["shared_downstream"]) is not bool:
        raise ValueError("graph.shared_downstream must be a boolean")
    rng = random.Random(f'{settings["seed"]}/graph')
    # A spine fixes the longest path. Fill free child slots above the final level.
    levels = [[i] for i in range(depth + 1)]
    children = [[i + 1] if i < depth else [] for i in range(n)]
    slots = [(i, i) for i in range(depth) if fan > 1]
    extra_roots = range(depth + 1, depth + roots)
    levels[0].extend(extra_roots)
    if depth:
        slots.extend((i, 0) for i in extra_roots)
    for i in range(depth + roots, n):
        if not slots:
            raise ValueError("capability count exceeds the capacity of the configured roots at this depth and fan-out")
        k = rng.randrange(len(slots))
        parent, level = slots[k]
        levels[level + 1].append(i)
        children[parent].append(i)
        if len(children[parent]) == fan:
            slots[k] = slots[-1]
            slots.pop()
        if level + 1 < depth:
            slots.append((i, level + 1))
    # Additional edges permit shared downstream capabilities within the same bound.
    if graph["shared_downstream"]:
        for parents, downstream in zip(levels, levels[1:]):
            for i in parents:
                existing = set(children[i])
                options = [j for j in downstream if j not in existing]
                children[i].extend(rng.sample(options, min(fan - len(existing), len(options))))
    placement = random.Random(f'{settings["seed"]}/placement')
    placement.shuffle(peers)
    caps = [f"k{i:03}" for i in range(n)]
    services = {}
    for level, members in enumerate(levels):
        pool = peers[level % 2::2] if replicas == 1 and depth else peers
        for i in members:
            deps = [caps[j] for j in children[i]]
            services[caps[i]] = dict(requires=deps, providers=placement.sample(pool, replicas))
    return dict(mode="services", nodes=size, seed=settings["seed"], tps=settings["tps"],
                seconds=settings["seconds"], services=services,
                demand=node_demand(settings, nodes, caps))
