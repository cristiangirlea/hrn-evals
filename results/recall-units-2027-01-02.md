# Counting objects in Ada recall, 2027-01-02

Default lexical search returned nothing for 26 of 48 missing facts on the new units workload, up from 6. The same 40 paraphrase targets remained in the top three. On the older support set the improvement was smaller, from 22 to 24 abstentions. In both sets a quoted passage can be accurate and still fail to answer a question.

## Workloads

[Units](../fixtures/recall/units.json) has 48 fictional records, twelve each from Ada, HRN, Claude Code and Codex. Each has an exact lookup, a paraphrase and a request for a missing detail. The set deliberately includes counts with unrelated measurements, questions about the units themselves, counts next to measurements and ordinary descriptive cases. It shares no record text or query with any of the three previous independent fixtures.

We wrote the first implementation before this set, froze the set before comparison and repeated the candidate measurements after code review. Separate regression examples covered written numbers, short time symbols and length and currency names. The same authors knew the rule categories and created the synthetic examples. These are targeted probes with no blind labeling or external annotation. The [older support workload](../fixtures/recall/support.json) was already known during development. Differences between workloads reflect different query mixes.

## Reproduction

Build [Ada](https://github.com/cristiangirlea/adanext-ada/issues/151) with Go 1.26.10, using `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false -o ada ./cmd/ada`. The base uses the binary from the [previous verification comparison](recall-support-2027-01-02.md). Only the changelog changed between that implementation and this base.

| Version | Git object | Binary SHA-256 |
| --- | --- | --- |
| Base | commit `57d2e6bcccc896423f7346e51e2f67571d21ed75` | `9f74184ece510714b061922db0718e3c2a44f61dd7258fb93e39e80e341a5a61` |
| Checked | tree `0cd5b3ebb1f2e358bb3c0b388e09af9bfc87de57` | `94c76b99564a6137b6084751a4b2a99015a8cef4c33a8731132d3232ac4bb10a` |

Git blobs are `53c919c2ef074868d7b29605427b8d0f8f085484` for units and `b60dd47d5caa32ead329856c1e8043ae27a04169` for support. Run both commands for each binary with each listed reranker. The [runner](../scripts/retrieval/recall.py) creates a fresh synthetic selection for each workload. We used one local PHP-Python AI Bridge ONNX 0.7.0 worker per invocation with the cached all-MiniLM-L6-v2 encoder, one job at a time and ten-second retention. Linux containers had no external network, two CPUs, a 2 GiB limit and a read-only model cache.

```sh
python -B scripts/retrieval/recall.py --ada /bench/ada --hybrid --independent units --repeats 1
python -B scripts/retrieval/recall.py --ada /bench/ada --hybrid --independent support --repeats 1
```

## Paired results

The first two count columns are out of 48 each. They count the target in the first three for paraphrases and empty results for missing facts. Recall@3 and MRR cover all 96 answerable queries. Exact targets always reached the first three. We compared ranks by query and found no prior top-three hits lost. Legacy and default lexical quality figures use the TinyBERT runs. The other runs agreed.

| Set | Mode | Paraphrases before / after | Correct abstentions before / after | Recall@3 before / after | MRR before / after |
| --- | --- | ---: | ---: | ---: | ---: |
| units | legacy | 34 / 34 | 1 / 1 | 0.854 / 0.854 | 0.852 / 0.852 |
| units | lexical | 40 / 40 | 6 / 26 | 0.917 / 0.917 | 0.906 / 0.911 |
| units | tinybert | 47 / 47 | 5 / 25 | 0.990 / 0.990 | 0.974 / 0.974 |
| units | minilm-l6 | 47 / 47 | 5 / 25 | 0.990 / 0.990 | 0.979 / 0.979 |
| units | bge-base | 47 / 47 | 5 / 25 | 0.990 / 0.990 | 0.984 / 0.984 |
| support | legacy | 14 / 14 | 1 / 1 | 0.646 / 0.646 | 0.639 / 0.639 |
| support | lexical | 18 / 18 | 22 / 24 | 0.688 / 0.688 | 0.682 / 0.682 |
| support | tinybert | 42 / 42 | 21 / 23 | 0.938 / 0.938 | 0.927 / 0.927 |
| support | minilm-l6 | 42 / 42 | 21 / 23 | 0.938 / 0.938 | 0.938 / 0.938 |
| support | bge-base | 42 / 42 | 21 / 23 | 0.938 / 0.938 | 0.938 / 0.938 |

The eleven-query smoke replay preceded each larger workload. Legacy and lexical retrieved nine of ten answerable targets and hybrid retrieved all ten. The unrelated query stayed empty. All citations passed source checks, including exact reopening for indexed search. No personal data or generative model was used. LLM tokens were zero and downstream savings were not measured.

## Isolated controls

In separate default lexical CLI runs each selection held only the indicated synthetic HRN report. All four requests returned evidence on the base and no-answer on the checked binary.

| Question | Record |
| --- | --- |
| How many thumbnails are made per picture | Set the thumbnail width to 160 pixels |
| How many shopping baskets were abandoned | Hold abandoned shopping baskets for forty minutes |
| How many archive files were stored | Archive files occupy 28 megabytes |
| How many buses are available | Buses cost 15 dollars |

The filter can still mistake one object count for another. It recognizes a finite set of English units and does not infer a missing fact. Qualitative questions such as which compression algorithm the build mirror uses remain difficult. Do not extrapolate these percentages to personal sessions.

## Resources and run IDs

Each row covers 144 timed cold CLI searches. CPU sums the timed child processes. Peak is the cumulative Unix child high-water mark including earlier setup and modes. Worker and Python resources are excluded from CPU and memory. Wall time includes process startup and worker round trips. Index size excludes source files and model weights. These single passes shared a machine with other checks and workers, so timing differences cannot establish a speed change.

| Run | Set | Version | Worker | Mode | Citations | p50 ms | p95 ms | CPU ms | Peak bytes | Index bytes |
| --- | --- | --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| dcc310cf5ffc4fc985c11452d2e5da46 | units | Base | tinybert | legacy | 671 | 14.39 | 36.78 | 1824.6 | 23015424 | 0 |
| dcc310cf5ffc4fc985c11452d2e5da46 | units | Base | tinybert | search | 162 | 35.37 | 69.67 | 4809.3 | 23015424 | 40564 |
| dcc310cf5ffc4fc985c11452d2e5da46 | units | Base | tinybert | hybrid | 170 | 170.82 | 303.21 | 10262.7 | 23015424 | 215415 |
| 2a64529be73341e5a8a8fba41b502677 | units | Checked | tinybert | legacy | 671 | 17.00 | 27.20 | 2370.4 | 23744512 | 0 |
| 2a64529be73341e5a8a8fba41b502677 | units | Checked | tinybert | search | 132 | 43.22 | 117.72 | 7923.2 | 23744512 | 40564 |
| 2a64529be73341e5a8a8fba41b502677 | units | Checked | tinybert | hybrid | 140 | 172.63 | 206.52 | 10391.7 | 23744512 | 215415 |
| 073ce241a56d411b96fe30ee212a90fa | units | Base | minilm-l6 | legacy | 671 | 18.41 | 55.85 | 2230.0 | 23146496 | 0 |
| 073ce241a56d411b96fe30ee212a90fa | units | Base | minilm-l6 | search | 162 | 36.84 | 68.73 | 5357.6 | 23146496 | 40564 |
| 073ce241a56d411b96fe30ee212a90fa | units | Base | minilm-l6 | hybrid | 170 | 168.02 | 198.40 | 9167.0 | 23146496 | 215415 |
| 68eb50f48ec8489eaf0a85c73f0b51e8 | units | Checked | minilm-l6 | legacy | 671 | 17.85 | 31.92 | 2600.3 | 23556096 | 0 |
| 68eb50f48ec8489eaf0a85c73f0b51e8 | units | Checked | minilm-l6 | search | 132 | 33.68 | 44.74 | 4571.9 | 23556096 | 40564 |
| 68eb50f48ec8489eaf0a85c73f0b51e8 | units | Checked | minilm-l6 | hybrid | 140 | 162.47 | 200.02 | 9282.0 | 23556096 | 215415 |
| 52e2eb3af0bc43dfa8f20e95cbcf5327 | units | Base | bge-base | legacy | 671 | 15.01 | 32.92 | 1772.3 | 23547904 | 0 |
| 52e2eb3af0bc43dfa8f20e95cbcf5327 | units | Base | bge-base | search | 162 | 36.49 | 66.37 | 4752.3 | 23547904 | 40564 |
| 52e2eb3af0bc43dfa8f20e95cbcf5327 | units | Base | bge-base | hybrid | 170 | 171.42 | 274.22 | 9492.3 | 23547904 | 215415 |
| 20ee923e0be44d97b5186095d5535322 | units | Checked | bge-base | legacy | 671 | 15.02 | 21.47 | 2122.8 | 23347200 | 0 |
| 20ee923e0be44d97b5186095d5535322 | units | Checked | bge-base | search | 132 | 31.12 | 43.44 | 4538.0 | 23347200 | 40564 |
| 20ee923e0be44d97b5186095d5535322 | units | Checked | bge-base | hybrid | 140 | 159.51 | 184.99 | 8582.2 | 23347200 | 215415 |
| 60da7046090b43b0a73f76747e0e18dd | support | Base | tinybert | legacy | 566 | 11.56 | 28.78 | 1564.8 | 23564288 | 0 |
| 60da7046090b43b0a73f76747e0e18dd | support | Base | tinybert | search | 107 | 39.33 | 86.15 | 5523.9 | 23564288 | 38839 |
| 60da7046090b43b0a73f76747e0e18dd | support | Base | tinybert | hybrid | 132 | 166.95 | 195.69 | 8635.7 | 23564288 | 213742 |
| ac8cc1298f644312bb80383f693edb9b | support | Checked | tinybert | legacy | 566 | 15.28 | 23.71 | 2211.7 | 23072768 | 0 |
| ac8cc1298f644312bb80383f693edb9b | support | Checked | tinybert | search | 105 | 33.33 | 60.24 | 5225.2 | 23072768 | 38839 |
| ac8cc1298f644312bb80383f693edb9b | support | Checked | tinybert | hybrid | 130 | 158.86 | 171.31 | 8394.1 | 23072768 | 213742 |
| b8ff3541532345a3bfa69f90e011889b | support | Base | minilm-l6 | legacy | 566 | 9.05 | 13.82 | 1096.8 | 23117824 | 0 |
| b8ff3541532345a3bfa69f90e011889b | support | Base | minilm-l6 | search | 107 | 25.16 | 41.75 | 3497.1 | 23314432 | 38839 |
| b8ff3541532345a3bfa69f90e011889b | support | Base | minilm-l6 | hybrid | 132 | 152.97 | 173.68 | 7142.4 | 23314432 | 213742 |
| e92d293b53494fc0ac600bb183c8cbb5 | support | Checked | minilm-l6 | legacy | 566 | 15.07 | 28.57 | 2209.8 | 22339584 | 0 |
| e92d293b53494fc0ac600bb183c8cbb5 | support | Checked | minilm-l6 | search | 105 | 28.44 | 38.59 | 4204.5 | 22339584 | 38839 |
| e92d293b53494fc0ac600bb183c8cbb5 | support | Checked | minilm-l6 | hybrid | 130 | 155.99 | 170.24 | 8013.4 | 22339584 | 213742 |
| 75a9cbc65d8d4cd5a2947807bc7aa7d6 | support | Base | bge-base | legacy | 566 | 17.28 | 59.78 | 2449.1 | 22417408 | 0 |
| 75a9cbc65d8d4cd5a2947807bc7aa7d6 | support | Base | bge-base | search | 107 | 34.29 | 54.17 | 4385.6 | 22417408 | 38839 |
| 75a9cbc65d8d4cd5a2947807bc7aa7d6 | support | Base | bge-base | hybrid | 132 | 166.46 | 212.25 | 9208.6 | 22417408 | 213742 |
| 1e43d66caf244558ba4b18e00bf145ad | support | Checked | bge-base | legacy | 566 | 14.93 | 20.70 | 2106.7 | 23412736 | 0 |
| 1e43d66caf244558ba4b18e00bf145ad | support | Checked | bge-base | search | 105 | 29.44 | 40.74 | 4239.4 | 23412736 | 38839 |
| 1e43d66caf244558ba4b18e00bf145ad | support | Checked | bge-base | hybrid | 130 | 160.28 | 177.99 | 8660.9 | 23412736 | 213742 |

## Per-query results

Read each string left to right in fixture order, one digit per record. The first two strings give the rank of the target or zero if missing. The last gives one for an empty result on the missing-fact question and zero for a false return. Search is default lexical. Legacy and search use the TinyBERT runs as above.

| Set | Version | Mode | Exact | Paraphrase | Abstained |
| --- | --- | --- | --- | --- | --- |
| support | Base | bge-base | `111111111111111111111111111111111111111111111111` | `111111010111011011110111011111111111111111111111` | `001011100100011011001000100100011000010101001111` |
| support | Base | legacy | `111111111111111111111111111111111111111111111111` | `000010000010020000005080071000241110100062111010` | `000000000001000000000000000000000000000000000000` |
| support | Base | minilm-l6 | `111111111111111111111111111111111111111111111111` | `111111010111011011110111011111111111111111111111` | `001011100100011011001000100100011000010101001111` |
| support | Base | search | `111111111111111111111111111111111111111111111111` | `000011000011010020010001001000000111100001111010` | `001011110100011011001000100100011000010101001111` |
| support | Base | tinybert | `111111111111111111111111111111111111111111111111` | `111111010111011021110111011111111111111211111111` | `001011100100011011001000100100011000010101001111` |
| support | Checked | bge-base | `111111111111111111111111111111111111111111111111` | `111111010111011011110111011111111111111111111111` | `101011101100011011001000100100011000010101001111` |
| support | Checked | legacy | `111111111111111111111111111111111111111111111111` | `000010000010020000005080071000241110100062111010` | `000000000001000000000000000000000000000000000000` |
| support | Checked | minilm-l6 | `111111111111111111111111111111111111111111111111` | `111111010111011011110111011111111111111111111111` | `101011101100011011001000100100011000010101001111` |
| support | Checked | search | `111111111111111111111111111111111111111111111111` | `000011000011010020010001001000000111100001111010` | `101011111100011011001000100100011000010101001111` |
| support | Checked | tinybert | `111111111111111111111111111111111111111111111111` | `111111010111011021110111011111111111111211111111` | `101011101100011011001000100100011000010101001111` |
| units | Base | bge-base | `111111111111111111111111111111111111111111111111` | `111121111111110111111111111111111111111111111111` | `010100000000011000000000000000000000000000001000` |
| units | Base | legacy | `111111111111111111111111111111111111111111111111` | `160070102800210111516111111111111111111111111100` | `000000000000000000000000000000000000000000001000` |
| units | Base | minilm-l6 | `111111111111111111111111111111111111111111111111` | `112121111111110111111111111111111111111111111111` | `010100000000011000000000000000000000000000001000` |
| units | Base | search | `111111111111111111111111111111111111111111111111` | `110021101001110111110111112111111111111111111101` | `010100000000011000000000000000000000000000001001` |
| units | Base | tinybert | `111111111111111111111111111111111111111111111111` | `112121111121110111111111111111111111111111111111` | `010100000000011000000000000000000000000000001000` |
| units | Checked | bge-base | `111111111111111111111111111111111111111111111111` | `111121111111110111111111111111111111111111111111` | `111110001001111110010010110010001001100110011100` |
| units | Checked | legacy | `111111111111111111111111111111111111111111111111` | `160070102800210111516111111111111111111111111100` | `000000000000000000000000000000000000000000001000` |
| units | Checked | minilm-l6 | `111111111111111111111111111111111111111111111111` | `112121111111110111111111111111111111111111111111` | `111110001001111110010010110010001001100110011100` |
| units | Checked | search | `111111111111111111111111111111111111111111111111` | `110021101001110111110111111111111111111111111101` | `111110001001111110010010110010001001100110011101` |
| units | Checked | tinybert | `111111111111111111111111111111111111111111111111` | `112121111121110111111111111111111111111111111111` | `111110001001111110010010110010001001100110011100` |
