"""End-to-end checks through the built Corkboard CLI."""

import csv
import io
import json
import os
import subprocess
import tempfile
import time
import unittest
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
OWNER = "human:owner"
TOPIC = "topic:testing"
HEADER = (
    b"changed_at,principal,action,id,name,format,schemaId,scope,status,"
    b"previous_status,changed_fields,characters_changed\n"
)


class CorkboardE2E(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        build = tempfile.TemporaryDirectory()
        cls.addClassCleanup(build.cleanup)
        suffix = ".exe" if os.name == "nt" else ""
        cls.binary = Path(build.name) / f"gh-corkboard{suffix}"
        env = os.environ.copy()
        env.setdefault("GOCACHE", str(ROOT / ".gocache"))
        subprocess.run(
            ["go", "build", "-o", cls.binary, "./cmd/gh-corkboard"],
            cwd=ROOT,
            env=env,
            check=True,
            timeout=120,
        )

    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.scratch = Path(scratch.name).resolve()
        self.checkout = self.scratch / "checkout"
        self.checkout.mkdir()
        self.git("init", "-q")
        self.initialize()

    def git(self, *args):
        subprocess.run(["git", *args], cwd=self.checkout, check=True, timeout=30)

    def command(self, *args, principal=None, body="", cwd=None, exit_code=0):
        caller = [] if principal is None else ["--as", principal]
        result = subprocess.run(
            [self.binary, *caller, *args],
            cwd=cwd or self.checkout,
            check=False,
            input=body.encode("utf-8"),
            capture_output=True,
            timeout=30,
        )
        self.assertEqual(
            result.returncode, exit_code, (args, result.stdout, result.stderr)
        )
        if exit_code == 0:
            self.assertEqual(result.stderr, b"")
        return result

    def initialize(self, cwd=None):
        self.command("init", principal=OWNER, cwd=cwd)
        self.command("access", "topic", "create", "testing", principal=OWNER, cwd=cwd)

    def create(self, name, body, *flags, cwd=None):
        result = self.command(
            "doc",
            "create",
            "--in",
            TOPIC,
            "--name",
            name,
            "--format",
            "md",
            "--json",
            *flags,
            principal=OWNER,
            body=body,
            cwd=cwd,
        )
        return json.loads(result.stdout)["id"]

    @staticmethod
    def rows(data):
        return list(
            csv.DictReader(io.StringIO(data.decode("utf-8"), newline=""), strict=True)
        )

    def test_audit_lifecycle_through_binary(self):
        doc = self.create("history", "é", "--status", "archived")
        self.command("doc", "update", doc, "--stdin", principal=OWNER, body="é")
        base = self.command("doc", "get", doc, "--with-revision", principal=OWNER)
        revision = json.loads(base.stdout)["revision"]
        self.command(
            "doc",
            "patch",
            doc,
            "--expect",
            revision,
            principal=OWNER,
            body="--- document\n+++ document\n@@ -1 +1 @@\n-é\n+🙂\n",
        )
        self.command("doc", "update", doc, "--status", "approved", principal=OWNER)
        self.command("doc", "delete", doc, principal=OWNER)

        nested = self.checkout / "nested"
        nested.mkdir()
        exported = self.command("audit", "log", "--format", "csv", cwd=nested).stdout
        stored = self.checkout / ".gh-corkboard/audit.csv"
        self.assertEqual(exported, stored.read_bytes())
        self.assertTrue(exported.startswith(HEADER))
        rows = self.rows(exported)
        self.assertEqual([row["id"] for row in rows], [doc] * 4)
        self.assertEqual([row["principal"] for row in rows], [OWNER] * 4)
        self.assertEqual(
            [row["action"] for row in rows], ["create", "update", "update", "delete"]
        )
        self.assertEqual(
            [row["characters_changed"] for row in rows], ["2", "2", "0", "2"]
        )
        self.assertEqual(
            [row["status"] for row in rows],
            ["archived", "draft", "approved", "approved"],
        )
        self.assertEqual(rows[1]["previous_status"], "archived")
        self.assertEqual(json.loads(rows[1]["changed_fields"]), ["status"])
        table = self.command("audit", "log", cwd=nested).stdout.decode("utf-8")
        self.assertIn("archived → draft", table)
        self.assertIn("draft → approved", table)

    def test_empty_history_and_malformed_input(self):
        path = self.checkout / ".gh-corkboard/audit.csv"
        self.assertEqual(self.command("audit", "log", "--format", "csv").stdout, HEADER)
        self.assertFalse(path.exists())
        path.write_bytes(HEADER)
        self.assertEqual(self.command("audit", "log", "--format", "csv").stdout, HEADER)

        self.create("history", "valid")
        with path.open("ab") as log:
            log.write(b"malformed,row\n")
        for flags in ((), ("--format", "csv")):
            with self.subTest(flags=flags):
                result = self.command("audit", "log", *flags, exit_code=2)
                self.assertEqual(result.stdout, b"")
                self.assertIn(b"audit.csv", result.stderr)

    def test_audit_help_and_errors_outside_a_worktree(self):
        help_text = self.command("audit", "log", "--help", cwd=self.scratch).stdout
        self.assertIn(b"--format", help_text)
        for args in ((), ("audit.csv",), ("--format", "json")):
            with self.subTest(args=args):
                result = self.command(
                    "audit", "log", *args, cwd=self.scratch, exit_code=2
                )
                self.assertEqual(result.stdout, b"")
                self.assertTrue(result.stderr)

    def test_audit_ui_requires_admin_identity_and_terminal(self):
        result = self.command("audit", "ui", exit_code=2)
        self.assertEqual(result.stdout, b"")
        self.assertIn(b"interactive terminal", result.stderr)
        result = self.command("audit", "ui", principal=OWNER, exit_code=2)
        self.assertEqual(result.stdout, b"")
        self.assertIn(b"does not accept --as", result.stderr)

    @unittest.skipIf(os.name == "nt", "PTY support is POSIX-only")
    def test_audit_ui_refreshes_activity_automatically(self):
        import fcntl
        import pty
        import select
        import struct
        import termios

        nested = self.checkout / "nested"
        nested.mkdir()
        master, slave = pty.openpty()
        fcntl.ioctl(slave, termios.TIOCSWINSZ, struct.pack("HHHH", 40, 160, 0, 0))
        env = os.environ.copy()
        env["TERM"] = "xterm-256color"
        process = subprocess.Popen(
            [self.binary, "audit", "ui"],
            cwd=nested,
            env=env,
            stdin=slave,
            stdout=slave,
            stderr=slave,
            close_fds=True,
        )
        os.close(slave)
        output = bytearray()

        def collect(seconds):
            deadline = time.monotonic() + seconds
            while time.monotonic() < deadline:
                ready, _, _ = select.select(
                    [master], [], [], min(0.2, deadline - time.monotonic())
                )
                if not ready:
                    continue
                try:
                    output.extend(os.read(master, 65536))
                except OSError:
                    break

        try:
            deadline = time.monotonic() + 5
            while time.monotonic() < deadline and b"testing \xe2\x96\x81" not in output:
                collect(0.25)
            self.assertIn(
                b"testing \xe2\x96\x81",
                output,
                "dashboard did not render its initial topic row",
            )
            refresh_start = len(output)
            first = self.create("ui-first", "one")
            self.command(
                "doc", "update", first, "--description", "second write", principal=OWNER
            )
            deadline = time.monotonic() + 8
            while (
                time.monotonic() < deadline
                and b"\xe2\x96\x82" not in output[refresh_start:]
            ):
                collect(0.25)
            self.assertIn(
                b"\xe2\x96\x82",
                output[refresh_start:],
                "topic count did not refresh after two writes",
            )
            self.assertIn(
                b"ui-first",
                output[refresh_start:],
                "recent document list did not show the catalog title",
            )
            os.write(master, b"\r")
            preview_deadline = time.monotonic() + 5
            expected_command = f"doc get {first}".encode()
            while (
                time.monotonic() < preview_deadline and expected_command not in output
            ):
                collect(0.25)
            self.assertIn(
                expected_command,
                output,
                "Markdown preview did not show its retrieval command",
            )
            self.assertIn(
                b"one", output, "Markdown preview did not show document content"
            )
            os.write(master, b"p")
            collect(0.25)
            self.assertIn(b"Preview hidden", output, "p did not hide the preview")
            os.write(master, b"p")
            csv_doc = json.loads(
                self.command(
                    "doc",
                    "create",
                    "--in",
                    TOPIC,
                    "--name",
                    "ui-csv",
                    "--format",
                    "csv",
                    "--json",
                    principal=OWNER,
                    body="name,value\nalpha,1\n",
                ).stdout
            )["id"]
            csv_deadline = time.monotonic() + 8
            while time.monotonic() < csv_deadline and b"ui-csv" not in output:
                collect(0.25)
            self.assertIn(
                b"ui-csv", output, "CSV document did not appear after refresh"
            )
            os.write(master, b"\x1b[A\r")
            csv_preview_deadline = time.monotonic() + 5
            while time.monotonic() < csv_preview_deadline and b"alpha" not in output:
                collect(0.25)
            self.assertIn(
                csv_doc.encode(),
                output,
                "CSV preview did not show selected document metadata",
            )
            self.assertIn(b"name", output, "CSV preview did not render its header")
            self.assertIn(b"alpha", output, "CSV preview did not render a data row")
            os.write(master, b"\x1b")
            collect(0.25)
            os.write(master, b"q")
            process.wait(timeout=5)
            self.assertEqual(process.returncode, 0)
        finally:
            if process.poll() is None:
                process.terminate()
                process.wait(timeout=5)
            os.close(master)

    def test_audit_rejects_invalid_timestamp_spelling(self):
        self.create("history", "valid")
        path = self.checkout / ".gh-corkboard/audit.csv"
        original = path.read_bytes()
        _, row = original.split(b"\n", 1)
        _, _, remaining = row.partition(b",")
        for timestamp in (
            b"2026-01-01T1:00:00Z",
            b"2026-01-01T01:00:00,5Z",
            b"2026-01-01T01:00:00+01:00",
            b"2026-02-30T01:00:00Z",
        ):
            path.write_bytes(original + b'"' + timestamp + b'",' + remaining)
            for output_format in ("table", "csv"):
                with self.subTest(timestamp=timestamp, output_format=output_format):
                    result = self.command(
                        "audit", "log", "--format", output_format, exit_code=2
                    )
                    self.assertEqual(result.stdout, b"")
                    self.assertIn(b"row 3: changed_at", result.stderr)

    def test_audit_reports_unreadable_log_in_both_formats(self):
        (self.checkout / ".gh-corkboard/audit.csv").mkdir()
        for output_format in ("table", "csv"):
            with self.subTest(output_format=output_format):
                result = self.command(
                    "audit", "log", "--format", output_format, exit_code=2
                )
                self.assertEqual(result.stdout, b"")
                self.assertIn(b"audit.csv", result.stderr)

    def test_audit_history_is_worktree_wide(self):
        agent = "agent:isolated"
        self.command("access", "principal", "add", agent, principal=OWNER)
        doc = self.create("deleted", "topic document")
        self.command("doc", "delete", doc, principal=OWNER)
        self.command(
            "doc",
            "create",
            "--in",
            agent,
            "--name",
            "private",
            "--format",
            "md",
            principal=agent,
            body="agent document",
        )
        scoped = self.command("doc", "search", "--json", principal=agent)
        self.assertEqual(
            [entry["scope"] for entry in json.loads(scoped.stdout)["documents"]],
            [agent],
        )
        history = self.command("audit", "log", "--format", "csv", principal=agent)
        self.assertEqual(
            [
                (row["action"], row["scope"], row["principal"])
                for row in self.rows(history.stdout)
            ],
            [
                ("create", TOPIC, OWNER),
                ("delete", TOPIC, OWNER),
                ("create", agent, agent),
            ],
        )

    def test_audit_is_independent_in_linked_worktrees(self):
        self.git(
            "-c",
            "user.name=Corkboard E2E",
            "-c",
            "user.email=corkboard@example.invalid",
            "-c",
            "commit.gpgsign=false",
            "-c",
            "core.hooksPath=" + os.devnull,
            "commit",
            "-q",
            "--allow-empty",
            "-m",
            "Create worktree base",
        )
        linked = self.scratch / "linked"
        self.git("worktree", "add", "-q", "--detach", str(linked))
        self.initialize(cwd=linked)
        for cwd, name in ((self.checkout, "primary"), (linked, "linked")):
            self.create(name, name, cwd=cwd)
        for cwd, name in ((self.checkout, "primary"), (linked, "linked")):
            result = self.command("audit", "log", "--format", "csv", cwd=cwd)
            self.assertEqual([row["name"] for row in self.rows(result.stdout)], [name])

    def test_concurrent_cli_writers_produce_complete_rows(self):
        names = [f"writer-{index}" for index in range(12)]
        with ThreadPoolExecutor(max_workers=4) as pool:
            ids = list(pool.map(lambda name: self.create(name, "🙂"), names))

        path = self.checkout / ".gh-corkboard/audit.csv"
        data = path.read_bytes()
        self.assertEqual(data.splitlines(keepends=True).count(HEADER), 1)
        rows = self.rows(data)
        self.assertCountEqual([row["id"] for row in rows], ids)
        self.assertCountEqual([row["name"] for row in rows], names)
        for row in rows:
            self.assertNotIn(None, row)
            self.assertEqual(row["action"], "create")
            self.assertEqual(row["characters_changed"], "2")
        self.assertEqual(self.command("audit", "log", "--format", "csv").stdout, data)


if __name__ == "__main__":
    unittest.main()
