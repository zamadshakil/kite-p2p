"""Record sanitized application receipts between two local CLI processes."""

import csv
import os
from pathlib import Path
import subprocess as sp
import sys
import tempfile
from concurrent.futures import ThreadPoolExecutor

HEADER = "record,transport,index,payload_bytes,receipt_ns,mirror_sent,receipt_kind"


def rows(lines):
    samples = [line.strip() for line in lines if line.startswith("sample,")]
    parsed = list(csv.reader(samples))
    assert len(parsed) == 128, f"only {len(parsed)} of 128 receipts"
    for n, row in enumerate(parsed):
        assert len(row) == 7
        assert row[1] == ("quic" if n < 64 else "tcp")
        assert int(row[2]) == n % 64 + 1
        assert int(row[3]) == (64 if n % 2 == 0 else 768)
        assert int(row[4]) > 0 and row[5] in ("true", "false")
        assert row[6] == "130" or (row[6] == "194" and row[5] == "true" and n < 64)
    return HEADER + "\n" + "\n".join(samples) + "\n"


def provision(binary):
    pins = {}
    for name in ("reader", "writer"):
        result = sp.check_output([binary, "identity", name], text=True)
        pins[name] = result.split("SHA-256 ")[1].split()[0]
    return pins


def peer_args(me, other, pins, port, tcp):
    return [
        "-id",
        me,
        "-peer",
        other + ".crt",
        "-pin",
        pins[other],
        "-addr",
        "127.0.0.1:" + str(port),
    ] + (["-tcp"] if tcp else [])


def local(binary, reader):
    import socket

    pins = provision(binary)
    lines = []
    for tcp in [False, True]:
        with socket.socket(type=socket.SOCK_STREAM if tcp else socket.SOCK_DGRAM) as s:
            s.bind(("127.0.0.1", 0))
            port = s.getsockname()[1]
        srv = sp.Popen(
            [reader, "listen", *peer_args("reader", "writer", pins, port, tcp)],
            stdout=sp.PIPE,
            text=True,
        )
        try:
            assert "Listening" in srv.stdout.readline()
            with ThreadPoolExecutor(max_workers=1) as pool:
                pending = pool.submit(srv.communicate, timeout=25)
                run = sp.run(
                    [
                        binary,
                        "measure",
                        *peer_args("writer", "reader", pins, port, tcp),
                    ],
                    capture_output=True,
                    text=True,
                    timeout=25,
                )
                if run.returncode:
                    srv.kill()
                    raise RuntimeError(run.stderr)
                lines.extend(run.stdout.splitlines())
                output, _ = pending.result(timeout=8)
            assert srv.returncode == 0 and "committed=68" in output
        finally:
            if srv.poll() is None:
                srv.kill()
                srv.wait()
    return rows(lines)


if __name__ == "__main__":
    out = Path(sys.argv[2]).resolve()
    if sys.argv[1] == "--guest-log":
        content = rows(Path(sys.argv[3]).read_text(errors="replace").splitlines())
    else:
        exe = str(Path(sys.argv[1]).resolve())
        reader = str(Path(sys.argv[3]).resolve()) if len(sys.argv) > 3 else exe
        old = os.getcwd()
        with tempfile.TemporaryDirectory() as temp:
            try:
                os.chdir(temp)
                content = local(exe, reader)
            finally:
                os.chdir(old)
    with out.open("x", encoding="ascii", newline="") as f:
        f.write(content)
    print("Validated 128 receipts")
