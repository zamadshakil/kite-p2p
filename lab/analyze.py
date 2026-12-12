"""Compute the Kite evidence tables from the raw CSVs using only Python 3."""

import csv
import sys
import json
import math
import statistics as st
import random
from pathlib import Path

root = (
    Path(sys.argv[1])
    if len(sys.argv) > 1
    else Path(__file__).resolve().parents[1] / "results" / "baseline"
)


def read(name):
    with (root / name).open(encoding="utf-8") as file:
        return list(csv.DictReader(file))


ts = read("latency.csv")
ls = read("interruption.csv")
median = st.median


def pct(data, p):
    return sorted(data)[math.ceil(p * len(data)) - 1]


def r(n):
    return round(n, 4) if n is not None else None


def tag(t):
    if t["mode"] == "Kite":
        return "Kite preview" if t["record_type"] == "1" else "Kite commit"
    return t["mode"]


def ms(t, k):
    a = [int(x[k]) / 1000 for x in t if int(x[k]) >= 0]
    return r(median(a)) if a else None


def boot(d):
    rng = random.Random(311)
    samples = [median(rng.choices(d, k=len(d))) for _ in range(10000)]
    return [r(pct(samples, x)) for x in (0.025, 0.975)]


output = {
    "cold_n": 0,
    "warm_n": 0,
    "runs": len(ls),
    "latency": [],
    "loss": [],
    "paired": [],
}
assert len(ts) == 12 * 7 * 81 * 2 and len(ls) == 12 * 9 * 2
for size in (64, 768):
    for mode in sorted(set(tag(t) for t in ts)):
        group = [
            t for t in ts if int(t["wire_record_bytes"]) == size and tag(t) == mode
        ]
        cold = [t for t in group if t["phase"] == "cold"]
        a = [int(t["elapsed_ns"]) / 1e6 for t in cold]
        b = [int(t["elapsed_ns"]) / 1000 for t in group if t["phase"] == "warm"]
        assert len(a) == 12 and len(b) == 960 and min(a) > 0 and min(b) > 0
        rounds = [
            median(
                [
                    int(t["elapsed_ns"]) / 1000
                    for t in group
                    if int(t["round"]) == i and t["phase"] == "warm"
                ]
            )
            for i in range(1, 13)
        ]
        sizes = [
            int(t["cold_udp_payload_bytes"])
            for t in cold
            if int(t["cold_udp_payload_bytes"]) >= 0
        ]
        output["cold_n"] += len(a)
        output["warm_n"] += len(b)
        output["latency"].append(
            dict(
                size=size,
                path=mode,
                cold_ms=r(median(a)),
                bytes=median(sizes) if sizes else None,
                warm_us=r(median(b)),
                p95_us=r(pct(b, 0.95)),
                round_min=r(min(rounds)),
                round_max=r(max(rounds)),
            )
        )
for lag in (0, 10):
    paired = {}
    for mode in sorted({t["mode"] for t in ls}):
        g = sorted(
            [x for x in ls if int(x["delay_each_way_ms"]) == lag and x["mode"] == mode],
            key=lambda x: int(x["round"]),
        )
        assert len(g) == 12 and [int(t["round"]) for t in g] == list(range(1, 13))
        assert all(
            (int(x["release_seen_us"]) >= 0) == (x["last_confirmed"] == "20") for x in g
        )
        output["loss"].append(
            dict(
                lag=lag,
                path=mode,
                fresh_ms=ms(g, "first_post_gap_us"),
                fresh_seen=sum(int(x["first_post_gap_us"]) >= 0 for x in g),
                moves=median([int(x["moves_shown_before_release"]) for x in g]),
                aged=sum(int(x["aged_moves"]) for x in g),
                release_ms=ms(g, "release_seen_us"),
                success=sum(x["last_confirmed"] == "20" for x in g),
                gaps=sum(int(x["terminal_udp_drops"]) > 0 for x in g),
            )
        )
        paired[mode] = g
    for field in ("first_post_gap_us", "release_seen_us"):
        d = [
            (int(b[field]) - int(a[field])) / 1000
            for a, b in zip(paired["Kite"], paired["QUIC stream"])
            if int(b[field]) >= 0 and int(a[field]) >= 0
        ]
        if d:
            output["paired"].append(
                dict(
                    lag=lag,
                    metric=field,
                    comparison="QUIC stream minus Kite in ms",
                    n=len(d),
                    wins=sum(x > 0 for x in d),
                    median=r(median(d)),
                    bootstrap95=boot(d),
                )
            )
(root / "summary.json").write_text(
    json.dumps(output, indent=2) + "\n", encoding="utf-8"
)
print("cold, warm, trials:", output["cold_n"], output["warm_n"], output["runs"])
for k in ("latency", "loss", "paired"):
    print("  ".join(output[k][0]))
    for row in output[k]:
        print("  ".join(map(str, row.values())))
