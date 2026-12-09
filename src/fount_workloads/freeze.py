"""Freeze a portable corpus of external events and nominal capability qualities."""
import hashlib
import json
import math
from graphlib import TopologicalSorter
from statistics import NormalDist


def node_qualities(seed, model, owner, capabilities):
    def factor(*key):
        raw = json.dumps([seed, *key], separators=(",", ":")).encode()
        bits = int.from_bytes(hashlib.sha256(raw).digest()[:6], "big")
        return NormalDist().inv_cdf((bits + .5) / 2**48)

    def quality(z):
        return max(0, min(10000, round(model["mean_bp"] + model["scale_bp"] * z)))

    shared = factor(owner, "base")
    local = {}
    for cap in capabilities:
        w = model["loadings"][cap]
        local[cap] = quality(w * shared + math.sqrt(1-w*w) * factor(owner, "residual", cap))
    return quality(shared), local


def freeze(spec):
    seed = spec["seed"]
    caps = spec["capabilities"]
    nodes = spec["nodes"]
    if not all(isinstance(value, dict) for value in (caps, nodes, spec["quality"])):
        raise ValueError("capabilities, nodes and quality must be mappings")
    if set(spec) - {"seed", "capabilities", "nodes", "quality", "contracts", "quality_changes"}:
        raise ValueError("unknown corpus setting")
    if set(spec["quality"]) != {"mean_bp", "scale_bp", "loadings"}:
        raise ValueError("quality requires mean_bp, scale_bp and loadings")
    published = set()
    requests = set()
    versions = set()
    frozen = {}
    graph = {}
    for cap, dep in caps.items():
        targets = dep if isinstance(dep, list) else ([] if dep is None else [dep])
        if any(not isinstance(target, str) or target not in caps for target in targets) or len(set(targets)) != len(targets):
            raise ValueError(f"undefined or duplicate dependency of {cap}")
        graph[cap] = targets
    try:
        TopologicalSorter(graph).prepare()
    except ValueError as err:
        raise ValueError("cyclic capability dependencies") from err
    branching = any(len(targets) > 1 for targets in graph.values())
    dependencies = graph if branching else {c: next(iter(v), None) for c, v in graph.items()}
    mean, scale = spec["quality"]["mean_bp"], spec["quality"]["scale_bp"]
    loads = spec["quality"]["loadings"]
    if type(mean) is not int or type(scale) is not int or not isinstance(loads, dict) or not nodes or not caps or set(loads) != set(caps) or scale < 0 or not 0 <= mean <= 10000:
        raise ValueError("invalid capability quality model")

    for cap, w in loads.items():
        if type(w) not in (int, float) or not -1 <= w <= 1:
            raise ValueError(f"invalid loading for {cap}")
    schedules = spec.get("quality_changes", {})
    if not schedules.keys() <= nodes.keys():
        raise ValueError("quality change for an unknown node")
    for owner, events in nodes.items():
        events = [dict(event) for event in events]
        offered = dict.fromkeys(e["capability"] for e in events if e["kind"] == "publish" and e["capability"] in caps)
        base, local = node_qualities(seed, spec["quality"], owner, offered)
        supplies = {}
        starts = {}
        for event in events:
            kind, cap = event["kind"], event["capability"]
            if cap not in caps:
                raise ValueError(f"unknown capability {cap}")
            if kind == "request":
                ident = event["id"]
                if not ident or ident in requests or set(event) != {"kind", "capability", "id"}:
                    raise ValueError(f"invalid request {ident}")
                requests.add(ident)
                continue
            ver, at = event["version"], event["at_ns"]
            fields = {"kind", "capability", "version", "at_ns"}
            if kind == "publish":
                fields.update(("quality_bp", "predecessor"))
            if not ver or type(at) is not int or at < 0 or set(event) - fields:
                raise ValueError(f"invalid supply event {event}")
            if kind == "withdraw":
                if ver not in supplies or supplies.pop(ver) != cap or at <= starts[ver][1]:
                    raise ValueError(f"invalid withdrawal of {ver}")
                continue
            if kind != "publish" or ver in versions:
                raise ValueError(f"invalid publication {ver}")
            if "predecessor" in event:
                prior = event["predecessor"]
                if prior not in starts or starts[prior][0] != cap or starts[prior][1] >= at:
                    raise ValueError(f"invalid predecessor for {ver}")
            versions.add(ver)
            supplies[ver] = cap
            starts[ver] = (cap, at)
            published.add(cap)
            bp = event.setdefault("quality_bp", local[cap])
            if type(bp) != int or not 0 <= bp <= 10000:
                raise ValueError(f"invalid version quality for {ver}")
        frozen[owner] = {"base_bp": base, "quality_bp": local, "events": events}
        if steps := schedules.get(owner):
            ranges = {c: [10000, 0] for c in offered}
            for e in events:
                if e["kind"] == "publish":
                    bounds = ranges[e["capability"]]
                    bounds[0] = min(bounds[0], e["quality_bp"])
                    bounds[1] = max(bounds[1], e["quality_bp"])
            previous = 0
            for step in steps:
                at, deltas = step["at_ns"], step["delta_bp"]
                if type(at) is not int or at <= previous or not deltas:
                    raise ValueError(f"invalid quality change time for {owner}")
                for c, delta in deltas.items():
                    if c not in ranges or type(delta) is not int or not -ranges[c][0] <= delta <= 10000-ranges[c][1]:
                        raise ValueError(f"invalid quality change for {owner}/{c}")
                previous = at
            frozen[owner]["quality_changes"] = steps
    if published != set(caps) or not requests:
        raise ValueError("expected providers for all capabilities and at least one demand")
    result = {"schema": "peer-events.v2" if branching else "peer-events.v1", "seed": seed, "dependencies": dependencies,
            "quality_model": spec["quality"], "nodes": frozen}
    if "contracts" in spec:
        result["contracts"] = spec["contracts"]
    return result
