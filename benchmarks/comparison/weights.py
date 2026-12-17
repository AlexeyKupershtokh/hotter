"""Shared hit-rate aggregation for the site and standalone comparison."""

from decimal import Decimal
from fractions import Fraction

# Group runs of the same workload, independent of the recorded cache results.
# A phase-changing workload (Mixed) is distinct from its isolated phases.
FAMILIES = {
    "Zipf": ("zipf",),
    "Web search": ("s3",),
    "ERP database": ("ds1",),
    "Windows NT workstations": ("p3", "p8"),
    "Glimpse": ("gli",),
    "CODASYL transactions": ("oltp",),
    "Scarab Research": ("scarab",),
    "Mixed workload": ("mixed",),
    "Alibaba block storage": ("ali119",),
    "Tencent block storage": ("tx10011",),
    "CloudPhysics": ("cloud87", "cloud"),
    "Twitter cache clusters": ("tw1", "tw10", "twitter"),
    "Meta CDN": ("metacdn", "rnha"),
    "Meta KV": ("metakv", "kv24"),
    "Meta Storage": ("meta", "meta2", "meta3"),
    "MSR project directories": ("proj0", "proj1"),
    "MSR print server": ("prn", "prn1"),
    "MSR hardware monitoring": ("hm",),
    "MSR web proxy": ("msrproxy",),
    "MSR home directories": ("msrusr",),
    "Wikimedia CDN": ("wiki", "wikiu", "wiki16"),
    "Tencent Photo": ("photo", "photo2"),
    "Corda": ("corda",),
    "LIRS LOOP": ("loop",),
    "ThinkAhead": ("think1", "think2", "think3"),
}

FAMILY = {t: name for name, members in FAMILIES.items() for t in members}
WEIGHT = {t: Fraction(1, len(FAMILIES[name])) for t, name in FAMILY.items()}


def validate_families(grid):
    if set(grid) != FAMILY.keys():
        raise ValueError(f"Unmatched trace IDs: {set(grid) ^ FAMILY.keys()}")
    if any(not members for members in FAMILIES.values()) or sum(
        map(len, FAMILIES.values())
    ) != len(FAMILY):
        raise ValueError("Each family must be nonempty and each trace assigned once")


def weighted_fraction(traces, fraction):
    """Average per-trace fractions, keeping the global trace weights in subsets."""
    numerator = denominator = Fraction()
    for t in traces:
        numerator += WEIGHT[t] * fraction(t)
        denominator += WEIGHT[t]
    return numerator / denominator


def percent(fraction):
    rate = 100 * fraction
    return Decimal(rate.numerator) / Decimal(rate.denominator)


def weighted_percent(traces, fraction):
    return percent(weighted_fraction(traces, fraction))


def hit_fraction(traces, policy, grid, counts):
    def trace_rate(t):
        caps = grid[t]["caps"]
        hits = sum(counts[t, c, policy] for c in caps)
        return Fraction(hits, len(caps) * grid[t]["requests"])

    return weighted_fraction(traces, trace_rate)


def hit_rate(traces, policy, grid, counts):
    return percent(hit_fraction(traces, policy, grid, counts))


def row_heat(gaps):
    """Return competition rank and a row-local score from 0 (worst) to 1 (best)."""
    best, worst = min(gaps.values()), max(gaps.values())
    if best == worst:
        return dict.fromkeys(gaps, (1, Fraction(1, 2)))

    # Use the midpoint of tied ranks for color. Keep the distance component
    # so equal changes in rank need not imply equal changes in performance.
    result = {}
    for policy, gap in gaps.items():
        better = sum(other < gap for other in gaps.values())
        worse = sum(other > gap for other in gaps.values())
        rank_score = (1 + Fraction(worse - better, len(gaps) - 1)) / 2
        distance_score = (worst - gap) / (worst - best)
        result[policy] = (better + 1, (7 * rank_score + 3 * distance_score) / 10)
    return result
