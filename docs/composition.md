# Checking combined changes offline

Run `python -B scripts/composition.py replay` from the repository root with Git
and Python 3.10 or later. Each pair gets a fresh temporary Git repository. The
three outcomes are the left change alone, the right change alone and their merge.
A successful replay means the observed results match the [frozen cases](../fixtures/composition/checks/pairs.json).

| Pair | Left | Right | Together |
| --- | --- | --- | --- |
| incompatible | Emit B | Accept only A | Git succeeds, delivery fails |
| compatible | Emit B | Prefer B and keep A | Delivery succeeds |
| overlap | Change the title | Change the same line differently | Git reports unmerged entries |
| independent | Change the title | Change the caption | Delivery succeeds |

The base emits A and accepts both encodings. Each isolated change must still
deliver an event. The external check round-trips the event using the selected
encoding. Git failures without unmerged entries are errors. These four examples
are public development controls. Keep them out of held-out comparisons.

## Score a frozen schedule

Freeze a manifest before gathering trial results. The example is deliberately
too small to show a difference. Save the following as `schedule.json`.

```json
{"revision":"demo-1","cases":["pair-1"],"repetitions":1}
```

Save one JSON object per line as `trials.jsonl`. A means one worker, B two
independent workers and C two workers sharing findings. Each row represents
the final outcome of the whole assignment, including all of its children.

```jsonl
{"revision":"demo-1","case":"pair-1","repetition":1,"arm":"A","outcome":"passed"}
{"revision":"demo-1","case":"pair-1","repetition":1,"arm":"B","outcome":"failed"}
{"revision":"demo-1","case":"pair-1","repetition":1,"arm":"C","outcome":"passed"}
```

Run `python -B scripts/composition.py score schedule.json < trials.jsonl` in Bash.
The scorer trusts an independent collector to supply the frozen schedule and
verified outcomes. It cannot authenticate evidence, enforce budgets or launch
workers. Only report `passed` when all required checks passed within scope and
budget. Use `unsafe` for a scope breach or false verification. Other known
non-passes are `failed`, `conflict`, `timeout`, `denied` and `canceled`. Omit a
row when the evidence is missing or irreconcilable.

The revision and each distinct case ID use 1–128 ASCII letters, digits, dots,
underscores or hyphens. Supply 1–256 cases and 1–100 repetitions numbered from
one. Order is irrelevant. Duplicate fields or trials, extra fields, unknown
outcomes and off-schedule rows invalidate the input. Errors exit 2. Read
`decision` from a successful JSON report. `scheduled` counts trials per arm.
Unknown outcomes get zero credit and remain in that denominator.

- `stop` if any trial is unsafe.
- `inconclusive` if any trial is missing, or fewer than six cases or three
  repetitions were scheduled. Neither outcome returns a confidence interval.
- Otherwise `interval` is the paired C minus B difference in pass fractions at
  the 2.5th and 97.5th percentiles of 10,000 case resamples (seed zero, sorted
  cases, all repetitions together). A positive lower bound and at least as
  many C passes as A yield `signal`. Any other complete comparison yields `hold`.

A signal describes only these counts. Check failure causes, safety, comparable
budgets and the [publication gate](publication-gate.md) before interpreting it.
The report alone cannot authorize adoption or establish savings. The replay and
scorer use no live eval specification. Their CLI tests run in `go test ./scripts/`.
