"""Audit the matched trials and regenerate the comparisons using the standard library."""
from collections import Counter
import csv
from math import ceil
from pathlib import Path
import random
from statistics import median

base = Path(__file__).resolve().parents[1] / "results"
dest = base / "v03"
policies = ["Kite", "QUIC reset", "QUIC stream", "QUIC matched", "WG matched"]


def read(path):
    with path.open(newline="", encoding="ascii") as fp:
        return list(csv.DictReader(fp))


def percentile(values, p):
    return sorted(values)[ceil(p * len(values)) - 1]


def summarize(values):
    valid = [x for x in values if x >= 0]
    if not valid:
        return [0, "", ""]
    return [len(valid), median(valid)/1000, percentile(valid, 0.95)/1000]


def save(name, rows):
    with (dest / name).open("w", newline="", encoding="ascii") as fp:
        csv.writer(fp, lineterminator="\n").writerows(rows)


trace = read(dest / "wifi-https.csv")
assert len(trace) == 12 and all(r["status"] == "200" for r in trace)
# The input schedule used binary64 seconds and nearest microsecond.
delays = [int((float(r["connect_s"]) - float(r["dns_s"])) * 500000 + 0.5) for r in trace]
print("Median TCP connect interval after lookup (ms)", median(delays)/500)
table = [["host", "series", "mode", "trials", "met_deadline", "median_ms", "p95_ms",
          "fresh_available", "median_fresh_ms", "p95_fresh_ms", "extra_copies"]]
comparisons = [["host", "series", "control", "complete_pairs", "kite_faster", "equal",
                "median_kite_minus_control_ms", "bootstrap_low_ms", "bootstrap_high_ms"]]
held = [["host", "mode", "trials", "met_deadline", "median_ms", "p95_ms", "copies"]]
for host in ("linux", "windows"):
    source = "v02/hosted" if host == "linux" else "v02"
    later = [r for r in read(base / source / "recovery.csv") if r["lag_ms"] == "5"]
    assert len(later) == 200
    for mode in ["Kite", "Kite 0.1", *policies[2:]]:
        group = [r for r in later if r["mode"] == mode]
        expected = {(str(i), str(g)) for i in range(1, 9) for g in [15, 35, 60, 90, 140]}
        assert len(group) == 40 and {(r["pair"], r["gap_ms"]) for r in group} == expected
        held.append([host, mode, len(group), *summarize([int(r["applied_us"]) for r in group]),
                     sum(int(r["copies"]) for r in group)])
    rows = read(dest / (host + ".csv"))
    assert len(rows) == 320
    channels = read(dest / ("channels-" + host + ".csv"))
    assert len(channels) == 128
    for series in ("later", "trace-delay", "channels-later", "channels-trace-delay"):
        extra = series.startswith("channels-")
        modes = ["Kite", "WebRTC SCTP"] if extra else policies
        samples = [r for r in (channels if extra else rows)
                   if r["series"] == series.removeprefix("channels-")]
        keys = ([(i, 5000, g) for i in range(1, 9) for g in (15, 35, 60, 90, 140)]
                if series.endswith("later") else
                [(i, lag, g) for i, lag in enumerate(delays, 1) for g in (0, 75)])
        expected = Counter((i, lag, g, mode) for i, lag, g in keys for mode in modes)
        actual = Counter((int(r["pair"]), int(r["lag_us"]), int(r["gap_ms"]), r["mode"])
                         for r in samples)
        assert actual == expected
        times = {}
        for mode in modes:
            group = [r for r in samples if r["mode"] == mode]
            current = {(int(r["pair"]), int(r["lag_us"]), int(r["gap_ms"])): int(r["final_us"])
                       for r in group}
            times[mode] = current
            assert all(-1 <= x <= 450000 for x in current.values())
            assert all(0 <= int(r["repairs"]) <= 3 and int(r["primer_rtt_ns"]) > 0 for r in group)
            table.append([host, series, mode, len(group), *summarize(current.values()),
                          *summarize([int(r["fresh_us"]) for r in group]),
                          sum(int(r["repairs"]) for r in group)])
            if mode == "Kite":
                continue
            # Resample complete paired observations, stratifying by cut length.
            strata = {}
            for key in keys:
                if min(times["Kite"][key], current[key]) >= 0:
                    strata.setdefault(key[2], []).append(times["Kite"][key] - current[key])
            delta = [v for vs in strata.values() for v in vs]
            if not delta:
                comparisons.append([host, series, mode, 0, 0, 0, "", "", ""])
                continue
            rng = random.Random(301)
            draws = [median([x for vs in strata.values() for x in rng.choices(vs, k=len(vs))])
                     for _ in range(5000)]
            comparisons.append([host, series, mode, len(delta), sum(x < 0 for x in delta),
                                delta.count(0), median(delta)/1000,
                                percentile(draws, .025)/1000, percentile(draws, .975)/1000])

save("summary.csv", table)
save("paired.csv", comparisons)
save("held-out.csv", held)
print("Verified 896 matched trials and 400 historical later-condition trials")
