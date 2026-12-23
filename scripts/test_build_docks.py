"""Offline import checks for the booking suite."""
import hashlib
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

import build_docks as docks


class BookingImport(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.suite = json.loads((docks.ROOT / "suites/golden/docks.json").read_bytes())
        self.rows = [dict(t, gate=[t["gate"][-1]]) for t in self.suite["tasks"]]

    def dataset(self, change=None):
        data = b"".join(json.dumps(r).encode() + b"\n" for r in self.rows)
        manifest = {"recipe": {"kind": "task", "name": "docks"},
                    "counts": {"records": 4, "accepted": 4, "rejected": 0},
                    "files": {"data.jsonl": {"sha256": hashlib.sha256(data).hexdigest()}}}
        if change:
            change(manifest)
        (self.root / "manifest.json").write_text(json.dumps(manifest), encoding="utf-8")
        (self.root / "data.jsonl").write_bytes(data)

    def test_import_and_refuse_overwrite(self):
        self.dataset()
        out = self.root / "suite.json"
        cmd = [sys.executable, "-B", str(Path(docks.__file__)), str(self.root), str(out)]
        subprocess.run(cmd, check=True)
        self.assertEqual(self.suite, json.loads(out.read_bytes()))
        out.write_bytes(b"keep")
        again = subprocess.run(cmd, capture_output=True)
        self.assertNotEqual(again.returncode, 0)
        self.assertEqual(b"keep", out.read_bytes())

    def test_bad_manifest_or_data(self):
        self.dataset(lambda m: m["counts"].update(accepted=3, rejected=1))
        with self.assertRaisesRegex(ValueError, "complete"):
            docks.build(self.root)
        self.dataset()
        (self.root / "data.jsonl").write_bytes(b"")
        with self.assertRaisesRegex(ValueError, "manifest"):
            docks.build(self.root)
        self.rows.pop()
        self.dataset()
        with self.assertRaisesRegex(ValueError, "count"):
            docks.build(self.root)

    def test_modified_task(self):
        original = self.rows[0]
        for field in ({"gate": ["true"]}, {"id": "docks-move"}, {"prompt": "omit the instructions"},
                      {"prompt": "bad\0Do not run git."}, {"retry": "other"}):
            self.rows[0] = dict(original, **field)
            self.dataset()
            with self.assertRaisesRegex(ValueError, "unexpected task"):
                docks.build(self.root)
        self.rows[0] = original
        self.dataset()
        data = self.root / "data.jsonl"
        payload = data.read_bytes().replace(b'{"id":', b'{"id":"docks-cancel","id":', 1)
        data.write_bytes(payload)
        path = self.root / "manifest.json"
        manifest = json.loads(path.read_bytes())
        manifest["files"]["data.jsonl"]["sha256"] = hashlib.sha256(payload).hexdigest()
        path.write_text(json.dumps(manifest), encoding="utf-8")
        with self.assertRaisesRegex(ValueError, "duplicate"):
            docks.build(self.root)
