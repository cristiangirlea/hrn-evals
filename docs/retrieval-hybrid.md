# Combined local passage search

The opt-in [hybrid command](../scripts/retrieval/hybrid.py) ranks one scoped export with
both FTS5 and the local MiniLM model, then combines the two lists with the existing
[reciprocal rank fusion](retrieval-fusion.md#fuse-two-saved-rankings). It returns at most
three candidates per question for a separate evidence check. `replay.py fts5` remains the
default search and is unchanged.

## Run it

Use trusted local exports only. You need Python 3 with SQLite FTS5, a checkout of the
pinned bridge with its model runtime installed, and the two MiniLM files, all described in
the [bridge recipe](retrieval.md#replay-local-bridge-embeddings). Set `BRIDGE_CHECKOUT`
to the checkout and `MODEL_DIR` to the directory containing `embed/tokenizer.json` and
`embed/model.onnx`. From the repository root, this ranks the original Atlas and Brio
questions and scores them:

```sh
python -B scripts/retrieval/replay.py export > scoped.json
PYTHONPATH="$BRIDGE_CHECKOUT/worker" python -B scripts/retrieval/hybrid.py \
  --model-dir "$MODEL_DIR" < scoped.json > hybrid.json
PYTHONPATH="$BRIDGE_CHECKOUT/worker" python -B scripts/retrieval/hybrid.py \
  --model-dir "$MODEL_DIR" --ids-only < scoped.json > ids.json
python -B scripts/retrieval/replay.py score < ids.json
```

For the [six projects](retrieval-projects.md), add `--dataset projects` to both `replay.py`
commands. To run inside the recipe's isolated container instead, also copy `fusion.py` and
`hybrid.py` to its scratch directory, make them readable, and replace the `semantic.py`
command with the following line so the scorer receives IDs.

```sh
exec python -B /replay/hybrid.py --model-dir /cache/models --ids-only < /replay/scoped.json
```

To save the full packet, omit `--ids-only` and direct that output to a separate file
for the evidence check. The scorer only accepts the ID lists.

The command downloads nothing and never opens the answer labels. If the model files, the
bridge or its runtime are missing, or the model returns invalid vectors, it exits with
status 2 and prints no result. It never falls back to one ranking or to the hashing demo.

## Output

```json
{
  "format": "hybrid-v1",
  "input_sha256": "<64 hex digits>",
  "rows": {
    "a1": [
      {"id": "atlas/r4/ops:2", "cosine": 0.8, "keyword_rank": 1, "semantic_rank": null}
    ]
  }
}
```

The values above only illustrate the format. Every question has a row in fused order.

- `keyword_rank` and `semantic_rank` are positions from one to three in each list. Null
  means the passage was outside that list's top three. At least one is always set.
- `cosine` is the similarity to the question, from -1 to 1, rounded to 12 decimal places.
  It is present for keyword-only candidates too.
- `input_sha256` is the SHA-256 of the whole parsed export, serialized by Python's
  `json.dumps` with sorted keys, ASCII escapes, separators `,` and `:` and no NaN. Compare
  it with the export before using the candidates. It does not identify the model.

`--ids-only` prints just the ordered passage IDs per question, ready for `replay.py score`.

## Ranking rules

Each question is ranked against its own allowed passages only. Identical text is embedded
once per call, but that never makes a passage available to another question. Passages with
the same text keep their separate IDs, and all ties are broken by passage ID.

A question without a letter or digit, or without allowed passages, gets an empty list.
There is **no similarity floor**, so any other question gets candidates even when no
passage answers it. Treat them as leads to verify, not answers. For the same reason the
scorer's abstention count is expected to be low for `--ids-only`.

The tests use synthetic vectors and need no model. Each question must fit the
bridge request limits after deduplication, including at most 32 new texts per batch.
The [earlier fusion results](retrieval-fusion.md) used a 0.7 floor. This command
applies no floor.
