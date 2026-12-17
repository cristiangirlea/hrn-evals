import hashlib
import io
import json
from pathlib import Path
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch

import hybrid
import replay
import semantic


def vector(x, y):
    return [x, y] + [0] * (semantic.DIMENSIONS - 2)


def embedder(known):
    return Mock(side_effect=lambda texts: [known[text] for text in texts])


def case(query, passages):
    return {"query": query, "passages": passages}


def candidate(ref, cosine, keyword, meaning):
    return {"id": ref, "cosine": cosine, "keyword_rank": keyword, "semantic_rank": meaning}


class HybridTest(unittest.TestCase):
    def test_packet_has_fused_order_component_ranks_and_digest(self):
        inputs = {"q": case("retry", {"z": "two", "b": "retry caf\u00e9", "a": "one"})}
        embed = embedder({"retry": vector(2, 0), "two": vector(5, 0),
                          "retry caf\u00e9": vector(4, 3), "one": vector(3, 4)})
        canonical = (rb'{"q":{"passages":{"a":"one","b":"retry caf\u00e9","z":"two"},'
                     rb'"query":"retry"}}')
        self.assertEqual(hybrid.rankings(inputs, embed), {
            "format": "hybrid-v1",
            "input_sha256": hashlib.sha256(canonical).hexdigest(),
            "rows": {"q": [candidate("b", 0.8, 1, 2), candidate("z", 1.0, None, 1),
                           candidate("a", 0.6, None, 3)]},
        })

    def test_single_source_hits_tie_by_id_and_stop_at_three(self):
        known = {"delay?": vector(1, 0), "delay": vector(0, 1), "one": vector(4, 3),
                 "two": vector(3, 4), "three": vector(5, 12)}
        inputs = {"q": case("delay?", {"d": "three", "c": "two", "b": "one", "a": "delay"})}
        # The only keyword hit is last by cosine. It ties with the first semantic hit.
        self.assertEqual(hybrid.rankings(inputs, embedder(known))["rows"]["q"], [
            candidate("a", 0.0, 1, None), candidate("b", 0.8, None, 1), candidate("c", 0.6, None, 2),
        ])

    def test_repeated_passages_are_embedded_once_and_tie_by_id(self):
        packets = []
        for ids in ("zmab", "bamz"):
            embed = embedder({"retry?": vector(1, 0), "retry": vector(1, 0)})
            packets.append(hybrid.rankings({"q": case("retry?", dict.fromkeys(ids, "retry"))}, embed))
            embed.assert_called_once_with(["retry?", "retry"])
        self.assertEqual(packets[0], packets[1])
        self.assertEqual(packets[0]["rows"]["q"],
                         [candidate(ref, 1.0, rank, rank) for rank, ref in enumerate("abm", 1)])

    def test_cache_does_not_widen_scope(self):
        known = {"retry": vector(1, 0), "retry delay": vector(1, 0),
                 "shared retry": vector(1, 0), "other": vector(0, 1)}
        embed = embedder(known)
        rows = hybrid.rankings({
            "q1": case("retry", {"one/a": "shared retry"}),
            "q2": case("retry delay", {"two/a": "shared retry", "two/b": "other"}),
            "q3": case("retry", {"two/b": "other"}),
        }, embed)["rows"]
        self.assertEqual({key: [row["id"] for row in row_list] for key, row_list in rows.items()},
                         {"q1": ["one/a"], "q2": ["two/a", "two/b"], "q3": ["two/b"]})
        self.assertEqual([call.args[0] for call in embed.call_args_list],
                         [["retry", "shared retry"], ["retry delay", "other"]])

    def test_question_order_does_not_change_embedding_batches(self):
        cases = {"a": case("first", {"a": "shared"}),
                 "b": case("second", {"b": "shared", "c": "more"})}
        known = dict.fromkeys(["first", "second", "shared", "more"], vector(1, 0))
        left, right = embedder(known), embedder(known)
        self.assertEqual(hybrid.rankings(cases, left),
                         hybrid.rankings(dict(reversed(cases.items())), right))
        self.assertEqual(left.call_args_list, right.call_args_list)

    def test_abstains_without_embedding(self):
        embed = Mock()
        self.assertEqual(hybrid.rankings({}, embed)["rows"], {})
        inputs = {"empty": case("", {"a": "text"}), "blank": case(" \n", {"a": "text"}),
                  "marks": case("...?", {"a": "...?"}), "underscore": case("__", {"a": "__"}),
                  "scope": case("text", {})}
        self.assertEqual(hybrid.rankings(inputs, embed)["rows"], {key: [] for key in inputs})
        embed.assert_not_called()

    def test_malformed_input_is_rejected_before_any_embedding(self):
        valid = case("text", {"a": "text"})
        for bad in (None, [], "text", {"q": None}, {"q": {}}, {"q": {"query": "text"}},
                    {"q": case(1, {})}, {"q": case("text", [])}, {"q": case("text", {"a": 1})},
                    {"q": {**valid, "label": None}}, {"ok": valid, "q": case("text", None)}):
            embed = Mock()
            with self.subTest(bad=bad), self.assertRaises(ValueError):
                hybrid.rankings(bad, embed)
            embed.assert_not_called()

    def test_bad_model_output_is_an_error(self):
        valid = vector(1, 0)
        for bad in (None, {}, [valid], [valid] * 3, [valid, []], [valid, vector("1", 0)],
                    [valid, vector(float("nan"), 0)], [valid, vector(0, 0)]):
            with self.subTest(bad=bad), self.assertRaises(ValueError):
                hybrid.rankings({"q": case("query", {"a": "text"})}, Mock(return_value=bad))


class HybridCLITest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        (self.root / "embed").mkdir()
        for file in ("tokenizer.json", "model.onnx"):
            (self.root / "embed" / file).touch()
        self.tasks = SimpleNamespace(
            validate=Mock(side_effect=lambda task, payload: payload),
            execute=Mock(side_effect=lambda task, payload, *_: {
                "model": semantic.MODELS["onnx"], "dimensions": semantic.DIMENSIONS,
                "vectors": [vector(1, 0)] * len(payload["texts"]),
            }),
        )

    def run_cli(self, raw, *args, model_dir=None):
        argv = ["hybrid.py", "--model-dir", str(model_dir or self.root), *args]
        code = 0
        with patch.object(semantic, "import_module", return_value=self.tasks), \
                patch.object(sys, "argv", argv), \
                patch.object(sys, "stdin", io.TextIOWrapper(io.BytesIO(raw), encoding="ascii")), \
                patch.object(sys, "stdout", new_callable=io.StringIO) as stdout, \
                patch.object(sys, "stderr", new_callable=io.StringIO) as stderr:
            try:
                hybrid.main()
            except SystemExit as exc:
                code = exc.code
        return code, stdout.getvalue(), stderr.getvalue()

    def test_packet_and_scorer_ids_from_the_original_export(self):
        spec = replay.load("cases.json")
        inputs = replay.prepare(spec)
        raw = json.dumps(inputs).encode()
        code, out, err = self.run_cli(raw)
        self.assertEqual(code, 0, err)
        packet = json.loads(out)
        self.assertEqual(packet.keys(), {"format", "input_sha256", "rows"})
        self.assertEqual(packet["rows"].keys(), inputs.keys())
        for call in self.tasks.execute.call_args_list:
            self.assertEqual((call.args[0], *call.args[2:4]), ("embed", "onnx", str(self.root)))
        # Only exported queries and passages reach the model, each of them once.
        sent = [text for call in self.tasks.execute.call_args_list for text in call.args[1]["texts"]]
        self.assertEqual(len(sent), len(set(sent)))
        self.assertEqual(set(sent), {text for row in inputs.values()
                                     for text in (row["query"], *row["passages"].values())})

        code, out, err = self.run_cli(raw, "--ids-only")
        self.assertEqual(code, 0, err)
        ids = json.loads(out)
        self.assertEqual(ids, {key: [row["id"] for row in rows] for key, rows in packet["rows"].items()})
        replay.score(spec, inputs, replay.load("labels.json"), ids)

    def test_reads_utf8_whatever_the_console_encoding(self):
        inputs = {"q": case("caf\u00e9", {"a": "caf\u00e9"})}
        code, out, err = self.run_cli(json.dumps(inputs, ensure_ascii=False).encode("utf-8"))
        self.assertEqual(code, 0, err)
        self.assertEqual(json.loads(out)["input_sha256"], hybrid.digest(inputs))
        self.assertEqual(self.tasks.execute.call_args.args[1], {"texts": ["caf\u00e9"]})

    def test_errors_leave_stdout_empty(self):
        good = json.dumps({"q": case("text", {"a": "text"})}).encode()
        for raw, model_dir, error in (
            (br'{"\u001b":{}}', None, "\\x1b"),
            (b"", None, "Expecting value"), (b'{"q":', None, "Expecting value"), (b"[]", None, "scoped export"),
            (b'{"q":{},"q":{}}', None, "duplicate key"), (b"\xff", None, "decode"),
            (good, self.root / "missing", "model.onnx"),
        ):
            with self.subTest(raw=raw, error=error):
                code, out, err = self.run_cli(raw, model_dir=model_dir)
                self.assertEqual((code, out), (2, ""))
                self.assertIn(error, err)
                self.tasks.execute.assert_not_called()
        self.tasks.execute.side_effect = RuntimeError("private path")
        code, out, err = self.run_cli(good)
        self.assertEqual((code, out), (2, ""))
        self.assertIn("onnx embedding failed (RuntimeError)", err)
        self.assertNotIn("private path", err)


if __name__ == "__main__":
    unittest.main()
