"""Create a standalone, explicitly recorded replay with no network dependency."""

import base64
import json
from pathlib import Path

root = Path(__file__).resolve().parents[1]
lab = root / "lab"
source = (lab / "live.html").read_text(encoding="utf8")
style = (lab / "desk.css").read_text(encoding="utf8")
source = source.replace(
    "/*PLOTS*/", (lab / "measurements.css").read_text(encoding="utf8")
)
source = source.replace(
    "/*MEASUREMENTS*/", (lab / "measurements.js").read_text(encoding="utf8")
)
source = source.replace(
    "KITE_RESULTS", (root / "results/v02/dashboard.json").read_text()
)
js = (lab / "desk.js").read_text(encoding="utf8")
font = base64.b64encode((lab / "fonts/manrope.woff2").read_bytes()).decode()
summary = json.loads((root / "results/baseline/summary.json").read_text())
groups = {}
for path in sorted((root / "results/v02").glob("live-*.json")):
    group = json.loads(path.read_text(encoding="utf8"))
    assert len(group) == 3 and all(len(r["Rows"]) == 9 for r in group)
    groups[group[0]["GapMS"]] = group
assert sorted(groups) == [0, 24, 43, 75, 110]
js = js.replace("KITE_ARCHIVE", json.dumps(summary))
js = (
    "globalThis.kiteReplayData="
    + json.dumps(groups, separators=(",", ":"))
    + ";\n"
    + js
)
source = source.replace("On this computer", "Recorded replay").replace(
    "Cut the link for", "Recorded cut"
)
source = source.replace("<title>Kite", "<title>Recorded replay · Kite")
source = source.replace(
    '<main class="shell">',
    '<main class="shell"><p><strong>Recorded replay</strong> · Kite 0.2 traces. Choose a saved run or scrub the graph. Launch Kite for live trials.</p>',
)
output = source.replace("/*STYLE*/", style.replace("FONT_DATA", font)).replace(
    "/*SCRIPT*/", js
)
(root / "showcase/replay.html").write_text(output, encoding="utf8", newline="\n")
