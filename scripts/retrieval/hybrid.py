"""Rank a scoped replay export with local MiniLM and FTS5, then fuse both rankings."""

import argparse
import hashlib
import json
from pathlib import Path
import sqlite3
import sys

import fusion
import replay
import semantic

FORMAT = "hybrid-v1"


def check(inputs):
    if not isinstance(inputs, dict):
        raise ValueError("expected a scoped export object")
    for key, case in inputs.items():
        if (not isinstance(case, dict) or case.keys() != {"query", "passages"}
                or not isinstance(case["query"], str) or not isinstance(case["passages"], dict)
                or any(not isinstance(text, str) for text in case["passages"].values())):
            raise ValueError(f"{key!a}: expected a query and a passage ID to text map")


def digest(inputs):
    raw = json.dumps(inputs, sort_keys=True, ensure_ascii=True, separators=(",", ":"), allow_nan=False)
    return hashlib.sha256(raw.encode("ascii")).hexdigest()


def rankings(inputs, embed):
    """Return up to K fused candidates per question. Nothing is embedded unless all input is valid."""
    check(inputs)
    vectors = {}  # Text to unit vector. Repeated text is embedded once and ties exactly.
    keyword, meaning = {}, {}
    for key, case in sorted(inputs.items()):
        query, passages = case["query"], case["passages"]
        keyword[key], meaning[key] = [], []
        if not passages or not any(map(str.isalnum, query)):
            continue
        ids = sorted(passages)
        texts = [query, *(passages[ref] for ref in ids)]
        new = [text for text in dict.fromkeys(texts) if text not in vectors]
        if new:
            vectors.update(zip(new, semantic.unit_vectors(embed(new), len(new))))
        keyword[key] = replay.rank(query, passages)
        meaning[key] = semantic.rank_units(ids, [vectors[text] for text in texts], -1)

    def position(ids, ref):
        return ids.index(ref) + 1 if ref in ids else None

    rows = {}
    for key, ids in fusion.fuse(inputs, keyword, meaning).items():
        query, passages = inputs[key]["query"], inputs[key]["passages"]
        rows[key] = [{
            "id": ref,
            "cosine": semantic.cosine(vectors[query], vectors[passages[ref]]),
            "keyword_rank": position(keyword[key], ref),
            "semantic_rank": position(meaning[key], ref),
        } for ref in ids]
    return {"format": FORMAT, "input_sha256": digest(inputs), "rows": rows}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--model-dir", type=Path, required=True, help="local bridge model directory")
    parser.add_argument("--ids-only", action="store_true", help="emit passage IDs for replay.py score")
    args = parser.parse_args()
    try:
        inputs = json.load(sys.stdin.buffer, object_pairs_hook=replay.unique)
        result = rankings(inputs, semantic.bridge_embedder("onnx", args.model_dir))
    except (ValueError, RecursionError, OSError, sqlite3.Error) as exc:
        parser.error(str(exc))
    if args.ids_only:
        result = {key: [row["id"] for row in rows] for key, rows in result["rows"].items()}
    print(json.dumps(result, indent=2, sort_keys=True))


if __name__ == "__main__":
    main()
