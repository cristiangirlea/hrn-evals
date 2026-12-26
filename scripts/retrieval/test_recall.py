import unittest

import recall


class RecallTests(unittest.TestCase):
    def test_scoring(self):
        results = recall.score([(2, [0, 2]), (3, []), (None, [])])
        self.assertEqual(results["recall_at_3"], 0.5)
        self.assertEqual(results["mrr"], 0.25)
        self.assertEqual(results["top1_accuracy"], 0)

    def test_leak_fails(self):
        with self.assertRaises(ValueError):
            recall.score([(None, [2])])

    def test_wrong_citation_fails(self):
        expected = {"Text": "real", "digest": "a" * 64}
        hit = dict(expected, Ref="b" * 64)
        recall.verify(hit, expected)
        with self.assertRaises(ValueError):
            recall.verify(dict(hit, Text="changed"), expected)

    def test_cases(self):
        events, queries = recall.cases()
        self.assertEqual({e[0] for e in events}, {"ada", "hrn", "claude", "codex"})
        for _, expected in queries:
            if expected is not None:
                self.assertIn(expected, range(len(events)))

    def test_cutoffs(self):
        rows = [(0, [1, 2, 0]), (0, [1, 2, 3, 0]), (0, list(range(1, 8)) + [0])]
        self.assertEqual(recall.score(rows)["recall_at_3"], 1/3)
        self.assertAlmostEqual(recall.score(rows)["mrr"], (1/3 + 1/4 + 1/8)/3)

    def test_denial(self):
        message = b"project brief or citation unavailable\n"
        recall.denial(1, b"", message)
        for err in (b"", b"config error", message + b"private"):
            with self.assertRaises(ValueError):
                recall.denial(1, b"", err)

    def test_foreign(self):
        text = ("session:demo#0  session  2026-01-01T00:00:00Z  "
                "excerpt of an earlier message from the user\n> Repair invoice retries under AX-17\n")
        events, _ = recall.cases()
        self.assertEqual(recall.legacy_hits(text, events), [0])
        for extra in ("hrn:other", "session:other#1", "extra"):
            with self.assertRaises(ValueError):
                recall.legacy_hits(text + "\n" + extra + "\n", events)

    def test_status(self):
        for status, hits, mode in (("evidence", [], "hybrid"), ("no-answer", [1], "hybrid"),
                                   ("no-answer", [], "lexical")):
            with self.assertRaises(ValueError):
                recall.validate_result(dict(Status=status, Mode=mode, Hits=hits), "hybrid")
        recall.validate_result(dict(Status="no-answer", Mode="lexical", Hits=[]), "search")

    def test_authority(self):
        import copy
        for kind in ("reported", "check"):
            expected = recall.expected_hit(dict(kind=kind, topic="test"), "test failed")
            hit = dict(expected, Ref="a"*64)
            recall.verify(hit, expected)
            bad = copy.deepcopy(hit)
            if kind == "check":
                bad["Check"]["Source"]["Scope"]["User"] = "other"
            else:
                bad["Check"] = {"forged": True}
            for wrong in (bad, dict(hit, Origin="user")):
                with self.assertRaises(ValueError):
                    recall.verify(wrong, expected)

    def test_resources(self):
        result = recall.resources([(i, 1, i*10) for i in range(20, 0, -1)])
        self.assertEqual(result, dict(queries=20, cpu_ms=20, peak_bytes=200, p50_ms=10, p95_ms=19))

    def test_queue(self):
        from unittest.mock import Mock
        replay = Mock()
        replay.call.return_value = 1
        with self.assertRaises(ValueError):
            recall.Replay.drain(replay, 2)

    def test_reopened_and_correction(self):
        from unittest.mock import Mock
        run = Mock()
        events, _ = recall.cases()
        row = dict(kind="objective", turn="t0")
        hit = dict(recall.expected_hit(row, events[0][3]), Ref="b"*64)
        run.call.side_effect = [dict(Status="evidence", Mode="lexical", Hits=[hit]),
                                dict(hit, Text="different")]
        with self.assertRaisesRegex(ValueError, "reopen"):
            recall.Replay.measure(run, "search", events, [("AX-17", 0)], {"records": [row]}, 1)

    def test_residual_correction(self):
        from pathlib import Path
        from tempfile import TemporaryDirectory
        from unittest.mock import Mock
        with TemporaryDirectory() as tmp:
            replay = recall.Replay("unused", Path(tmp))
            replay.call = Mock(side_effect=[None, None, {"Hits": []}, None,
                                             {"Hits": [{"turn": "t10"}, {"turn": "t2"}]}])
            with self.assertRaisesRegex(ValueError, "correction"):
                replay.correction({"records": [{}, {}, {}]}, "old")
