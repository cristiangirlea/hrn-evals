from copy import deepcopy
import hashlib
import io
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from types import SimpleNamespace
from unittest.mock import Mock, patch

import evidence
import replay

# An example policy for these tests, not a calibrated recommendation.
POLICY = (0.7, 0.1)


def item(ref, cosine, keyword=None, semantic=None):
    return {"id": ref, "cosine": cosine, "keyword_rank": keyword, "semantic_rank": semantic}


def packet(inputs, **rows):
    return {"format": "hybrid-v1", "input_sha256": evidence.digest(inputs),
            "rows": {key: rows.get(key, []) for key in inputs}}


class EvidenceTest(unittest.TestCase):
    def setUp(self):
        self.inputs = {"q": {"query": "Q?", "passages": dict.fromkeys("abcd", "line")}}

    def pick(self, *candidates, policy=POLICY):
        return evidence.verify(self.inputs, packet(self.inputs, q=list(candidates)), *policy)["q"]

    def rejects(self, data, message="", inputs=None):
        with self.assertRaisesRegex(ValueError, message):
            evidence.verify(inputs or self.inputs, data, *POLICY)

    def test_empty_export(self):
        self.assertEqual(evidence.verify({}, packet({}), *POLICY), {})

    def test_only_passage_spans_can_beat_no_answer(self):
        sequence = [None, 0, None, 1, 1, None]
        start, end = [2, 20, 0, 3, 0, 0], [2, 20, 0, 0, 1, 0]
        self.assertFalse(evidence.answerable(sequence, start, end))  # null tie
        end[4] = 2
        self.assertTrue(evidence.answerable(sequence, start, end))
        self.assertFalse(evidence.answerable(sequence, end, start))  # reversed
        for size in (30, 31):
            scores = [2, 3] + [0] * (size - 1)
            ends = [2] + [0] * (size - 1) + [2]
            self.assertEqual(evidence.answerable([None] + [1] * size, scores, ends), size == 30)
        for bad in ([], start[:-1], [float("nan")] * 6):
            with self.assertRaises(ValueError):
                evidence.answerable(sequence, bad, end)

    def test_reader_can_only_remove_a_pick(self):
        inputs = {"q": {"query": "Where?", "passages": {"a": "South.", "b": "North."}},
                  "missing": {"query": "Other?", "passages": {}}}
        selected = {"q": ["a"], "missing": []}
        for decision in (True, False):
            reader = Mock(return_value=decision)
            result = evidence.check_answers(inputs, selected, reader)
            self.assertEqual(result, {"q": ["a"] if decision else [], "missing": []})
            reader.assert_called_once_with("Where?", "South.")

    def test_reader_checks_files_before_loading(self):
        with tempfile.TemporaryDirectory() as root:
            directory = Path(root)
            with self.assertRaises(OSError):
                evidence.load_reader(directory)
            (directory / "tokenizer.json").write_bytes(b"fake")
            with self.assertRaisesRegex(ValueError, "digest"):
                evidence.load_reader(directory)
            (directory / "model_quantized.onnx").write_bytes(b"wrong")
            with patch.object(evidence, "TOKENIZER_SHA", hashlib.sha256(b"fake").hexdigest()):
                with self.assertRaisesRegex(ValueError, "model_quantized"):
                    evidence.load_reader(directory)

    def test_optional_reader_runtime(self):
        fake = Mock()
        fake.Tokenizer.from_str.return_value.encode.return_value = SimpleNamespace(
            ids=[0, 1, 2, 3, 4], attention_mask=[1]*5, sequence_ids=[None, 0, None, 1, 1])
        session = fake.InferenceSession.return_value
        start, end = Mock(), Mock()
        start.tolist.return_value = [2, 10, 0, 3, 0]
        end.tolist.return_value = [2, 10, 0, 0, 3]
        session.run.return_value = [[start], [end]]
        with tempfile.TemporaryDirectory() as root, patch.dict(
                sys.modules, {"numpy": fake, "onnxruntime": fake, "tokenizers": fake}), patch.multiple(
                evidence, TOKENIZER_SHA=hashlib.sha256(b"x").hexdigest(),
                MODEL_SHA=hashlib.sha256(b"model").hexdigest()):
            directory = Path(root)
            (directory / "tokenizer.json").write_bytes(b"x")
            (directory / "model_quantized.onnx").write_bytes(b"model")
            supports = evidence.load_reader(directory)
            self.assertTrue(supports("Where?", "South."))
            fake.Tokenizer.from_str.assert_called_once_with("x")
            fake.Tokenizer.from_str.return_value.encode.assert_called_once_with("Where?", "South.")
            self.assertEqual(fake.InferenceSession.call_args.args[0], b"model")
            self.assertEqual(session.run.call_args.args[0], ["start_logits", "end_logits"])
            session.run.side_effect = RuntimeError("private text")
            with self.assertRaisesRegex(ValueError, "^local reader failed .RuntimeError.$"):
                supports("Where?", "South.")
            fake.Tokenizer.from_str.return_value.encode.return_value.ids = [0] * 513
            self.assertFalse(supports("Where?", "South."))
            fake.InferenceSession.side_effect = RuntimeError()
            with self.assertRaisesRegex(ValueError, "cannot load"):
                evidence.load_reader(directory)


    def test_cli_reader_can_veto(self):
        data = packet(self.inputs, q=[item("a", 0.9, 1, 1), item("b", 0.5, 2, 2)])
        with tempfile.TemporaryDirectory() as root:
            path = Path(root) / "scope.json"
            path.write_text(json.dumps(self.inputs), encoding="utf-8")
            argv = ["evidence.py", "--inputs", str(path), "--qa-dir", root,
                    "--min-cosine", "0.7", "--min-margin", "0.1"]
            stream = io.TextIOWrapper(io.BytesIO(json.dumps(data).encode()))
            reader = Mock(return_value=False)
            with patch.object(sys, "argv", argv), patch.object(sys, "stdin", stream), \
                    patch.object(sys, "stdout", new_callable=io.StringIO) as stdout, \
                    patch.object(evidence, "load_reader", return_value=reader) as load:
                evidence.main()
                load.assert_called_once_with(Path(root))
                reader.assert_called_once_with("Q?", "line")
                self.assertEqual(json.loads(stdout.getvalue()), {"q": []})

    def test_wire_digest(self):
        inputs = {"q": {"query": "Café?", "passages": {"b": "B", "a": "A"}}}
        self.assertEqual(evidence.digest(inputs),
                         evidence.digest({"q": {"passages": {"a": "A", "b": "B"}, "query": "Café?"}}))
        raw = rb'{"q":{"passages":{"a":"A","b":"B"},"query":"Caf\u00e9?"}}'
        self.assertEqual(evidence.digest(inputs), evidence.hashlib.sha256(raw).hexdigest())

    def test_closest_candidate_wins_over_fused_order(self):
        rows = [item("b", 0.5, 1, 3), item("c", 0.6, 2, 2), item("a", 0.9, None, 1)]
        self.assertEqual(self.pick(*rows), ["a"])
        self.assertEqual(self.pick(*reversed(rows)), ["a"])

    def test_unsupported_or_missing_candidates_abstain(self):
        self.assertEqual(self.pick(), [])
        self.assertEqual(self.pick(item("a", 0.4, 1, 1), item("b", 0.1, 2, 2)), [])

    def test_inclusive_boundaries(self):
        rows = item("a", 0.9, 1, 1), item("b", 0.8, 2, 2)
        self.assertEqual(self.pick(*rows, policy=(0.9, 0.1)), ["a"])
        self.assertEqual(self.pick(*rows, policy=(0.900001, 0.1)), [])
        self.assertEqual(self.pick(*rows, policy=(0.9, 0.100001)), [])
        extremes = item("a", 1, 1, 1), item("b", -1, 2, 2)
        self.assertEqual(self.pick(*extremes, policy=(1, 2)), ["a"])
        self.assertEqual(self.pick(item("a", -1, 1, 1), policy=(-1, 0)), ["a"])

    def test_ties_abstain_at_any_margin(self):
        for other in (0.9, 0.9 - 1e-13):
            for policy in ((-1, 0), POLICY):
                with self.subTest(other=other, policy=policy):
                    self.assertEqual(self.pick(item("a", 0.9, 1, 1), item("b", other, 2, 2), policy=policy), [])
        # A tie for second place leaves the winner clear.
        self.assertEqual(self.pick(item("c", 0.5, 1, 3), item("b", 0.5, 2, 2), item("a", 0.9, 3, 1)), ["a"])

    def test_margin_needs_the_real_runner_up(self):
        best = item("a", 0.9, 1, 1)
        for rows in ([best], [best, item("b", 0.1, 2, 3)], [best, item("b", 0.1, 2)]):
            with self.subTest(rows=rows):
                self.assertEqual(self.pick(*rows), [])
                self.assertEqual(self.pick(*rows, policy=(0.7, 0)), ["a"])

    def test_closer_unlisted_passage_abstains(self):
        for rows in ([item("a", 0.9, 1, 2), item("b", 0.1, 2, 3)], [item("a", 0.9, 1)]):
            with self.subTest(rows=rows):
                self.assertEqual(self.pick(*rows, policy=(0.7, 0)), [])

    def test_blank_or_punctuation_query_abstains_but_is_still_checked(self):
        rows = item("a", 0.9, 1, 1), item("b", 0.1, 2, 2)
        for query in ("", " \t", "?!", "___"):
            self.inputs["q"]["query"] = query
            with self.subTest(query=query):
                self.assertEqual(self.pick(*rows), [])
                self.rejects(packet(self.inputs, q=[item("x", 0.9, 1, 1)]), "allowed")
        self.inputs["q"]["query"] = "é?"
        self.assertEqual(self.pick(*rows), ["a"])

    def test_conflicting_ranks(self):
        for rows in ([item("a", 0.8, 1, 1), item("b", 0.9, 2, 2)],
                     [item("a", 0.8, 1, 1), item("b", 0.9, 2)]):
            self.rejects(packet(self.inputs, q=rows), "contradict")
        for field, rows in (("id", [item("a", 0.9, 1, 1), item("a", 0.8, 2, 2)]),
                            ("keyword_rank", [item("a", 0.9, 1, 1), item("b", 0.8, 1, 2)]),
                            ("semantic_rank", [item("a", 0.9, 1, 1), item("b", 0.8, 2, 1)])):
            self.rejects(packet(self.inputs, q=rows), f"repeated {field}")

    def test_malformed_candidates(self):
        good = item("a", 0.9, 1, 1)
        for field, values in (
                ("id", [None, 1, [], "", "A"]),
                ("cosine", [None, True, "0.9", [], 1.000001, -1.000001, 10**400,
                            float("nan"), float("inf"), -float("inf")]),
                ("keyword_rank", [True, 0, -1, 4, 1.0, "1", []]),
                ("semantic_rank", [False, 0, -1, 4, 1.0, "1", {}])):
            for value in values:
                with self.subTest(field=field, value=value):
                    self.rejects(packet(self.inputs, q=[{**good, field: value}]), "'q'")
        short = {key: good[key] for key in ("id", "cosine", "keyword_rank")}
        for row in (None, {}, "a", [None], ["a"], [short], [{**good, "label": "a"}], [item("a", 0.9)],
                    [item(ref, 0.5, n if n < 4 else None, n if n < 4 else 1) for n, ref in enumerate("abcd", 1)]):
            with self.subTest(row=row):
                self.rejects(packet(self.inputs, q=row), "'q'")

    def test_malformed_packet(self):
        good = packet(self.inputs)
        for bad in (None, [], {}, {**good, "labels": {}}, {**good, "format": "hybrid-v2"},
                    {**good, "input_sha256": None}, {**good, "input_sha256": good["input_sha256"].upper()},
                    {**good, "rows": []}, {**good, "rows": {}}, {**good, "rows": {"q": [], "extra": []}}):
            with self.subTest(bad=bad):
                self.rejects(bad)

    def test_malformed_inputs(self):
        case = self.inputs["q"]
        for bad in ([], {"q": None}, {"q": {"query": "Q?"}}, {"q": {**case, "label": "a"}},
                    {"q": {**case, "query": None}}, {"q": {**case, "passages": ["a"]}},
                    {"q": {**case, "passages": {"a": 1}}}):
            with self.subTest(bad=bad), self.assertRaises(ValueError):
                evidence.verify(bad, {"format": "hybrid-v1", "input_sha256": evidence.digest(bad),
                                      "rows": {"q": []}}, *POLICY)

    def test_stale_or_tampered_scope(self):
        inputs = replay.prepare(replay.load("cases.json"))
        data = packet(inputs, a1=[item("atlas/r4/ops:2", 0.9, 1, 1)])
        for change in ("query", "text", "added", "removed"):
            changed = deepcopy(inputs)
            passages = changed["a1"]["passages"]
            if change == "query":
                changed["a1"]["query"] += " "
            elif change == "text":
                passages["atlas/r4/ops:2"] += " "
            elif change == "added":
                passages["atlas/r4/private:1"] = "The import journal retention is 30 days."
            else:
                del passages["atlas/r4/queues:1"]
            with self.subTest(change=change):
                self.rejects(data, "does not match", changed)
        # A matching digest does not widen the scope to another project, revision or source.
        for ref in ("brio/r2/ops:2", "atlas/r3/ops:2", "atlas/r4/private:1"):
            with self.subTest(ref=ref):
                self.rejects(packet(inputs, a1=[item(ref, 0.9, 1, 1)]), "allowed", inputs)

    def test_policy_bounds(self):
        for policy in ((1.1, 0), (-1.1, 0), (float("nan"), 0), (0, -0.1), (0, 2.1), (0, float("nan"))):
            with self.subTest(policy=policy), self.assertRaisesRegex(ValueError, "finite"):
                self.pick(policy=policy)

    def test_development_subset_is_verified_alone(self):
        spec = replay.load("projects.json")
        inputs = replay.prepare(spec)
        development = replay.prepare({k: v for k, v in spec.items() if v["split"] == "development"})
        self.assertEqual(len(development), 16)
        first, second, *_ = development["c1"]["passages"]
        data = packet(development, c1=[item(first, 0.9, 1, 1), item(second, 0.8, 2, 2)])
        expected = {**dict.fromkeys(development, []), "c1": [first]}
        self.assertEqual(evidence.verify(development, data, *POLICY), expected)
        # Calibration candidates cannot be reused as the held-out comparison, or the reverse.
        self.rejects(data, "does not match", inputs)
        self.rejects(packet(inputs), "does not match", development)

    def test_cli_output_scores_and_failures_print_nothing(self):
        spec = replay.load("cases.json")
        inputs = replay.prepare(spec)
        good = json.dumps(packet(inputs, a1=[item("atlas/r4/ops:1", 0.8, 1, 2), item("atlas/r4/ops:2", 0.9, 2, 1)]))
        flags = ["--min-cosine", "0.9", "--min-margin", "0.1"]
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "scoped export.json"
            path.write_text(json.dumps(inputs, indent=2), encoding="utf-8")

            def run(raw, *args, source=path):
                return subprocess.run([sys.executable, "-B", evidence.__file__, "--inputs", source, *args],
                                      input=raw, text=True, capture_output=True)

            result = run(good, *flags)
            self.assertEqual(result.returncode, 0, result.stderr)
            rows = json.loads(result.stdout)
            self.assertEqual(rows, {**dict.fromkeys(inputs, []), "a1": ["atlas/r4/ops:2"]})
            report = replay.score(spec, inputs, replay.load("labels.json"), rows)
            self.assertEqual((report["development"]["hits"], report["development"]["returned"]), (1, 1))

            for data in (good, json.dumps(packet(inputs))):
                result = run(data, *flags, "--qa-dir", directory)
                self.assertEqual((result.returncode, result.stdout), (2, ""))
                self.assertIn("tokenizer.json", result.stderr)

            duplicate = Path(directory) / "duplicate.json"
            duplicate.write_text('{"a1": {}, ' + json.dumps(inputs)[1:], encoding="utf-8")
            for raw, args, source in (
                    ("broken", flags, path), ("[" * 100000, flags, path),
                    (r'{"\u001b": 1, "\u001b": 2}', flags, path),
                    (good.replace("0.9", "NaN"), flags, path), (good.replace("0.9", "1e999"), flags, path),
                    (good, flags[:2], path), (good, flags[2:], path),
                    (good, ["--min-cosine", "nan", *flags[2:]], path),
                    (good, [*flags[:2], "--min-margin", "inf"], path),
                    (good, flags, duplicate), (good, flags, Path(directory) / "absent.json")):
                with self.subTest(raw=raw[:30], args=args, source=source.name):
                    result = run(raw, *args, source=source)
                    self.assertEqual(result.returncode, 2, result.stderr)
                    self.assertEqual(result.stdout, "")
                    self.assertNotIn("Traceback", result.stderr)
                    self.assertNotIn("\x1b", result.stderr)


if __name__ == "__main__":
    unittest.main()
