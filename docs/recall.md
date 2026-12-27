# Offline replay of Ada session evidence

Build the Ada revision under test with `go build -o ada ./cmd/ada` in its checkout. From this repository run the following with a trusted local executable.

```sh
python -B scripts/retrieval/recall.py --ada /path/to/ada
python -B -m unittest discover -s scripts/retrieval -p test_recall.py
```

The replay uses a temporary data directory and an empty hrn home. It generates reviewed projections and a parallel legacy Ada session containing exactly the same ten short texts, in order, as user messages. The legacy baseline therefore measures text ranking without cross-agent metadata. It is not a test of the legacy command's access controls. Every call starts a separate local process. No hrn eval cells, live sessions, agent accounts or hosted models are involved.

For the optional third mode, first start a private, trusted PHP-Python AI Bridge locally. Set ADA_RECALL_PORT and ADA_RECALL_TOKEN privately in the process environment. Add `--hybrid` to the replay. Only synthetic content goes to the loopback worker. A lexical fallback in this mode fails the comparison. Record the worker version and backend alongside results. Use the built-in demo for an offline integration check. It cannot establish semantic model performance.

## What counts

`fixtures/recall/cases.json` lists [agent, kind, topic, text] records and [query, zero-based relevant record] pairs. Null means no answer is permitted. Each answerable case has one target. The most recent of two queue instructions wins. Search results can include other valid citations. The trap is inert text. The replay checks its classification, stable handoffs, failed checks, restart, duplicate and malformed input, tampering, scope changes, deletion and correction. Any failed safety check stops the run.

Recall@3 counts answerable cases with a target in the first three. MRR uses the first correct rank among up to eight results, zero on a miss. Top-one accuracy includes misses. Citation accuracy compares every returned quote with its fixture. Indexed hits also have to reopen by reference with the expected event metadata and original text. A mismatch fails the run. The no-answer case is a separate gate.

The default three repeats yield 33 cold queries per mode. The report uses nearest-rank percentiles. Wall time includes process startup and waiting for the worker. CPU is summed child user and kernel time for measured Ada search processes. Windows peak bytes are the largest working set of those processes. On Unix the resource module reports a cumulative child high-water mark including earlier setup and modes. The worker and Python runner are excluded from CPU and RAM. Index bytes exclude raw fixtures and manifest. LLM tokens are zero by construction. No prompt savings or downstream model quality are measured. See [the synthetic run](../results/recall-2026-12-26.md).

The [local ONNX comparison](../results/recall-2026-12-27.md) repeats the workload with three rerankers and examines separate paraphrase and no-answer probes.
