"""Validate every sample, then produce a small, deterministic dashboard dataset."""

import csv
import json
import statistics
from pathlib import Path

out = Path(__file__).resolve().parents[1] / "results" / "v02"


def read(name, n):
    with (out / (name + ".csv")).open(encoding="ascii", newline="") as fp:
        data = list(csv.DictReader(fp))
    assert len(data) == n, name
    return data


def pct(samples, scale=1):
    return statistics.median(samples) / scale


data = {"peers": {}, "studies": {}}
for machine in ("windows", "linux", "guests", "native"):
    samples = read(machine, 128)
    group = data["peers"][machine] = {}
    for n, row in enumerate(samples):
        transport = "quic" if n < 64 else "tcp"
        size = "768" if n % 2 else "64"
        assert (row["transport"], row["payload_bytes"]) == (transport, size)
        assert row["record"] == "sample" and int(row["index"]) == n % 64 + 1
        assert row["receipt_kind"] in ("130", "194") and int(row["receipt_ns"]) > 0
        group.setdefault(transport + size, []).append(int(row["receipt_ns"]))
    print(machine, {k: round(pct(v, 1e6), 3) for k, v in group.items()})

modes = ["Kite", "Kite 0.1", "QUIC stream", "QUIC matched", "WG matched"]
for host, prefix in (("windows", ""), ("linux", "hosted/")):
    study = data["studies"][host] = {}
    hand = study["setup"] = {"full": [], "resume": []}
    for x in read(prefix + "handshakes", 48):
        key = "resume" if x["profile"] == "kite-lab/2r" else "full"
        assert x["profile"] in ("kite-lab/2r", "kite-lab/2")
        assert x["curve"] == "X25519MLKEM768"
        assert int(x["pair"]) == len(hand[key]) + 1
        assert x["resumed"] == ("true" if key == "resume" else "false")
        hand[key].append([int(x["first_receipt_ns"]), int(x["udp_payload_bytes"])])
    print(
        host,
        "setup median ms / bytes",
        {
            k: [round(pct([x[j] for x in v], s), 3) for j, s in enumerate([1e6, 1])]
            for k, v in hand.items()
        },
    )
    rec = study["recovery"] = {}
    for x in read(prefix + "recovery", 600):
        block = rec.setdefault(x["lag_ms"], {}).setdefault(x["gap_ms"], {})
        policy = block.setdefault(x["mode"], [])
        assert len(policy) + 1 == int(x["pair"])
        assert int(x["applied_us"]) == -1 or 0 <= int(x["applied_us"]) <= 450000
        assert 0 <= int(x["copies"]) <= 3
        policy.append([int(x["applied_us"]), int(x["copies"])])
    assert set(rec) == {"0", "5", "10"}
    for lag, scenarios in rec.items():
        assert len(scenarios) == 5
        for gap, block in scenarios.items():
            assert set(block) == set(modes) and all(len(v) == 8 for v in block.values())
            print(
                lag,
                gap,
                [
                    round(pct([n for n, _ in block[m] if n >= 0] or [-1000], 1000), 2)
                    for m in modes
                ],
            )
    for mode in modes:
        all_trials = [
            v
            for conditions in rec.values()
            for policies in conditions.values()
            for v in policies[mode]
        ]
        print(
            mode,
            "observed",
            sum(n >= 0 for n, _ in all_trials),
            "copies",
            sum(k for _, k in all_trials),
        )
        if all(n >= 0 for n, _ in all_trials):
            times = sorted(n / 1000 for n, _ in all_trials)
            print(
                "  median and nearest-rank p95 (ms)", round(pct(times), 4), times[113]
            )
(out / "dashboard.json").write_text(
    json.dumps(data, separators=(",", ":"), sort_keys=True) + "\n",
    encoding="ascii",
    newline="\n",
)
