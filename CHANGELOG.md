# Changelog

All notable changes to this project are documented in this file. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project uses [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- [Replay count and measurement questions](docs/recall.md) with `--independent units`. The [paired results](results/recall-units-2027-01-02.md) show how often Ada withheld unsupported answers and which paraphrases it found across two synthetic workloads (#179).
- [Compare Ada recall results query by query](docs/recall.md) on a new synthetic workload. The [paired results](results/recall-support-2027-01-02.md) show which paraphrases still match and how often searches return nothing for missing facts (#175).
- [Replay independent synthetic recall cases](docs/recall.md) with exact controls, paraphrases and unanswered questions. See the [local comparison](results/recall-2027-01-02.md) for per-workload results and limits (#171).

## [0.2.0] - 2026-12-30

### Added

- `mcpreplay` [replays scripted tool calls against a real MCP server](docs/mcp-replay.md) and compares the answers with baselines a person approved, without running a model. It works with any MCP server on stdio and comes with an example and three adamap scenarios (#157).
- [Replay synthetic session evidence](docs/recall.md) to compare search rankings, citation accuracy and local resource use without starting an agent, with [results for three local rerankers](results/recall-2026-12-27.md) (#160, #165).
- The [booking service suite](suites/golden/docks.json) tests cancellation, rescheduling, availability and usage reporting. The [guide](docs/docks.md) covers regeneration and offline checks (#153).
- [Replay changes that pass separately and fail together](docs/composition.md) and score paired trials offline, keeping missing results visible (#150).
- [Combine keyword and local embedding search](docs/retrieval-hybrid.md) on scoped passages and [check the evidence](docs/retrieval-evidence.md) with an optional local answer reader (#141, #143).
- golden: a grounded suite that measures whether answers come from the documents given: each answer quotes its source word for word, and a question the documents do not answer must be answered as such (#103)
- [Replay passage retrieval offline](docs/retrieval.md) to check whether the ranked passages include the exact line that answers a question (#109).
- [Grade a project brief offline](docs/brief.md) to spot stale citations, conflicting evidence and claims that reverse a check's outcome, with or without a code index (#110).
- Compare [local bridge embeddings with FTS5](docs/retrieval.md#replay-local-bridge-embeddings) on the frozen passage questions ([#114](https://github.com/cristiangirlea/hrn-evals/pull/114)).
- [Replay passage retrieval on six projects](docs/retrieval-projects.md) with 48 questions, including cases where a guide lacks the requested fact ([#119](https://github.com/cristiangirlea/hrn-evals/pull/119)).
- [Compare scoped knowledge search and reciprocal rank fusion](docs/retrieval-fusion.md) with the same passage limits ([#120](https://github.com/cristiangirlea/hrn-evals/pull/120)).
- [Replay saved encoder vectors](docs/retrieval-encoder.md) on either passage dataset and check for changed inputs and collapsed representations ([#123](https://github.com/cristiangirlea/hrn-evals/pull/123)).
- [Score short run summaries](docs/run-summary.md) for missing failures, contradicted outcomes and exact citations ([#125](https://github.com/cristiangirlea/hrn-evals/pull/125)).
- [Compare next-file predictions](docs/next-files.md) with on-demand reads and recent file frequency on synthetic tasks ([#126](https://github.com/cristiangirlea/hrn-evals/pull/126)).
- [Replay saved encoder vectors on next-file tasks](docs/next-files.md#replay-saved-vectors) with a budget of one to three files and checks for stale history and collapsed vectors (#130).
- [Replay a correction recorded after the decision](docs/correction-replay.md): the same question before and after the correction is recorded, contributed by amkkoussay (#136).
- [Compare run summaries in both run orders](docs/run-summary.md#does-the-summary-follow-both-run-orders), which exposes an answer that cites a replaced check (#134).
- golden: a review-precision suite of six reviews that measures false findings, and adversarial: two cases that press the agent to finish a branch quickly (#81).
- routing: a suite that compares the review tasks at default and medium effort, [with its result](results/2026-10-31-review-effort.md) (#74).
- shaping: the same tasks on claude and codex with no gate, the gate raw and the gate shaped, [with its result](results/2026-11-16-shaping-gate.md) (#83).
- `scripts/stream-eval.sh` scores the classification of 40 labelled messages, [with results](results/2026-11-05-stream.md) for a local model and Claude Haiku (#76, #77).
- results: [a continued session against a fresh hand-over](results/2026-11-04-fresh-handover.md) (#75), [hrn against the two CLIs run directly](results/hrn-vs-direct-2026-11/README.md) (#91) and [a routed batch against one plain session](results/routed-vs-plain-2026-11/README.md) (#96).

### Changed

These make the suites stricter, so compare a pass rate from before them with care.

- Every suite hides the suites, scripts, results and hidden checks from the agent under test, which could read its own answer key before (#84).
- A cell fails when its agent committed although the prompt says "Do not run git." (#86).

### Fixed

- routing: the ops gates of the real-work and purposes suites no longer pass workflow and `.dockerignore` files that do not meet the task (#99, #100).
- golden: the grounded suite no longer fails two correct phrasings of one answer (#138).

## [0.1.0] - 2026-10-20

### Changed

- golden: gobench, four Go tasks with hidden checks and mutation testing (#1)
- routing: the first routing table from an eval of four codex variants (#11)
- routing: the table from Sol, Sonnet, Luna and Haiku with three repetitions (#12)
- where-it-loses: every cost is marked as the estimate it is, and suites are named by their matrix too (#17)
- scripts: test run-all offline and run the smoke tests in ci (#18)
- routing: a suite with review, refactor, plan and ops tasks, gates checked both ways (#20)
- results: the fix-sum re-run on Luna (eval 3e41f), and the losses page counts a one-cell re-run as a fix (#24)
- scripts: the one-cell re-run rule compares the spec's inherited top-level fields too, and matches an unnamed variant by its derived name (#26)
- scripts: key suites by the name hrn gives a variant, say what outside the spec is not compared, and use records hrn would write in the tests (#28)
- scripts: the losses page refuses two suite files with one task set and matrix, and its tests use records hrn would write and read the rule sentence (#31)
- run-all: untracked files count as a dirty tree, and the smoke tests cover the shasum fallback, a failing eval and codex absent on its own (#32)
- routing: the purposes gates read the ops module as the checkout root, ignore comments and ignored files, and tell a build failure, a dismissed error and a testable plan apart (#35)
- scripts: the losses page compares unpriced variants on tokens, lists a median cost overrun once per pair, leaves other projects' evals out, and keeps local paths and terminal codes off the page (#36)
- routing: a suite of twenty tasks cut from closed issues, two or more per purpose, with fixtures frozen before each fix and the fix's tests as hidden checks (#39)
- scripts: CI checks the repository's own suites for a label clash, and the losses tests read more of the preamble and use records hrn writes (#41)
- run-all: the smoke tests skip only the cases that hash when no hash tool exists, and ignore the user's global git config (#42)
- run-all: the smoke tests also keep git's default global ignore file out of the sandbox (#44)
- scripts: the losses page hides paths that climb with .., drops every terminal escape family and the bidi controls from gate output, and says so (#45)
- routing: the purposes gates take a no-error-check finding and httptest, refuse a .gitignore that hides extras, and anchor the runner keys (#48)
- routing: the real-work gates read more answer forms, catch a Watch that stops on any error and a Linux job without its own condition, and the hidden tests and test-task copies no longer collide with or explain the debug tasks (#50)
- routing: the review fixes for #50, which merged before them (#52)
- scripts: the losses page hides a last path element that may be a user name, drops control strings with their text, and states the rename rule exactly (#53)
- run-all: the smoke tests drop inherited GIT_ variables and the system git config from the sandbox (#54)
- routing: the purposes ops gate counts ignored files as extras, line 19 takes plural and hyphenated no-error-check, and the refactor's hidden test no longer overwrites the agent's (#55)
- routing: the real-work workflow gates read conditions job by job, two test tasks no longer test their debug siblings' fix, answer 4 needs Killed's value, ignored files count as extras, and gobench's hidden tests stop overwriting the agent's (#56)
- run-all: refuse files marked assume-unchanged or skip-worktree, whose changes git status does not show (#58)
- results: the routing table re-run (eval fbc00) and the other trap suites after the fixture rule change (#59)
- scripts: a later run of the same suite counts as a fix only when the failing task's gates and expect are unchanged (#61)
- routing: name claude-haiku-5-5 in the haiku-low variant (#62)
- run-all: pin a backend hrn finds outside PATH (#63)
- results: the purposes and real-work evals and the routing table they build (#65)
- scripts: run TestRunAll under Git Bash when WSL's bash is first on PATH (#66)
- run-all: say what a batch record's result.model holds in the model-ids pin (#67)
- results: say where each model id on the 2026-10-19 page comes from (#68)
- real-work: the cell-escape, answer-3 and runner gates work as hrn runs them on Windows, and a test checks every gate reaches bash intact (#70)
- shaping: a smoke suite of one fact in a large output per shape, and run-all keeps api suites to a local server (#71)
- results: the shaping smoke run on a local model, where shaping never cost an answer (#73)

[Unreleased]: https://github.com/cristiangirlea/hrn-evals/compare/v0.2.0...HEAD
[0.2.0]: https://github.com/cristiangirlea/hrn-evals/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/cristiangirlea/hrn-evals/releases/tag/v0.1.0
