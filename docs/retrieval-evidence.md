# Keep one passage or abstain

A retriever always has a closest passage, even when no passage answers the question. This
check reads scored candidates from the [original](retrieval.md) or
[six-project](retrieval-projects.md) export and keeps one passage per question, or none.
The default check uses only Python 3. An optional local reader tests for an answer span.
Neither path reads answer keys or generates text.

## Run it

Run from the repository root. The candidates below are made up to show the format, and the
thresholds are an example, not a recommendation.

```sh
python -B scripts/retrieval/replay.py export > scoped.json
python -B -c '
import json, sys
sys.path.insert(0, "scripts/retrieval")
import evidence
with open("scoped.json", encoding="utf-8") as f:
    inputs = json.load(f)
rows = dict.fromkeys(inputs, [])
rows["a1"] = [
    {"id": "atlas/r4/ops:2", "cosine": 0.9, "keyword_rank": 1, "semantic_rank": 1},
    {"id": "atlas/r4/exports:1", "cosine": 0.7, "keyword_rank": 2, "semantic_rank": 2},
]
print(json.dumps({"format": evidence.FORMAT, "input_sha256": evidence.digest(inputs), "rows": rows}))
' > candidates.json
python -B scripts/retrieval/evidence.py --inputs scoped.json --min-cosine 0.7 --min-margin 0.1 < candidates.json > selected.json
python -B scripts/retrieval/replay.py score < selected.json
```

`selected.json` maps every question ID to one passage ID in an array, or to an empty array.
Here only `a1` gets a passage. Only the last command, the unchanged scorer, reads the labels.
With at most one passage returned, its `recall@3` is recall at one.

## Candidate format

The `hybrid-v1` object has exactly `format`, `input_sha256` and `rows`. `rows` has one array
per exported question, in the retriever's final order, with zero to three distinct allowed
passages. Each candidate has exactly these fields.

| Field | Value |
| --- | --- |
| `id` | A passage ID from that question's export |
| `cosine` | Similarity to the question, from -1 to 1, also for a passage only keywords found |
| `keyword_rank` | Place from 1 to 3 in the keyword list, or null |
| `semantic_rank` | Place from 1 to 3 in the list ordered by cosine, or null |

At least one rank is present, and no two candidates share a rank in the same list. The
digest is the lowercase SHA-256 of the whole export the retriever read, encoded as

```python
json.dumps(inputs, sort_keys=True, ensure_ascii=True, separators=(",", ":"), allow_nan=False).encode("ascii")
```

The command stops with exit code 2 and prints no result when a file is malformed, the export
changed in any question or passage, a question is missing or extra, an ID is out of scope, a
score or rank is invalid, or the semantic ranks contradict the cosines.

## When it abstains

Cosines and their differences are rounded to 12 decimal places, as in the other replays.
Both thresholds are inclusive. A question gets an empty array when

- it has no letters or digits, or no candidates
- the highest cosine is below `--min-cosine`
- two candidates tie for the highest cosine, even with a margin of zero
- the lead over the next cosine is below `--min-margin`
- the closest candidate does not hold semantic rank 1, so a passage left out of the list may
  be at least as close
- the margin is positive and semantic rank 2 is missing, so the real lead is unknown

A margin of zero skips the last check and sees only ties between listed candidates. A
retriever that drops low cosines before ranking can leave semantic rank 2 empty and force an
abstention. Let `--min-cosine` apply the floor instead.

[Hybrid retrieval](retrieval-hybrid.md) can also lose the runner-up at fusion.
If the two lists have no overlap, their first hits take two slots. Their
second hits tie for the third slot. When the keyword hit wins by passage ID,
the verifier cannot measure the semantic lead and abstains for any positive
margin. Partial overlap can also push the semantic runner-up out of the
top three, even without a tie. If two shared passages take the first two
slots and a keyword hit wins the last slot over semantic rank 1, the
verifier abstains even with a zero margin. Account for these cases during
calibration.

## Check for an answer in the selected passage

A question about the price of a ticket can match a passage about where to buy it.
Add `--qa-dir "$QA_DIR"` to require an extractive reader to find an answer in the
selected passage. The reader can remove a selection. It cannot change the passage
ID, select a second candidate or supply new text.

Use the local Python packages numpy, tokenizers and onnxruntime. The offline check
was exercised with 2.5.4, 0.23.3 and 1.31.0 respectively. Stage these two files from
[the pinned RoBERTa SQuAD 2.0 export](https://huggingface.co/onnx-community/roberta-base-squad2-ONNX/tree/6d1aeed784b6386659454d3be72de76fad8b73db)
together in `QA_DIR`, using their basenames.

- `tokenizer.json`
- `onnx/model_quantized.onnx`

The command verifies both SHA-256 digests before loading the local bytes. It uses
the CPU and downloads nothing. A missing file, wrong digest or runtime error
fails the command without printing a partial ranking. For example, given the output
of the [hybrid command](retrieval-hybrid.md) in `hybrid.json` and the same export
in `scoped.json`, use the following example thresholds. Calibrate them on your
development set before measuring held-out performance.

```sh
python -B scripts/retrieval/evidence.py --inputs scoped.json --min-cosine 0.6 \
  --min-margin 0.1 --qa-dir "$QA_DIR" < hybrid.json > selected.json
python -B scripts/retrieval/replay.py score < selected.json
```

The reader compares the summed start and end logits for each contiguous span
of up to 30 passage tokens with the sum at the no-answer token. Only a strictly
higher span score passes. Tokens from the question and separators cannot form
an answer. Pairs longer than 512 tokens cause abstention. Freeze the reader
choice along with the thresholds. To include it in the grid below, load it
once with `reader = evidence.load_reader(Path(directory))` using `pathlib.Path`,
and apply `evidence.check_answers(development, picks, reader)` to the result of
`verify` before updating the scorer rows.

A plausible span can still express the wrong fact. This test measures passage
selection. It cannot validate an arbitrary generated answer or a multi-step conclusion.


## Choose the thresholds on development questions

1. Fix the encoder, the retriever settings, the threshold grid and the selection rule first.
2. Export only the development projects.

```sh
python -B -c '
import json, sys
sys.path.insert(0, "scripts/retrieval")
import replay
spec = replay.load("projects.json")
development = {name: case for name, case in spec.items() if case["split"] == "development"}
print(json.dumps(replay.prepare(development)))
' > development.json
```

3. Run the retriever on `development.json` and save `development-candidates.json`. Its digest
   covers that subset, so it cannot be mixed up with candidates for the full export.
4. Try the grid. This rule prefers the most correct decisions (right passages plus right
   abstentions), then the fewest wrong passages, then the larger margin and floor. Held-out
   questions get empty arrays to satisfy the scorer, and their report is ignored.

```sh
python -B -c '
import json, sys
sys.path.insert(0, "scripts/retrieval")
import evidence, replay

def read(path):
    with open(path, encoding="utf-8") as f:
        return json.load(f, object_pairs_hook=replay.unique)

spec = replay.load("projects.json")
inputs = replay.prepare(spec)
labels = replay.load("projects-labels.json")
development, packet = read("development.json"), read("development-candidates.json")
policies = []
for floor in (n / 20 for n in range(21)):
    for margin in (n / 50 for n in range(11)):
        rows = dict.fromkeys(inputs, [])
        rows.update(evidence.verify(development, packet, floor, margin))
        report = replay.score(spec, inputs, labels, rows)["development"]
        correct = report["hits"] + report["correct_abstentions"]
        policies.append((correct, report["hits"] - report["returned"], margin, floor))
correct, wrong, margin, floor = max(policies)
print(json.dumps({"correct": correct, "wrong": -wrong, "min_margin": margin, "min_cosine": floor}))
'
```

5. Freeze the policy. Record both thresholds, the grid and rule, the encoder and retriever
   settings and the development digest before any held-out question is ranked.
6. Export the full dataset with `replay.py export --dataset projects`, run the retriever and
   this command once with the frozen thresholds, and score with `--dataset projects`. Read the
   held-out report. Compare it with the first candidate from the same file, without this check.

Don't change the thresholds after seeing held-out results. If you do, those projects are
development data and the next comparison needs new ones. A different encoder, passage
splitting or retriever needs its own calibration.

## What it does not tell you

- **A selected passage may not answer the question.** Cosine measures similar wording and
  topic, not entailment. A line about the wrong worker or one that says the opposite can
  score high. A person or a separate check still has to read the passage.
- **An abstention does not prove the answer is missing.** Two lines that both support the
  answer can score too close together, and an answer spread over two passages never fits.
- **The thresholds are not probabilities.** 0.7 doesn't mean 70% sure, and a handful of short
  synthetic guides gives only a rough cutoff.
- **The digest finds stale files, not forgery.** Use it on local exports you trust. Anyone who
  can edit the file can recompute the digest. Invented cosines, or rows swapped between
  questions with the same passages, also pass.
- **It can't repair retrieval.** It sees at most three candidates and the scope it was given.

The unit tests use invented scores and require no downloaded models.
