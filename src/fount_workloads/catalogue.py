"""Build node requests and versioned supply from a service catalogue."""
from collections import defaultdict
from graphlib import TopologicalSorter
from heapq import merge
import math
import random

from .freeze import freeze, node_qualities
from .freeze_network import adjacency, freeze as freeze_network, role_members
from .market_changes import SECOND, availability, market_phases, quality_steps, quantity, restrict_requests
from .placement import place_offers


def service_paths(services):
    dependencies = {cap: [s["requires"]] if "requires" in s else [] for cap, s in services.items()}
    if any(dep not in services for values in dependencies.values() for dep in values):
        raise ValueError("a dependency is missing from the catalogue")
    paths = {}
    for cap in TopologicalSorter(dependencies).static_order():
        deps = dependencies[cap]
        paths[cap] = [*deps, *paths[deps[0]]] if deps else []
    return paths


def entry_weights(paths, demand):
    components = {dep for path in paths.values() for dep in path}
    entries = sorted(set(paths) - components)
    weights = demand.get("entry_weights", {})
    if not entries or set(weights) - set(entries) or any(not math.isfinite(w) or w <= 0 for w in weights.values()):
        raise ValueError("entry_weights must name catalogue entry points and have positive finite weights")
    return {c: weights.get(c, 1) for c in entries}


def draw_requests(caller, paths, cfg):
    demand = cfg["demand"]
    component, standalone = demand["component_share"], demand["standalone_share"]
    if min(component, standalone) < 0 or component + standalone > 1:
        raise ValueError("invalid root request shares")
    rng = random.Random(f'{cfg["seed"]}/demand/{caller}')
    weights = entry_weights(paths, demand)
    entries = list(weights)
    count = rng.randint(1, min(len(entries), demand["max_interests"]))
    if any(w != 1 for w in weights.values()):
        interests = sorted(entries, key=lambda cap: rng.expovariate(weights[cap]))[:count]
    else:
        interests = rng.sample(entries, count)
    menu = {cap for entry in interests for cap in [entry, *paths[entry]]}
    leaves = {cap for cap, path in paths.items() if not path}
    independent = rng.choice(sorted(leaves - menu or leaves))
    menu.add(independent)
    # Sessions change what the caller currently needs. The runtime sees only
    # the resulting root capabilities and sets the pace of each caller.
    requests = []
    end_of_session = 0
    rate = 1 / (cfg["tps"] * demand["mean_session_seconds"])
    for slot in range(cfg["tps"] * cfg["seconds"]):
        if slot == end_of_session:
            active = rng.choice(interests)
            end_of_session += max(1, math.ceil(rng.expovariate(rate)))
        draw = rng.random()
        if draw < standalone:
            target = independent
        elif draw < standalone + component and paths[active]:
            target = rng.choice(paths[active])
        else:
            target = active
        requests.append(dict(kind="request", capability=target, id=f"{caller}.load.{slot}"))
    return menu, requests


def root_weights(paths, demand):
    """Relative root weights when an original target is no longer requested or live."""
    component, standalone = demand["component_share"], demand["standalone_share"]
    weights = dict.fromkeys(paths, 0.0)
    prior = entry_weights(paths, demand)
    total = sum(prior.values())
    for c in prior:
        mass = prior[c] / total
        path = paths[c]
        weights[c] += mass * (1 - standalone - (component if path else 0))
        for dep in path:
            weights[dep] += mass * component / len(path)
    leaves = [c for c in paths if not paths[c]]
    for c in leaves:
        weights[c] += standalone / len(leaves)
    return weights


def demand_catalogue(paths, cfg):
    demand = cfg["demand"]
    if "targets" not in demand:
        return paths, cfg
    targets = set(demand["targets"])
    relevant = {c for c, path in paths.items() if c in targets or targets.intersection(path)}
    relevant.update(dep for c in list(relevant) for dep in paths[c])
    selected = {c: path for c, path in paths.items() if c in relevant}
    weights = entry_weights(paths, demand)
    return selected, dict(cfg, demand=dict(demand, entry_weights={c: w for c, w in weights.items() if c in relevant}))


def mirrored_qualities(values):
    """Each tie receives the mean of the initial qualities at the opposite ranks."""
    ordered = sorted(values)
    opposite = defaultdict(list)
    for quality, other in zip(ordered, reversed(ordered)):
        opposite[quality].append(other)
    return {quality: round(sum(group) / len(group)) for quality, group in opposite.items()}


def supply_events(owner, cap, spans, base_quality, cfg, amplitude, mirror):
    policy = cfg["versions"]
    interval = policy["mean_interval_seconds"]
    overlap = round(policy["overlap_seconds"] * SECOND)
    horizon = cfg["seconds"] * SECOND
    # A private shock applies to all of this owner's versions of the capability.
    # Reserve room for both directions without changing its initial quality.
    low = min(amplitude, base_quality)
    high = 10000 - min(amplitude, 10000 - base_quality)
    number = 0
    for start, stop in spans:
        number += 1
        old = f"{owner}.{cap}.{number}"
        yield dict(kind="publish", capability=cap, version=old, at_ns=start)
        if interval:
            scope = f"{owner}/{cap}" if start == 0 else f"{owner}/{cap}/{start}"
            seed = cfg["seed"]
            timing = random.Random(f"{seed}/releases/{scope}")
            qualities = random.Random(f"{seed}/version-quality/{scope}")
            lineage = random.Random(f"{seed}/lineage/{scope}")
            elapsed = timing.expovariate(1 / interval)
            at = start + max(1, round(elapsed * SECOND))
            while at < (stop if stop is not None else horizon):
                number += 1
                new = f"{owner}.{cap}.{number}"
                quality = round(qualities.gauss(base_quality, policy["change_sd_bp"]))
                if mirror and number % 2 == 0:
                    # Preserve the original release's bounded quality perturbation.
                    quality = mirror[base_quality] + max(0, min(10000, quality)) - base_quality
                event = dict(kind="publish", capability=cap, version=new, at_ns=at,
                             quality_bp=max(low, min(high, quality)))
                if lineage.random() < policy["declared_share"]:
                    event["predecessor"] = old
                yield event
                retire = at + overlap
                yield dict(kind="withdraw", capability=cap, version=old,
                           at_ns=retire if stop is None else min(retire, stop))
                old = new
                elapsed += timing.expovariate(1 / interval)
                at = max(at + 1, start + round(elapsed * SECOND))
        if stop is not None:
            yield dict(kind="withdraw", capability=cap, version=old, at_ns=stop)


def resolve(cfg):
    versions = cfg["versions"]
    placement = cfg.get("placement", "coverage")
    if placement not in ("coverage", "fixed"):
        raise ValueError("placement must be coverage or fixed")
    ranking = versions.get("ranking", "original")
    if ranking not in ("original", "alternating"):
        raise ValueError("versions.ranking must be original or alternating")
    if not (cfg["nodes"] >= 2 and cfg["seconds"] > 0 and cfg["tps"] > 0
            and cfg["demand"]["max_interests"] >= 1 and cfg["demand"]["mean_session_seconds"] > 0
            and math.isfinite(versions["mean_interval_seconds"]) and versions["mean_interval_seconds"] >= 0
            and versions["overlap_seconds"] >= 0 and versions["change_sd_bp"] >= 0
            and 0 <= versions["declared_share"] <= 1):
        raise ValueError("invalid population, demand duration or version schedule")
    nodes = [f"p{i:03}" for i in range(cfg["nodes"])]
    policy = dict(cfg["malicious"])
    members = role_members(nodes, policy)
    if members and "nodes" not in policy:
        policy.pop("share_bp", None)
        policy["nodes"] = members
    services = cfg["services"]
    paths = service_paths(services)
    seed = cfg["seed"]
    topology_seed = f"{seed}/contacts"
    empty = {"nodes": {node: {"events": []} for node in nodes}, "dependencies": {}}
    contacts = adjacency(empty, dict(seed=topology_seed, **cfg["topology"]))
    supply, eligibility = market_phases(cfg, paths)
    demand_paths, demand_cfg = demand_catalogue(paths, cfg)
    weights = root_weights(demand_paths, demand_cfg["demand"])
    requests = {}
    menus = {} if placement == "coverage" else None
    for node in nodes:
        menu, requests[node] = draw_requests(node, demand_paths, demand_cfg)
        restrict_requests(requests[node], menu, eligibility, weights, cfg, node)
        if menus is not None:
            menus[node] = menu | {e["capability"] for e in requests[node]}

    offers = place_offers(services, contacts, seed, menus=menus, paths=paths)
    spans = availability(supply)
    realized = [c for c in offers if c in spans] if menus is not None else sorted(spans)
    profile = cfg["quality"]
    model = dict(mean_bp=profile["mean_bp"], scale_bp=profile["scale_bp"],
                 loadings={c: services[c].get("loading", profile["loading"]) for c in realized})
    by_owner = defaultdict(list)
    for c in realized:
        for n in offers[c]:
            by_owner[n].append(c)
    initial = {n: node_qualities(seed, model, n, by_owner[n])[1] for n in nodes}
    mirrors = {}
    if ranking == "alternating":
        mirrors = {c: mirrored_qualities(initial[n][c] for n in offers[c]) for c in realized}
    shocks = quality_steps(cfg, supply, offers, initial)
    shock_rule = cfg.get("changes", {}).get("quality", {})
    population = sum(map(len, offers.values()))
    amplitude = shock_rule.get("delta_bp", 0) if quantity(shock_rule.get("amount", 0), population) else 0
    streams = {}
    for n in nodes:
        events = [event for c in by_owner[n]
                  for event in supply_events(n, c, spans[c], initial[n][c], cfg, amplitude, mirrors.get(c))]
        # Keep dependent-first initial publications in coverage mode.
        events.sort(key=lambda e: (e["at_ns"], e["kind"] != "publish",
                                   "" if menus is not None and e["at_ns"] == 0 else e["version"]))
        lifecycle = ((e["at_ns"], e) for e in events)
        demand = ((slot * SECOND // cfg["tps"], e) for slot, e in enumerate(requests[n]))
        streams[n] = [e for _, e in merge(lifecycle, demand, key=lambda item: item[0])]
    spec = dict(seed=seed, capabilities={c: services[c].get("requires") for c in realized},
                contracts={c: services[c].get("contract", c) for c in realized}, quality=model, nodes=streams)
    if shocks:
        spec["quality_changes"] = shocks
    edges = [[a, b] for a in nodes for b in contacts[a] if a < b]
    return dict(mode="explicit", corpus=spec, network=dict(
        topology=dict(seed=topology_seed, edges=edges), malicious=policy))


def resize_market(cfg, nodes):
    """Scale contact and supplier counts at fixed catalogue and per-node load."""
    if nodes < 2:
        raise ValueError("a service market requires at least two nodes")
    factor = nodes / cfg["nodes"]
    topology = dict(cfg["topology"])
    if "edge_count" in topology:
        topology["edge_count"] = max(nodes - 1, min(nodes * (nodes - 1) // 2, round(topology["edge_count"] * factor)))
    services = {cap: dict(s, providers=max(1, min(nodes, round(s["providers"] * factor))))
                for cap, s in cfg["services"].items()}
    return dict(cfg, nodes=nodes, services=services, topology=topology)


def build_catalogue(settings):
    recipe = resolve(settings)
    corpus = freeze(recipe["corpus"])
    return corpus, freeze_network(corpus, recipe["network"])
