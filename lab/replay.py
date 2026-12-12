"""Create a standalone, explicitly recorded replay with no network dependency."""
import base64
import json
from pathlib import Path

root = Path(__file__).resolve().parents[1]
lab = root / "lab"
source = (lab / "live.html").read_text(encoding="utf8")
style = (lab / "desk.css").read_text(encoding="utf8")
js = (lab / "desk.js").read_text(encoding="utf8")
font = base64.b64encode((lab / "fonts/manrope.woff2").read_bytes()).decode()
summary = json.loads((root / "results/baseline/summary.json").read_text())
groups = {}
for path in (root / "results").glob("live-*.json"):
    group = json.loads(path.read_text(encoding="utf8"))
    assert len(group) == 3 and all(len(r["Rows"]) == 9 for r in group)
    groups[group[0]["GapMS"]] = group
assert sorted(groups) == [0, 24, 43, 75, 110]
js = js.replace("/*ARCHIVE*/null", json.dumps(summary))
js = js[:js.index("async function compare()")] + """
const recorded = """ + json.dumps(groups, separators=(",", ":")) + """;
function compare(){
 rounds=recorded[+$('off').value];
 $('lag').value=rounds[0].LagMS;
 $('lag').disabled=true;
 $('progress').textContent='Recorded rounds';
 $('round').innerHTML='<option value="0">1</option><option value="1">2</option><option selected value="2">3</option>';
 $('export').disabled=$('play').disabled=false;
 finished=rounds[0].GapMS===110;
 paint()
}
$('racebtn').hidden=true;
document.querySelector('[data-page=peer]').hidden=true;
$('off').onchange=compare;
""" + js[js.index("$('export').onclick="):]
a = js.index("for(let id of ['lag','off'])")
js = js[:a] + js[js.index("function tables()",a):]
source = source.replace("On this computer", "Recorded replay").replace("Cut the link for", "Recorded cut")
source = source.replace("<title>Kite", "<title>Recorded replay · Kite")
source = source.replace("<main class=\"shell\">", '<main class="shell"><p><strong>Recorded replay</strong> · Choose a saved run or scrub the graph. Launch Kite for a live comparison.</p>')
output = source.replace("/*STYLE*/",style.replace("FONT_DATA",font)).replace("/*SCRIPT*/",js)
(root / "showcase/replay.html").write_text(output,encoding="utf8")
