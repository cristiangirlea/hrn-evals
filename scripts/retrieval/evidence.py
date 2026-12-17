"""Select one passage per question from scored candidates, or abstain."""

import argparse
import hashlib
import json
import math
from pathlib import Path
import sys

import replay

FORMAT = "hybrid-v1"
FIELDS = {"id", "cosine", "keyword_rank", "semantic_rank"}
DIGITS = 12  # The precision semantic.py ranks at. It also keeps 0.9 - 0.8 equal to 0.1.


def digest(inputs):
    raw = json.dumps(inputs, sort_keys=True, ensure_ascii=True, separators=(",", ":"), allow_nan=False)
    return hashlib.sha256(raw.encode("ascii")).hexdigest()


def check_inputs(inputs):
    if not isinstance(inputs, dict):
        raise ValueError("inputs: expected a scoped export object")
    for key, case in inputs.items():
        if (not isinstance(case, dict) or case.keys() != {"query", "passages"}
                or not isinstance(case["query"], str) or not isinstance(case["passages"], dict)
                or any(not isinstance(text, str) for text in case["passages"].values())):
            raise ValueError(f"{key!a}: expected only a query and a passage ID to text map")


def ordered(key, candidates, passages):
    """Validate one row and return (cosine, semantic rank, ID), closest first."""
    if not isinstance(candidates, list) or len(candidates) > replay.K:
        raise ValueError(f"{key!a}: expected up to {replay.K} candidates")
    for item in candidates:
        if not isinstance(item, dict) or item.keys() != FIELDS:
            raise ValueError(f"{key!a}: missing or unexpected candidate fields")
        if not isinstance(item["id"], str) or item["id"] not in passages:
            raise ValueError(f"{key!a}: candidate is not an allowed passage")
        if type(item["cosine"]) not in (int, float) or not -1 <= item["cosine"] <= 1:
            raise ValueError(f"{key!a}: expected a finite cosine between -1 and 1")
        ranks = [item[lane] for lane in ("keyword_rank", "semantic_rank") if item[lane] is not None]
        if not ranks or any(type(rank) is not int or not 1 <= rank <= replay.K for rank in ranks):
            raise ValueError(f"{key!a}: expected a rank from 1 to {replay.K} in at least one list")
    for field in ("id", "keyword_rank", "semantic_rank"):
        values = [item[field] for item in candidates if item[field] is not None]
        if len(values) != len(set(values)):
            raise ValueError(f"{key!a}: repeated {field}")

    rows = [(round(item["cosine"], DIGITS), item["semantic_rank"], item["id"]) for item in candidates]
    rows.sort(key=lambda row: (row[1] or replay.K + 1, -row[0]))
    cosines = [row[0] for row in rows]
    if cosines != sorted(cosines, reverse=True):
        raise ValueError(f"{key!a}: semantic ranks contradict the cosines")
    return rows


def select(rows, min_cosine, min_margin):
    if not rows:
        return []
    cosine, rank, ref = rows[0]
    # Without semantic rank 1, an unlisted passage may be at least as close.
    if rank != 1 or cosine < min_cosine:
        return []
    if len(rows) > 1:
        gap = round(cosine - rows[1][0], DIGITS)
        if gap <= 0 or gap < min_margin:
            return []
    # Likewise, only semantic rank 2 can show how far away the next passage is.
    if min_margin > 0 and (len(rows) < 2 or rows[1][1] != 2):
        return []
    return [ref]


def verify(inputs, packet, min_cosine, min_margin):
    if not -1 <= min_cosine <= 1:
        raise ValueError("--min-cosine must be finite and between -1 and 1")
    if not 0 <= min_margin <= 2:
        raise ValueError("--min-margin must be finite and between 0 and 2")
    check_inputs(inputs)
    if not isinstance(packet, dict) or packet.keys() != {"format", "input_sha256", "rows"}:
        raise ValueError("packet: missing or unexpected fields")
    if packet["format"] != FORMAT:
        raise ValueError(f"expected {FORMAT}")
    if packet["input_sha256"] != digest(inputs):
        raise ValueError("packet does not match the scoped inputs")
    if not isinstance(packet["rows"], dict) or packet["rows"].keys() != inputs.keys():
        raise ValueError("expected exactly one row per question")

    result = {}
    for key, case in inputs.items():
        rows = ordered(key, packet["rows"][key], case["passages"])
        asks = any(char.isalnum() for char in case["query"])
        result[key] = select(rows, min_cosine, min_margin) if asks else []
    return result


# Freeze one extractive answerability model. Verify the bytes actually passed to the runtime.
TOKENIZER_SHA = "2bb1a22cfbe25b8e5a232b7fc4d7fc5073923b45724a5f813b00811bb6620f66"
MODEL_SHA = "b573474247f705a1d0bd21997e690d8b7f8bc4379066fc11498bcdd08f735b6b"


def answerable(sequence, starts, ends):
    """Compare the best passage span against the model's no-answer score at CLS."""
    if (len(starts) != len(sequence) or len(ends) != len(sequence) or not sequence
            or sequence[0] is not None
            or any(not math.isfinite(x) for scores in (starts, ends) for x in scores)):
        raise ValueError("invalid answer scores")
    null = starts[0] + ends[0]
    for i, segment in enumerate(sequence):
        if segment != 1:
            continue
        for j in range(i, min(i + 30, len(sequence))):
            if sequence[j] != 1:
                break
            if starts[i] + ends[j] > null:
                return True
    return False


def load_reader(directory):
    def checked(filename, expected):
        data = (directory / filename).read_bytes()
        if hashlib.sha256(data).hexdigest() != expected:
            raise ValueError("wrong digest for " + filename)
        return data

    tokenizer = checked("tokenizer.json", TOKENIZER_SHA)
    model = checked("model_quantized.onnx", MODEL_SHA)
    try:
        import numpy as np
        import onnxruntime as ort
        from tokenizers import Tokenizer
        ort.disable_telemetry_events()
        tok = Tokenizer.from_str(tokenizer.decode("utf-8"))
        tok.no_padding()
        tok.no_truncation()
        options = ort.SessionOptions()
        options.intra_op_num_threads = 1
        session = ort.InferenceSession(model, sess_options=options, providers=["CPUExecutionProvider"])
    except Exception as exc:
        raise ValueError(f"cannot load local reader ({type(exc).__name__})") from None

    def supports(question, passage):
        try:
            pair = tok.encode(question, passage)
            if len(pair.ids) > 512 or pair.ids[0] != 0:
                return False
            feeds = {"input_ids": np.array([pair.ids], dtype=np.int64),
                     "attention_mask": np.array([pair.attention_mask], dtype=np.int64)}
            start, end = session.run(["start_logits", "end_logits"], feeds)
            return answerable(pair.sequence_ids, start[0].tolist(), end[0].tolist())
        except Exception as exc:
            raise ValueError(f"local reader failed ({type(exc).__name__})") from None

    return supports


def check_answers(inputs, selected, supports):
    result = {}
    for key, ids in selected.items():
        case = inputs[key]
        result[key] = ids if ids and supports(case["query"], case["passages"][ids[0]]) else []
    return result



def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--inputs", type=Path, required=True, help="scoped export the candidates came from")
    parser.add_argument("--min-cosine", type=float, required=True, help="inclusive floor in [-1, 1]")
    parser.add_argument("--min-margin", type=float, required=True,
                        help="inclusive lead over the next cosine in [0, 2]")
    parser.add_argument("--qa-dir", type=Path, help="also require an answer span from the local reader")
    args = parser.parse_args()
    try:
        with args.inputs.open(encoding="utf-8") as f:
            inputs = json.load(f, object_pairs_hook=replay.unique)
        packet = json.load(sys.stdin.buffer, object_pairs_hook=replay.unique)
        result = verify(inputs, packet, args.min_cosine, args.min_margin)
        if args.qa_dir is not None:
            result = check_answers(inputs, result, load_reader(args.qa_dir))
    except (ValueError, RecursionError, OSError) as exc:
        parser.error(str(exc))
    print(json.dumps(result, indent=2, sort_keys=True))


if __name__ == "__main__":
    main()
