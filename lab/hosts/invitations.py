"""Exercise the private file adapter with temporary, isolated credentials."""

from pathlib import Path
import subprocess as sp
import sys
import tempfile


def check(writer, reader, folder):
    binaries = {'a': writer, 'b': reader}
    pins = {}
    for name in ("a", "b"):
        result = sp.check_output([binaries[name], "identity", name], cwd=folder, text=True)
        pins[name] = result.split("SHA-256 ")[1].split()[0]

    def command(role, local, remote):
        return [
            binaries[local],
            role,
            "-id",
            local,
            "-peer",
            remote + ".crt",
            "-pin",
            pins[remote],
            "-local",
            "127.0.0.1",
            "-allow",
            "127.0.0.1",
            "-signal",
            "session",
        ]

    receiver = sp.Popen(
        command("answer", "b", "a"), cwd=folder, stdout=sp.PIPE, text=True
    )
    try:
        send = sp.run(
            command("offer", "a", "b"),
            cwd=folder,
            input="~move\nsaved\n/quit\n",
            capture_output=True,
            text=True,
            timeout=18,
        )
        assert send.returncode == 0 and "Receipt 2 kind" in send.stdout, send.stderr
        log, _ = receiver.communicate(timeout=10)
        assert receiver.returncode == 0 and 'committed=2 "saved"' in log
        assert not list(Path(folder).glob("*.kite-*"))
    finally:
        if receiver.poll() is None:
            receiver.kill()
            receiver.wait()
    print("Signed offer, answer, two receipts and cleanup passed")


if __name__ == "__main__":
    for writer in sys.argv[1:]:
        for reader in sys.argv[1:]:
            print(Path(writer).name, "->", Path(reader).name, flush=True)
            with tempfile.TemporaryDirectory() as folder:
                check(str(Path(writer).resolve()), str(Path(reader).resolve()), folder)
