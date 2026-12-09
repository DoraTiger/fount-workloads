"""Expand named services, provider selections and root demand into node events."""
from itertools import combinations
import random

from .freeze import freeze
from .freeze_network import freeze as freeze_network


def select_nodes(selection, population, seed):
    if isinstance(selection, list):
        pool = selection
        count = len(pool)
    elif isinstance(selection, dict) and set(selection) in ({"count"}, {"count", "pool"}):
        pool = selection.get("pool", population)
        count = selection["count"]
    else:
        raise ValueError("node selection requires a list or a count with an optional pool")
    if not isinstance(pool, list) or any(node not in population for node in pool) or len(set(pool)) != len(pool):
        raise ValueError("selection pool requires distinct known nodes")
    if type(count) is not int or not 1 <= count <= len(pool):
        raise ValueError("selection count must be between one and the pool size")
    if isinstance(selection, list):
        return pool
    return random.Random(seed).sample(pool, count)


def build_services(settings):
    size = settings["nodes"]
    if type(size) is int and size > 0:
        names = [f"p{i:03}" for i in range(size)]
    elif isinstance(size, list) and size and all(isinstance(n, str) and n for n in size) and len(set(size)) == len(size):
        names = size
    else:
        raise ValueError("nodes must be a positive count or a list of distinct node names")
    definitions = settings["services"]
    demand = settings["demand"]
    if not isinstance(definitions, dict) or not definitions:
        raise ValueError("services requires a mapping of capability names to definitions")
    if not isinstance(demand, list) or not demand:
        raise ValueError("demand requires a list of caller schedules")
    events = {n: [] for n in names}
    dependencies, owners, loadings = {}, {}, {}
    seed = settings["seed"]
    for cap, service in definitions.items():
        if not isinstance(cap, str) or not cap or not isinstance(service, dict) or "providers" not in service or set(service) - {"providers", "requires", "loading", "quality_bp"}:
            raise ValueError(f"invalid service definition: {cap}")
        dep = service.get("requires")
        dependencies[cap] = dep
        owners[cap] = select_nodes(service["providers"], names, f"{seed}/providers/{cap}")
        loadings[cap] = service.get("loading", settings["market"]["loading"])
        for owner in owners[cap]:
            event = dict(kind="publish", capability=cap, at_ns=0, version=f"{owner}.{cap}.1")
            if "quality_bp" in service:
                event["quality_bp"] = service["quality_bp"]
            events[owner].append(event)

    tps, seconds = settings["tps"], settings["seconds"]
    if any(type(n) is not int or n <= 0 for n in (tps, seconds)):
        raise ValueError("tps and seconds must be positive integers")
    for index, stream in enumerate(demand):
        if not isinstance(stream, dict) or set(stream) != {"callers", "cycle"}:
            raise ValueError("each demand schedule requires callers and cycle")
        cycle = stream["cycle"]
        if not isinstance(cycle, list) or not cycle or any(c not in definitions for c in cycle):
            raise ValueError("demand cycle requires known capability names")
        for caller in select_nodes(stream["callers"], names, f"{seed}/callers/{index}"):
            if events[caller] and events[caller][-1]["kind"] == "request":
                raise ValueError(f"{caller} has overlapping demand schedules")
            for i in range(tps * seconds):
                events[caller].append(dict(kind="request", capability=cycle[i % len(cycle)], id=f"{caller}.load.{i}"))
    profile = settings["market"]
    corpus = freeze(dict(seed=seed, nodes=events, capabilities=dependencies,
                         quality=dict(mean_bp=profile["mean_bp"], scale_bp=profile["scale_bp"], loadings=loadings)))
    recipe = settings["network"]
    topology = recipe["topology"]
    if topology.get("layout") == "complete" and set(topology) == {"seed", "layout"}:
        recipe = dict(recipe, topology=dict(seed=topology["seed"], edges=list(combinations(names, 2))))
    network = freeze_network(corpus, recipe)
    return corpus, network
