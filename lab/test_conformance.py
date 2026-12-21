"""Regression tests for the offline adapter process boundary."""
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

import conformance

DRIVER = Path(__file__).with_name("conformance.py")


class AdapterTests(unittest.TestCase):
    def run_driver(self, *args):
        return subprocess.run([sys.executable, str(DRIVER), *args],
                              capture_output=True, text=True, timeout=10)

    def assert_failure(self, result, *messages):
        self.assertEqual(result.returncode, 1)
        self.assertEqual(result.stdout, "")
        self.assertNotIn("Traceback", result.stderr)
        for message in messages:
            self.assertIn(message, result.stderr)

    def test_reference_adapter_round_trip(self):
        result = self.run_driver(sys.executable, str(DRIVER), "--reference")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("PASS ", result.stdout)

    def test_missing_executable(self):
        with tempfile.TemporaryDirectory() as directory:
            self.assert_failure(self.run_driver(str(Path(directory) / "missing-adapter")),
                                "could not start adapter")

    def test_nonzero_exit_includes_diagnostics(self):
        result = self.run_driver(sys.executable, "-c",
                                 "import sys; print('adapter detail', file=sys.stderr); sys.exit(7)")
        self.assert_failure(result, "adapter exited with status 7", "adapter detail")

    def test_invalid_json_identifies_reply(self):
        result = self.run_driver(sys.executable, "-c",
                                 "print('[]'); print('not JSON')")
        self.assert_failure(result, "reply 2", "invalid JSON")

    def test_invalid_utf8_identifies_reply(self):
        result = self.run_driver(sys.executable, "-c",
                                 "import sys; sys.stdout.buffer.write(b'[]\\n\\xff\\n')")
        self.assert_failure(result, "reply 2", "UTF-8")

    def test_timeout_includes_partial_stderr(self):
        with patch.object(conformance.subprocess, "run",
                          side_effect=subprocess.TimeoutExpired(["adapter"], 30,
                                                                stderr=b"still working\n")):
            with self.assertRaises(SystemExit) as error:
                conformance.main(["adapter"])
        self.assertIn("timed out after 30 seconds", str(error.exception))
        self.assertIn("still working", str(error.exception))

    def test_jsonl_accepts_crlf_and_unicode_inside_a_reply(self):
        with patch.object(conformance.subprocess, "run", return_value=subprocess.CompletedProcess(
            ["adapter"], 0, stdout='["a\u2028b"]\r\n'.encode(), stderr=b""
        )):
            self.assertEqual(conformance.adapter_replies(["adapter"], []), [["a\u2028b"]])


if __name__ == "__main__":
    unittest.main()
