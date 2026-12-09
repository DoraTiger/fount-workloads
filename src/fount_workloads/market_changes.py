"""Schedule changes to catalogue supply, root demand and private execution quality."""
from collections import defaultdict
from fractions import Fraction
from itertools import accumulate
from math import inf
import random


SECOND = 1_000_000_000


def quantity(value, population):
    if type(value) is int and value >= 0:
        return min(value, population)
    if isinstance(value, str) and value.endswith("%"):
        fraction = Fraction(value[:-1]) / 100
        if 0 <= fraction <= 1:
            return int(fraction * population)
    raise ValueError(f"expected a nonnegative count or a percentage in [0%,100%], got {value!r}")


def change_members(active, dormant, dependencies, add, remove, rng, keep=frozenset()):
    if not (add or remove):
        return active
    if not any(dependencies.values()):
        started = rng.sample(sorted(dormant), add)
        stopped = rng.sample(sorted(active), remove)
        return active.difference(stopped).union(started)

    # Choose starts and stops jointly. Starting a parent may protect a child
    # that would otherwise be eligible to retire in the same period.
    from scipy.optimize import Bounds, LinearConstraint, milp
    from scipy.sparse import coo_matrix
    names = sorted(dependencies)
    indices = {c: i for i, c in enumerate(names)}
    rows = [int(c not in active) for c in names]
    cols = list(range(len(names)))
    values = [1] * len(names)
    lower = [len(active) - remove, add]
    upper = lower.copy()
    for parent in names:
        for child in sorted(dependencies[parent]):
            rows.extend([len(lower)] * 2)
            cols.extend([indices[parent], indices[child]])
            values.extend([1, -1])
            lower.append(-inf)
            upper.append(0)
    matrix = coo_matrix((values, (rows, cols)), shape=(len(lower), len(names))).tocsc()
    eligible = active | dormant
    bounds = Bounds(0, [int(c in eligible) for c in names])
    priority = [rng.random() - (len(names) + 1 if c in keep else 0) for c in names]
    result = milp(priority, integrality=1, bounds=bounds,
                  constraints=LinearConstraint(matrix, lower, upper))
    if not result.success:
        raise ValueError(f"cannot start {add} and retire {remove} types with the current dependencies")
    return {c for c, value in zip(names, result.x) if value > 0.5}


def active_sets(cfg, name, dependencies):
    """Return the active set at time zero and each change boundary."""
    rule = cfg.get("changes", {}).get(name, {})
    universe = set(dependencies)
    if not rule:
        return {0: universe}
    period = rule["period_seconds"]
    if type(period) is not int or period < 1 or set(rule) - {"period_seconds", "reserve", "add", "remove"}:
        raise ValueError(f"invalid {name} change schedule")
    rng = random.Random(f'{cfg["seed"]}/changes/{name}')
    active = change_members(universe, set(), dependencies, 0, quantity(rule.get("reserve", 0), len(universe)), rng)
    schedule = {0: active}
    unused = universe - active
    permanent = name == "capabilities"
    for second in range(period, cfg["seconds"], period):
        dormant = unused if permanent else universe - active
        add = quantity(rule.get("add", 0), len(dormant))
        remove = quantity(rule.get("remove", 0), len(active))
        # Prefer keeping dependencies of the remaining reserve when the
        # requested exchange admits several valid choices.
        keep = {d for c in dormant for d in dependencies[c] if d in active} if permanent and add else set()
        updated = change_members(active, dormant, dependencies, add, remove, rng, keep)
        if active != updated:
            schedule[second] = updated
            if permanent:
                unused.difference_update(updated - active)
            active = updated
    return schedule


def market_phases(cfg, paths):
    changes = cfg.get("changes", {})
    if set(changes) - {"capabilities", "demand", "quality"}:
        raise ValueError("unknown catalogue change schedule")
    targets = set(cfg["demand"].get("targets", paths))
    if not targets or not targets <= paths.keys():
        raise ValueError("demand.targets must contain existing capability names")
    supply = active_sets(cfg, "capabilities", {c: set(path[:1]) for c, path in paths.items()})
    demand = active_sets(cfg, "demand", {c: set() for c in targets})
    eligible = {}
    for second in sorted(supply.keys() | demand.keys()):
        if second in supply:
            live = supply[second]
        if second in demand:
            requested = demand[second]
        allowed = live & requested
        if not allowed:
            raise ValueError(f"no active root target at {second}s for the configured positive TPS")
        eligible[second] = allowed
    return supply, eligible


def availability(supply):
    """Half-open lifetimes in nanoseconds. The last active spell stays open."""
    spans = defaultdict(list)
    previous = set()
    for second, live in supply.items():
        for c in live - previous:
            spans[c].append((second * SECOND, None))
        for c in previous - live:
            start, _ = spans[c][-1]
            spans[c][-1] = start, second * SECOND
        previous = live
    return spans


def restrict_requests(requests, menu, eligibility, weights, cfg, node):
    ends = [*list(eligibility)[1:], cfg["seconds"]]
    for (second, allowed), end in zip(eligibility.items(), ends):
        if allowed == weights.keys():
            continue
        start = second * cfg["tps"]
        possible = {c for c in allowed if weights[c] > 0}
        if not possible:
            raise ValueError(f"no active root target with positive demand weight at {second}s")
        choices = sorted((possible & menu) or possible)
        cumulative = list(accumulate(weights[c] for c in choices))
        rng = random.Random(f'{cfg["seed"]}/change-target/{node}/{second}')
        for index in range(start, end * cfg["tps"]):
            e = requests[index]
            if e["capability"] not in allowed:
                e["capability"] = rng.choices(choices, cum_weights=cumulative)[0]


def quality_steps(cfg, supply, offers, initial):
    rule = cfg.get("changes", {}).get("quality")
    steps = defaultdict(list)
    if not rule:
        return steps
    period, amplitude = rule["period_seconds"], rule["delta_bp"]
    if (type(period) is not int or period <= 0 or type(amplitude) is not int or not 0 < amplitude <= 10000
            or set(rule) != {"period_seconds", "amount", "delta_bp"}):
        raise ValueError("quality changes require period_seconds, amount and a positive delta_bp up to 10000")
    quantity(rule["amount"], 0)
    rng = random.Random(f'{cfg["seed"]}/changes/quality')
    directions = random.Random(f'{cfg["seed"]}/changes/quality-direction')
    previous = {}
    boundaries = iter(supply.items())
    boundary = next(boundaries, None)
    for second in range(period, cfg["seconds"], period):
        while boundary and boundary[0] <= second:
            live = boundary[1]
            boundary = next(boundaries, None)
        pool = [(n, c) for c in sorted(live) for n in offers[c]]
        by_owner = defaultdict(dict)
        for node, cap in rng.sample(pool, quantity(rule["amount"], len(pool))):
            base = initial[node][cap]
            options = [-min(base, amplitude), min(10000 - base, amplitude)]
            choices = [v for v in options if v != previous.get((node, cap), 0)]
            delta = directions.choice(choices)
            by_owner[node][cap] = delta
            previous[node, cap] = delta
        for node, deltas in by_owner.items():
            steps[node].append(dict(at_ns=second * SECOND, delta_bp=deltas))
    return dict(steps)
