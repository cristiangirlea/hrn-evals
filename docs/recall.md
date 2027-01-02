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

## Independent cases

Add `--independent` to run a second, separate corpus after the standard replay and its safety checks. For example, with the local worker already configured, run the following.

```sh
python -B scripts/retrieval/recall.py --ada /path/to/ada --hybrid --independent
```

The [independent fixture](../fixtures/recall/independent.json) has 48 rows. Use `--independent validation` for the separate [validation fixture](../fixtures/recall/validation.json) with 48 more rows. Each pairs a new record in the original event format with an exact query, a paraphrase and a related query asking for an absent fact. The first two target that record. There are 12 records per agent in each fixture. Each mode searches all 48 at once in a fresh selection separate from the original ten. The same source texts appear in a synthetic legacy session. The report names the selected fixture in `corpus`.

Use `--independent support` for the [evidence verification fixture](../fixtures/recall/support.json). It adds another 48 records with both answerable and unanswerable measurement questions alongside general paraphrases and missing details. See the [paired comparison and separate regression cases](../results/recall-support-2027-01-02.md).

Use `--independent units` for the [count and measurement fixture](../fixtures/recall/units.json). Its 48 records include quantities with units, counts alongside measurements, and ordinary descriptive cases. For example, an image width can answer a question about pixels while leaving the number of images unknown. The [paired replay](../results/recall-units-2027-01-02.md) compares both sets on the same binaries.

The `independent` object reports Recall@3, MRR and top-one accuracy over the 96 answerable queries and separately for exact and paraphrase queries. No-answer accuracy counts empty results among the 48 absent facts. `false_returns` counts queries with at least one result across all repeats, regardless of the number of records returned. For example, with three repeats, 12 false returns mean 132 correct abstentions out of 144. A related record can have a faithful citation and still be a false return. These hard negatives measure behavior. The original smoke test still fails if its unrelated query returns any record.

For paired comparisons, each mode includes `exact_ranks`, `paraphrase_ranks` and `abstained` in fixture order, repeated once per pass. Rank one is first and zero means absent. A true abstention means the third query in that row returned nothing. Compare runs with identical fixture bytes, repeat counts and settings. Check for any rank from one through three becoming zero or greater than three, even when total recall stays the same.

Each mode makes 432 timed searches at the default three repeats, plus untimed setup and citation checks. The Unix process peak also includes children from the original replay. For large hybrid runs make sure the worker can retire completed jobs between requests. The [comparison](../results/recall-2027-01-02.md) used a dedicated temporary worker with ten-second result retention. Capacity errors that cause lexical fallback invalidate the hybrid run.
