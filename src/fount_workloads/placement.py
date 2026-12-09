"""Place catalogue offers on a frozen contact graph."""
from collections import Counter, defaultdict
from itertools import combinations, product
from math import inf
import random


def place_offers(services, contacts, seed, *, menus=None, paths=None):
    nodes = sorted(contacts)
    caps = sorted(services)
    families = defaultdict(list)
    sampled = {}
    consumers = defaultdict(set)
    if menus is not None:
        for node, menu in menus.items():
            for cap in menu:
                consumers[cap].add(node)
    # Place consumers first so an added offer also gets its own inputs.
    for cap in (reversed(paths) if menus is not None else caps):
        service = services[cap]
        count = service["providers"]
        if type(count) is not int or not 1 <= count <= len(nodes):
            raise ValueError(f"{cap}.providers must be an integer between 1 and {len(nodes)}")
        family = service.get("contract", cap)
        families[family].append(cap)
        pool = random.Random(f"{seed}/supply/contract/{family}").sample(nodes, len(nodes))
        rng = random.Random(f"{seed}/supply/{cap}")
        owners = set(rng.sample(pool[:2 * count], count))
        if menus is not None:
            callers = sorted(consumers[cap])
            rng.shuffle(callers)
            for caller in callers:
                if owners.isdisjoint(contacts[caller]):
                    if not contacts[caller]:
                        raise ValueError(f"{caller} has no neighbor for {cap}")
                    owners.add(rng.choice(contacts[caller]))
            if paths[cap]:
                consumers[paths[cap][0]].update(owners)
        sampled[cap] = owners
    if menus is not None:
        return {cap: sorted(owners) for cap, owners in sampled.items()}
    dependencies = {c: s["requires"] for c, s in services.items() if "requires" in s}
    if all(not sampled[dep].isdisjoint(contacts[n]) for c, dep in dependencies.items() for n in sampled[c]):
        return {c: sorted(sampled[c]) for c in caps}

    from scipy.optimize import Bounds, LinearConstraint, milp
    from scipy.sparse import coo_matrix

    pairs = [pair for group in families.values() for pair in combinations(group, 2)]
    # A column (cap, node) denotes an offer. A pair column denotes the
    # intersection of two same-contract offers on that node.
    order = random.Random(f"{seed}/placement").sample(nodes, len(nodes))
    columns = {key: i for i, key in enumerate(product([*caps, *pairs], order))}
    row, col, values, lower, upper = [], [], [], [], []

    def constrain(terms, lo, hi):
        for key, value in terms:
            row.append(len(lower))
            col.append(columns[key])
            values.append(value)
        lower.append(lo)
        upper.append(hi)

    for cap in caps:
        count = len(sampled[cap])
        constrain([((cap, n), 1) for n in order], count, count)
    for cap, dep in sorted(dependencies.items()):
        for n in order:
            terms = [((dep, p), -1) for p in contacts[n]]
            constrain([((cap, n), 1), *terms], -inf, 0)
    required_rows, required_terms = len(lower), len(values)
    for a, b in pairs:
        for n in order:
            both = ((a, b), n)
            constrain([(both, 1), ((a, n), -1)], -inf, 0)
            constrain([(both, 1), ((b, n), -1)], -inf, 0)
            constrain([((a, n), 1), ((b, n), 1), (both, -1)], -inf, 1)
        common = len(sampled[a] & sampled[b])
        constrain([(((a, b), n), 1) for n in order], common, common)

    def solve(cost=None):
        options = {}
        if cost is None:
            cost = [0] * len(columns)
            constraint_count, term_count = len(lower), len(values)
        else:
            constraint_count, term_count = required_rows, required_terms
            options["mip_rel_gap"] = 0
        coefficients = (values[:term_count], (row[:term_count], col[:term_count]))
        matrix = coo_matrix(coefficients, shape=(constraint_count, len(cost))).tocsc()
        return milp(cost, integrality=1, bounds=Bounds(0, 1),
                    constraints=LinearConstraint(matrix, lower[:constraint_count], upper[:constraint_count]),
                    options=options)

    slots = Counter(n for owners in sampled.values() for n in owners)
    for n in order:
        constrain([((c, n), 1) for c in caps], slots[n], slots[n])
    result = solve()
    if result.status == 2:  # The predetermined sizes cannot stay at these exact nodes.
        tiers = Counter(slots[n] for n in order)
        for i, n in enumerate(order, len(lower) - len(order)):
            lower[i] = upper[i] = 0
            for size in sorted(tiers):
                columns[size, n] = len(columns)
                row.append(i)
                col.append(columns[size, n])
                values.append(-size)
            constrain([((size, n), 1) for size in sorted(tiers)], 1, 1)
        for size, count in sorted(tiers.items()):
            constrain([((size, n), 1) for n in order], count, count)
        result = solve()
    if result.status == 2:
        # Only the catalogue counts and dependency edges are specified by the
        # recipe. If its random portfolio draw conflicts with them, move the
        # fewest offers necessary to realize that recipe.
        result = solve([int(n not in sampled[c]) for c in caps for n in order])
    if not result.success:
        raise ValueError(f"infeasible or unresolved catalogue placement under the fixed budgets and dependencies: {result.message}")
    return {c: [n for n in nodes if result.x[columns[c, n]] > 0.5] for c in caps}
