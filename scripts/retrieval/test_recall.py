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

    def test_independent(self):
        events, queries = recall.independent()
        self.assertEqual(len(events), 48)
        self.assertEqual(len(queries), 144)
        self.assertEqual({e[0] for e in events}, {"ada", "hrn", "claude", "codex"})
        self.assertEqual(len({q.casefold() for q, _ in queries}), 144)
        for i, event in enumerate(events):
            self.assertEqual([w for _, w in queries[i*3:i*3+3]], [i, i, None])
            self.assertIn(queries[i*3][0].lower(), event[3].lower())

    def test_independent_scores(self):
        triple = [(0, [0]), (0, [3, 0]), (None, [])]
        other = [(0, [0]), (0, []), (None, [2, 4])]
        result = recall.independent_score((triple + other + triple) * 2)
        self.assertEqual(result["exact_ranks"], [1, 1, 1] * 2)
        self.assertEqual(result["paraphrase_ranks"], [2, 0, 2] * 2)
        self.assertEqual(result["abstained"], [True, False, True] * 2)
        self.assertEqual(result["exact"]["top1_accuracy"], 1)
        self.assertEqual(result["paraphrase"]["recall_at_3"], 2/3)
        self.assertEqual(result["paraphrase"]["mrr"], 1/3)
        self.assertEqual(result["no_answer_accuracy"], 2/3)
        self.assertEqual(result["false_returns"], 2)
        self.assertEqual(result["recall_at_3"], 5/6)
        for invalid in [[], triple[:-1], triple[::-1], [(1, []), (0, []), (None, [])]]:
            with self.assertRaises(ValueError):
                recall.independent_score(invalid)

    def test_independent_rank_alignment(self):
        first = [(0, [0]), (0, [1, 2, 0]), (None, []),
                 (1, [0]), (1, [0, 2, 3, 1]), (None, [1])]
        second = [(0, [1, 0]), (0, []), (None, [2]),
                  (1, [0, 2, 1]), (1, [1]), (None, [3])]
        result = recall.independent_score(first + second)
        self.assertEqual(result["exact_ranks"], [1, 0, 2, 3])
        self.assertEqual(result["paraphrase_ranks"], [3, 4, 0, 1])
        self.assertEqual(result["abstained"], [True, False, False, False])

    def test_units(self):
        events, queries = recall.independent("units")
        self.assertEqual(events[0][3], "The scanner stores each passport image at 600 pixels across")
        self.assertEqual(queries[:3], [
            ("passport image", 0),
            ("what is the width of a scanned passport in pixels", 0),
            ("how many passport images are stored", None),
        ])
        for agent in ("ada", "hrn", "claude", "codex"):
            self.assertEqual(sum(event[0] == agent for event in events), 12)
        for name in ("independent", "validation", "support"):
            old, earlier = recall.independent(name)
            self.assertTrue({row[3].casefold() for row in old}.isdisjoint(row[3].casefold() for row in events))
            self.assertTrue({q.casefold() for q, _ in earlier}.isdisjoint(q.casefold() for q, _ in queries))

    def test_support(self):
        events, queries = recall.independent("support")
        self.assertEqual(len(events), 48)
        self.assertEqual(len(queries), 144)
        for agent in ("ada", "hrn", "claude", "codex"):
            self.assertEqual(sum(row[0] == agent for row in events), 12)
        for name in ("independent", "validation"):
            previous, earlier = recall.independent(name)
            self.assertTrue({row[3].casefold() for row in previous}.isdisjoint(row[3].casefold() for row in events))
            self.assertTrue({q.casefold() for q, _ in earlier}.isdisjoint(q.casefold() for q, _ in queries))

    def test_validation(self):
        events, queries = recall.independent("validation")
        previous, earlier = recall.independent()
        self.assertEqual(len(events), 48)
        self.assertEqual(len(queries), 144)
        self.assertTrue({row[3] for row in previous}.isdisjoint(row[3] for row in events))
        self.assertTrue({q for q, _ in earlier}.isdisjoint(q for q, _ in queries))
        with self.assertRaises(ValueError):
            recall.independent("../other")

    def test_cli_selects_separate_corpus_after_smoke(self):
        import io
        import json
        from unittest.mock import patch, call, ANY

        for corpus, flags, repeats in (("independent", [], 3), ("validation", ["validation", "--repeats", "1"], 1),
                                       ("support", ["support"], 3), ("units", ["units"], 3)):
            args = ["recall.py", "--ada", __file__, "--hybrid", "--independent", *flags]
            with patch("sys.argv", args), patch("sys.stdout", new_callable=io.StringIO) as out, \
                    patch.object(recall, "Replay", autospec=True) as replay, patch.object(recall, "prepare") as prepare:
                run = replay.return_value
                run.root = "mock"
                run.measure.return_value = {"mock": True}
                recall.main()
                result = json.loads(out.getvalue())
                self.assertEqual(result["corpus"], corpus)
                self.assertEqual(set(result["independent"]), {"legacy", "search", "hybrid"})
                self.assertEqual(replay.call_count, 2)
                self.assertNotEqual(replay.call_args_list[0].args[1], replay.call_args_list[1].args[1])
                run.guards.assert_called_once()
                run.correction.assert_called_once()
                events, queries = recall.independent(corpus)
                self.assertEqual(prepare.call_args, call(ANY, events, True))
                modes = ["legacy", "search", "hybrid"]
                smoke, original = recall.cases()
                self.assertEqual(run.measure.call_args_list,
                                 [call(mode, smoke, original, ANY, repeats) for mode in modes] +
                                 [call(mode, events, queries, ANY, repeats, recall.independent_score)
                                  for mode in modes])

    def test_measure_repeats_independent_queries(self):
        from pathlib import Path
        from tempfile import TemporaryDirectory
        events, queries = recall.independent("validation")
        queries = queries[:3]
        calls = []

        def search(query, *, legacy, metrics):
            self.assertTrue(legacy)
            calls.append(query)
            metrics.append((1, 2, 3))
            if query == queries[2][0]:
                return ""
            return ("session:demo#0  session  2026-01-01T00:00:00Z  "
                    "excerpt of an earlier message from the user\n> " + events[0][3] + "\n")

        with TemporaryDirectory() as tmp:
            replay = recall.Replay("unused", Path(tmp))
            replay.call = search
            result = replay.measure("legacy", events, queries, {}, 3, recall.independent_score)
        self.assertEqual(calls, [query for query, _ in queries] * 3)
        self.assertEqual(result["queries"], 9)
        self.assertEqual(result["citations"], 6)
        self.assertEqual(result["no_answer_accuracy"], 1)
        self.assertEqual(result["paraphrase"]["recall_at_3"], 1)

    def test_measure_preserves_changing_ranks(self):
        from pathlib import Path
        from tempfile import TemporaryDirectory
        events, queries = recall.independent("support")
        queries = queries[:6]
        calls = []
        replies = iter([[0], [1, 0], [], [0], [1], [1],
                        [1, 0], [], [0], [1], [0, 1], [0]])

        def search(query, *, legacy, metrics):
            self.assertTrue(legacy)
            calls.append(query)
            metrics.append((1, 2, 3))
            return "\n\n".join(
                f"session:demo#{i}  session  2026-01-01T00:00:0{i}Z  "
                f"excerpt of an earlier message from the user\n> {events[i][3]}"
                for i in next(replies))

        with TemporaryDirectory() as tmp:
            replay = recall.Replay("unused", Path(tmp))
            replay.call = search
            result = replay.measure("legacy", events, queries, {}, 2, recall.independent_score)
        self.assertEqual(calls, [query for query, _ in queries] * 2)
        self.assertEqual(result["exact_ranks"], [1, 0, 2, 1])
        self.assertEqual(result["paraphrase_ranks"], [2, 1, 0, 2])
        self.assertEqual(result["abstained"], [True, False, False, False])
