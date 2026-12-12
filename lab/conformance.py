"""Portable, offline revision 2 conformance driver. See docs/conformance.md."""
from pathlib import Path
import json
import struct
import subprocess
import sys

spec = json.loads((Path(__file__).resolve().parents[1] / "docs/vectors.json").read_text())


def decode(wire):
    data = bytes.fromhex(wire)
    if not 11 <= len(data) <= 911:
        raise ValueError
    kind, n, size = struct.unpack(">BQH", data[:11])
    if (kind not in (1, 2, 66, 129, 130, 194) or n == 0 or size != len(data) - 11
            or (kind > 127) != (size == 0)):
        raise ValueError
    return [f"{kind:02x}", str(n), data[11:].hex()]


def reference(request):
    if "decode" in request:
        try:
            return decode(request["decode"])
        except ValueError:
            return "error"
    tcp = request["transport"] == "tcp"
    shown = saved = original = mirrored = 0
    value = None
    out = []
    for wire, lane in request["frames"]:
        kind, revision, body = decode(wire)
        n, k = int(revision), int(kind, 16)
        fast = lane == "datagram"
        response = "-"
        if (k not in (1, 2, 66) or (k == 66 and tcp)
                or fast != (not tcp and k != 2)
                or (k == 2 and n <= original)):
            response = "error"
        elif k == 1:
            if n > shown:
                shown, response = n, "81"
        elif n <= saved:
            if tcp or (k == 2 and n > mirrored) or (n == saved and body != value):
                response = "error"
            elif n == saved:
                response = f"{k | 128:02x}"
        elif n == shown:
            response = "error"
        else:
            saved, value, shown = n, body, max(n, shown)
            response = f"{k | 128:02x}"
            if k == 66:
                mirrored = n
        if response != "error" and k == 2:
            original = n
        out.append([str(shown), str(saved), response])
        if response == "error":
            break
    return out


def inputs():
    for v in spec["valid"]:
        yield {"decode": v["wire"]}, [v["kind"], v["revision"], v["payload"]]
    for wire in spec["invalid"]:
        yield {"decode": wire}, "error"
    for case in [{"transport": "quic", "rows": spec["trace"]}, *spec["cases"]]:
        frames, expected = [], []
        for k, n, p, d, c, ack, *explicit in case["rows"]:
            lane = explicit[0] if explicit else ("stream" if k == "02" else "datagram")
            frames.append([k + struct.pack(">QH", int(n), len(p)//2).hex() + p, lane])
            expected.append([str(d), str(c), ack])
        yield {"transport": case["transport"], "frames": frames}, expected


def main(command):
    items = list(inputs())
    actual = [reference(request) for request, _ in items]
    if command:
        text = "".join(json.dumps(request) + "\n" for request, _ in items)
        proc = subprocess.run(command, input=text, capture_output=True, text=True,
                              check=True, timeout=30)
        actual = [json.loads(line) for line in proc.stdout.splitlines()]
    if len(actual) != len(items):
        raise SystemExit(f"expected {len(items)} replies, got {len(actual)}")
    for i, ((request, expected), got) in enumerate(zip(items, actual), 1):
        if got != expected:
            raise SystemExit(f"case {i} failed {request} expected {expected}, got {got}")
    print(f"PASS {len(items)} revision 2 cases")


if __name__ == "__main__":
    if sys.argv[1:] == ["--reference"]:
        for line in sys.stdin:
            print(json.dumps(reference(json.loads(line))))
    else:
        main(sys.argv[1:])
