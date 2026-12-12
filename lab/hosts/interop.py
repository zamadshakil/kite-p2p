"""Go and native Rust cross-test. Only loopback and throwaway credentials."""

from pathlib import Path
import socket
import subprocess as sp
import sys
import tempfile
from peers import peer_args


def exercise(reader, writer, tcp):
    with tempfile.TemporaryDirectory() as cwd:
        pins = {}
        for binary, name in [(reader, "reader"), (writer, "writer")]:
            s = sp.check_output([binary, "identity", name], cwd=cwd, text=True)
            pins[name] = s.split("SHA-256 ")[1].split()[0]
        with socket.socket(type=socket.SOCK_STREAM if tcp else socket.SOCK_DGRAM) as s:
            s.bind(("127.0.0.1", 0))
            port = s.getsockname()[1]
        args = peer_args("writer", "reader", pins, port, tcp)
        bad = args.copy()
        bad[bad.index("-pin") + 1] = "00" * 32
        failed = sp.run(
            [writer, "send", *bad],
            input="",
            capture_output=True,
            text=True,
            timeout=5,
            cwd=cwd,
        )
        assert failed.returncode and "fingerprint" in failed.stderr, failed.stderr
        srv = sp.Popen(
            [reader, "listen", *peer_args("reader", "writer", pins, port, tcp)],
            cwd=cwd,
            stdout=sp.PIPE,
            text=True,
        )
        try:
            assert "Listening" in srv.stdout.readline()
            # A failed TLS handshake must release its slot. A valid client
            # must also be able to connect while one slot is still idle.
            if tcp:
                with socket.create_connection(("127.0.0.1", port), timeout=2):
                    pass
            run = sp.run(
                [writer, "send", *args],
                cwd=cwd,
                input="\n~\n" + "x" * 901 + "\n~drag\nplaced\n~next\n" + "x" * 900 + "\n/quit\n",
                capture_output=True,
                text=True,
                timeout=12,
            )
            assert run.returncode == 0, run.stderr
            output, _ = srv.communicate(timeout=10)
            assert (
                srv.returncode == 0 and "committed=4" in output and "x" * 900 in output
            ), output[:150]
            assert all(f"Receipt {i} kind" in run.stdout for i in range(1, 5)), (
                run.stdout
            )
        finally:
            if srv.poll() is None:
                srv.kill()
                srv.wait()
    print(
        Path(writer).name,
        "to",
        Path(reader).name,
        "TCP" if tcp else "QUIC",
        "passed",
        flush=True,
    )


if __name__ == "__main__":
    go, rs = (str(Path(v).resolve()) for v in sys.argv[1:])
    for tcp in [False, True]:
        for reader, writer in [(rs, go), (go, rs), (rs, rs)]:
            exercise(reader, writer, tcp)
