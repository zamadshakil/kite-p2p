"""Summarize separate gap-duration trials. Negative times are missing."""

import csv
import statistics
import sys
from pathlib import Path

root = (
    Path(sys.argv[1])
    if len(sys.argv) > 1
    else Path(__file__).resolve().parents[1] / "results" / "duration"
)
with (root / "sweep.csv").open(encoding="utf-8") as data:
    rows = list(csv.DictReader(data))
assert len(rows) == 648


def observed(group, column):
    return [int(row[column]) / 1000 for row in group if int(row[column]) >= 0]


def median(xs):
    return round(statistics.median(xs), 4) if xs else None


with (root / "breakdown.csv").open("w", encoding="utf-8", newline="") as out:
    table = csv.writer(out)
    table.writerow(
        [
            "gap_ms",
            "mode",
            "fresh_seen",
            "fresh_ms",
            "saved",
            "final_ms",
            "aged",
            "extra",
        ]
    )
    for gap in [0, 12, 24, 43, 75, 110]:
        for name in sorted({r["mode"] for r in rows}):
            group = [r for r in rows if int(r["gap_ms"]) == gap and r["mode"] == name]
            assert {int(x["round"]) for x in group} == set(range(1, 13))
            assert all(int(x["delay_each_way_ms"]) == 10 for x in group)
            fresh = observed(group, "first_post_gap_us")
            final = observed(group, "release_seen_us")
            assert len(final) == sum(int(x["last_confirmed"]) == 20 for x in group)
            entry = [
                gap,
                name,
                len(fresh),
                median(fresh),
                len(final),
                median(final),
                sum(int(x["aged_moves"]) for x in group),
                sum(int(x["extra_send"]) for x in group),
            ]
            table.writerow(entry)
            print(*entry)
