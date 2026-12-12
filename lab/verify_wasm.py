"""Verify the exact Linux artifact or canonicalize its Windows path separator."""
from pathlib import Path
import argparse
import hashlib

parser = argparse.ArgumentParser()
parser.add_argument("rebuilt", type=Path)
parser.add_argument("--install", action="store_true", help="Replace the embedded copy after rebuilding")
args = parser.parse_args()
embedded = Path(__file__).resolve().parents[1] / "internal/session/kite_state.wasm"
data = args.rebuilt.read_bytes()
if data.count(b"src\\lib.rs") == 1:
    data = data.replace(b"src\\lib.rs", b"src/lib.rs")
if not data.startswith(b"\x00asm\x01\x00\x00\x00"):
    raise SystemExit("expected a Wasm module")
if args.install:
    embedded.write_bytes(data)
if data != embedded.read_bytes():
    raise SystemExit("the embedded Wasm and rebuilt engine differ")
print("Kite state engine", hashlib.sha256(data).hexdigest())
