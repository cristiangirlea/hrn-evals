# Evidence checks in Ada recall, 2027-01-02

With default lexical search the new check raised correct abstentions from **2 to 22 out of 48** on the new synthetic set. The same 18 paraphrases still reached the first three results. Hybrid search retained more paraphrases, but still returned records for over half the missing facts. A correct citation can point to a passage that does not answer the question.

## What was measured

[Support](../fixtures/recall/support.json) is a new, hand-written set of 48 short records, 12 per agent. Each row has an exact lookup, a paraphrase and a related question with no answer. We deliberately included measurement questions with and without answers, as well as qualitative questions. The first implementation preceded the corpus. After the first replay, review found ambiguous negative questions. We clarified the missing HTTP status codes, build number and employee name in samples 11, 15 and 42. We then froze the corrected questions and reran both binaries. The implementation changes came from separate regression cases. We did not tune the rules on these scores. The authors knew the rule categories. This measures a targeted workload, with no external annotator or blind labeling.

We also reran [validation](../fixtures/recall/validation.json) from the [prior comparison](recall-2027-01-02.md). The two sets share neither query strings nor record texts. Each run searched one set at a time, with all 48 records present. No personal session data was used.

### Additional controls after review

For each case, run default lexical search in a fresh selection containing only the text shown as an HRN report. We verified these CLI results outside the benchmark scores. A preliminary fix for written ticket numbers also suppressed valid percentages and prices. Restricting identifier suppression to counts preserved the answers in the first two rows.

| Query | Passage | Base | Checked |
| --- | --- | --- | --- |
| What percentage of the time do we reopen the ticket? | We reopen the ticket half the time. | evidence | evidence |
| What is the price of an adult ticket? | Price of an adult ticket: zero. | evidence | evidence |
| How many files were processed? | Files tracked in ticket seventeen | evidence | no-answer |
| How many files were processed? | Ticket seventeen, processed eight files | evidence | evidence |

## Reproduction

Build both versions of [Ada](https://github.com/cristiangirlea/adanext-ada/issues/147) with Go 1.26.10, using `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false -o ada ./cmd/ada`.

| Version | Git object | Binary SHA-256 |
| --- | --- | --- |
| Base | commit `903e0b2d916ca7a188a0ace109726e22eea4814d` | `3ba9e9c5b05e5f12f168b571dece18f032ad282498ae05111b8e8b1f6f4d2acf` |
| Checked | tree `f52303f483bd4d01bf8feca04c3ad7a2fb712530` | `9f74184ece510714b061922db0718e3c2a44f61dd7258fb93e39e80e341a5a61` |

Git blobs are `b60dd47d5caa32ead329856c1e8043ae27a04169` for support and `fdc85be076c6e3d01d7f37a2f92bca984bf89957` for validation. Use the [replay](../scripts/retrieval/recall.py) with each binary and a fresh PHP-Python AI Bridge ONNX 0.7.0 worker for each command. We used the cached all-MiniLM-L6-v2 encoder and each listed reranker setting. Each network-disabled container had two CPUs, a 2 GiB limit and a read-only model cache. The loopback worker allowed one job at a time and retained results for ten seconds.

```sh
python -B scripts/retrieval/recall.py --ada /bench/ada --hybrid --independent support --repeats 1
python -B scripts/retrieval/recall.py --ada /bench/ada --hybrid --independent validation --repeats 1
```

## Paired results

The first two count columns are out of 48 each. They count the target in the first three for paraphrases and empty results for missing facts. Recall@3 and MRR cover all 96 answerable queries. Exact lookups reached the first three in every case. Comparing the aligned rank arrays for each mode and workload showed zero prior top-three hits lost. Legacy and default lexical quality figures use the TinyBERT runs. The other runs agreed.

| Set | Mode | Paraphrases before / after | Correct abstentions before / after | Recall@3 before / after | MRR before / after |
| --- | --- | ---: | ---: | ---: | ---: |
| support | legacy | 14 / 14 | 1 / 1 | 0.646 / 0.646 | 0.639 / 0.639 |
| support | lexical | 18 / 18 | 2 / 22 | 0.688 / 0.688 | 0.682 / 0.682 |
| support | tinybert | 42 / 42 | 1 / 21 | 0.938 / 0.938 | 0.922 / 0.927 |
| support | minilm-l6 | 42 / 42 | 1 / 21 | 0.938 / 0.938 | 0.938 / 0.938 |
| support | bge-base | 42 / 42 | 1 / 21 | 0.938 / 0.938 | 0.938 / 0.938 |
| validation | legacy | 10 / 10 | 4 / 4 | 0.604 / 0.604 | 0.593 / 0.593 |
| validation | lexical | 12 / 12 | 25 / 29 | 0.625 / 0.625 | 0.620 / 0.620 |
| validation | tinybert | 43 / 43 | 11 / 15 | 0.948 / 0.948 | 0.926 / 0.926 |
| validation | minilm-l6 | 44 / 44 | 11 / 15 | 0.958 / 0.958 | 0.943 / 0.943 |
| validation | bge-base | 44 / 44 | 11 / 15 | 0.958 / 0.958 | 0.946 / 0.946 |

Some failures remain predictable. Row 9 of support gives a thumbnail width in pixels and asks for a count of thumbnails. The count rule can accept a number used for another purpose. Row 2 asks who signs a firmware release, while the record only gives a signature count. No rule resolves that question. The smaller gains on validation show why the mix of question types matters. These results do not establish accuracy on real conversations.

The original eleven-query smoke test preceded every replay. Legacy and lexical retrieved 9 of 10 answerable targets and hybrid retrieved all 10. The unrelated query stayed empty. All returned citations passed the source checks, including exact reopening for indexed search. No run used a generative model or incurred LLM tokens. Downstream savings were not measured.

## Resource observations and run IDs

Each row covers 144 timed cold CLI searches. CPU sums the timed child processes. Peak is the cumulative Unix child high-water mark including earlier setup and modes. Worker and Python resources are excluded from CPU and memory. Wall time includes process startup and worker round trips. Index size excludes source files and model weights. These single passes shared a machine with other checks, so timing differences cannot establish a speed change.

| Run | Set | Version | Worker | Mode | Citations | p50 ms | p95 ms | CPU ms | Peak bytes | Index bytes |
| --- | --- | --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 8368b9673eb74536bd3d0ec8e1289a50 | support | Base | tinybert | legacy | 566 | 20.11 | 48.92 | 2119.0 | 22474752 | 0 |
| 8368b9673eb74536bd3d0ec8e1289a50 | support | Base | tinybert | search | 144 | 39.39 | 76.05 | 4977.8 | 22474752 | 38839 |
| 8368b9673eb74536bd3d0ec8e1289a50 | support | Base | tinybert | hybrid | 169 | 177.50 | 210.77 | 10085.3 | 22474752 | 213742 |
| 21d03b27515c4abf8ac35d97ae625824 | support | Checked | tinybert | legacy | 566 | 49.94 | 171.38 | 9192.6 | 22507520 | 0 |
| 21d03b27515c4abf8ac35d97ae625824 | support | Checked | tinybert | search | 107 | 33.13 | 49.81 | 4621.3 | 22704128 | 38839 |
| 21d03b27515c4abf8ac35d97ae625824 | support | Checked | tinybert | hybrid | 132 | 188.11 | 303.33 | 14260.0 | 22704128 | 213742 |
| b47acb8651be4797b7b64ce530804def | support | Base | minilm-l6 | legacy | 566 | 11.25 | 29.33 | 1280.8 | 23179264 | 0 |
| b47acb8651be4797b7b64ce530804def | support | Base | minilm-l6 | search | 144 | 42.29 | 163.27 | 7644.4 | 23179264 | 38839 |
| b47acb8651be4797b7b64ce530804def | support | Base | minilm-l6 | hybrid | 169 | 167.10 | 301.66 | 11566.7 | 23179264 | 213742 |
| d6ccbfdf9d20437fbbde353151fcafe9 | support | Checked | minilm-l6 | legacy | 566 | 14.80 | 32.12 | 1821.5 | 23482368 | 0 |
| d6ccbfdf9d20437fbbde353151fcafe9 | support | Checked | minilm-l6 | search | 107 | 31.56 | 48.55 | 3971.9 | 23482368 | 38839 |
| d6ccbfdf9d20437fbbde353151fcafe9 | support | Checked | minilm-l6 | hybrid | 132 | 164.63 | 189.32 | 9045.0 | 23482368 | 213742 |
| 9566498fea104c7cb88ec23db77a382a | support | Base | bge-base | legacy | 566 | 11.53 | 27.11 | 1262.6 | 23285760 | 0 |
| 9566498fea104c7cb88ec23db77a382a | support | Base | bge-base | search | 144 | 35.25 | 109.19 | 5887.9 | 23285760 | 38839 |
| 9566498fea104c7cb88ec23db77a382a | support | Base | bge-base | hybrid | 169 | 181.46 | 300.05 | 12580.1 | 23285760 | 213742 |
| 6a46c4928fe842828a9c4c3d580164d9 | support | Checked | bge-base | legacy | 566 | 19.86 | 138.72 | 4913.5 | 23019520 | 0 |
| 6a46c4928fe842828a9c4c3d580164d9 | support | Checked | bge-base | search | 107 | 32.63 | 148.56 | 6686.7 | 23019520 | 38839 |
| 6a46c4928fe842828a9c4c3d580164d9 | support | Checked | bge-base | hybrid | 132 | 163.77 | 225.74 | 9737.2 | 23019520 | 213742 |
| 047260c169c44e708a5d5bf583222f41 | validation | Base | tinybert | legacy | 412 | 10.04 | 25.94 | 1180.7 | 22556672 | 0 |
| 047260c169c44e708a5d5bf583222f41 | validation | Base | tinybert | search | 109 | 29.99 | 56.08 | 3936.0 | 22556672 | 36769 |
| 047260c169c44e708a5d5bf583222f41 | validation | Base | tinybert | hybrid | 157 | 171.55 | 242.24 | 8623.3 | 22556672 | 211721 |
| b9666579a9cd4224910605cb2b738622 | validation | Checked | tinybert | legacy | 412 | 16.48 | 74.45 | 2500.4 | 22806528 | 0 |
| b9666579a9cd4224910605cb2b738622 | validation | Checked | tinybert | search | 105 | 52.69 | 178.98 | 5648.7 | 22806528 | 36769 |
| b9666579a9cd4224910605cb2b738622 | validation | Checked | tinybert | hybrid | 153 | 190.74 | 357.45 | 13491.3 | 22806528 | 211721 |
| 0ccd71916c0d4b46a08ef766df35a586 | validation | Base | minilm-l6 | legacy | 412 | 15.87 | 63.91 | 1294.7 | 22327296 | 0 |
| 0ccd71916c0d4b46a08ef766df35a586 | validation | Base | minilm-l6 | search | 109 | 32.37 | 121.82 | 4058.6 | 22327296 | 36769 |
| 0ccd71916c0d4b46a08ef766df35a586 | validation | Base | minilm-l6 | hybrid | 157 | 167.98 | 218.92 | 9101.2 | 22327296 | 211721 |
| 0ee0a5fa20124d98a4e4db90e7cd69b5 | validation | Checked | minilm-l6 | legacy | 412 | 15.64 | 43.67 | 2136.7 | 22458368 | 0 |
| 0ee0a5fa20124d98a4e4db90e7cd69b5 | validation | Checked | minilm-l6 | search | 105 | 39.46 | 61.75 | 5085.1 | 22458368 | 36769 |
| 0ee0a5fa20124d98a4e4db90e7cd69b5 | validation | Checked | minilm-l6 | hybrid | 153 | 180.21 | 330.13 | 13834.9 | 22458368 | 211721 |
| b5ca1f9f4e044304a9f758475c86d0f4 | validation | Base | bge-base | legacy | 412 | 9.91 | 31.65 | 1243.3 | 23035904 | 0 |
| b5ca1f9f4e044304a9f758475c86d0f4 | validation | Base | bge-base | search | 109 | 31.94 | 77.16 | 4013.9 | 23035904 | 36769 |
| b5ca1f9f4e044304a9f758475c86d0f4 | validation | Base | bge-base | hybrid | 157 | 167.09 | 309.94 | 9730.1 | 23035904 | 211721 |
| d087f0806797461fbfa3a20cb23dd158 | validation | Checked | bge-base | legacy | 412 | 17.44 | 59.12 | 2786.6 | 22708224 | 0 |
| d087f0806797461fbfa3a20cb23dd158 | validation | Checked | bge-base | search | 105 | 45.60 | 119.50 | 7322.2 | 22708224 | 36769 |
| d087f0806797461fbfa3a20cb23dd158 | validation | Checked | bge-base | hybrid | 153 | 180.39 | 355.54 | 14023.5 | 22708224 | 211721 |

## Per-query results

Read each string left to right in fixture order, one digit per record. The first two strings give the rank of the target or zero if missing. The last gives one for an empty result on the missing-fact question and zero for a false return. Search is default lexical. Legacy and search use the TinyBERT runs as above.

| Set | Version | Mode | Exact | Paraphrase | Abstained |
| --- | --- | --- | --- | --- | --- |
| support | Base | bge-base | `111111111111111111111111111111111111111111111111` | `111111010111011011110111011111111111111111111111` | `000000000000000000000000000000000000000000000100` |
| support | Base | legacy | `111111111111111111111111111111111111111111111111` | `000010000010020000005080071000241110100062111010` | `000000000001000000000000000000000000000000000000` |
| support | Base | minilm-l6 | `111111111111111111111111111111111111111111111111` | `111111010111011011110111011111111111111111111111` | `000000000000000000000000000000000000000000000100` |
| support | Base | search | `111111111111111111111111111111111111111111111111` | `000011000011010020010001001000000111100001111010` | `000000010000000000000000000000000000000000000100` |
| support | Base | tinybert | `111111111111111111111111111111111111111111111111` | `211111010111011021110111011111111111111211111111` | `000000000000000000000000000000000000000000000100` |
| support | Checked | bge-base | `111111111111111111111111111111111111111111111111` | `111111010111011011110111011111111111111111111111` | `001011100100011011001000100100011000010101001111` |
| support | Checked | legacy | `111111111111111111111111111111111111111111111111` | `000010000010020000005080071000241110100062111010` | `000000000001000000000000000000000000000000000000` |
| support | Checked | minilm-l6 | `111111111111111111111111111111111111111111111111` | `111111010111011011110111011111111111111111111111` | `001011100100011011001000100100011000010101001111` |
| support | Checked | search | `111111111111111111111111111111111111111111111111` | `000011000011010020010001001000000111100001111010` | `001011110100011011001000100100011000010101001111` |
| support | Checked | tinybert | `111111111111111111111111111111111111111111111111` | `111111010111011021110111011111111111111211111111` | `001011100100011011001000100100011000010101001111` |
| validation | Base | bge-base | `111111111111111111111111111111111111111111111111` | `111211111111111111311111111101111101101101111111` | `101000000000110000000100010100010000000001000110` |
| validation | Base | legacy | `111111111111111111111111111111111111111111111111` | `001000100110000060004001000000503803370001000001` | `000000000000101000000000000000010000000000000010` |
| validation | Base | minilm-l6 | `111111111111111111111111111111111111111111111111` | `111211111111112111211111111101111101101101111111` | `101000000000110000000100010100010000000001000110` |
| validation | Base | search | `111111111111111111111111111111111111111111111111` | `011010100120100001000001000001000000000000010010` | `101000000000111000111101011101110100101111100110` |
| validation | Base | tinybert | `111111111111111111111111111111111111111111111111` | `111211111112115111311111111101111301101101111111` | `101000000000110000000100010100010000000001000110` |
| validation | Checked | bge-base | `111111111111111111111111111111111111111111111111` | `111211111111111111311111111101111101101101111111` | `111100000000110100000100010100010010000001000110` |
| validation | Checked | legacy | `111111111111111111111111111111111111111111111111` | `001000100110000060004001000000503803370001000001` | `000000000000101000000000000000010000000000000010` |
| validation | Checked | minilm-l6 | `111111111111111111111111111111111111111111111111` | `111211111111112111211111111101111101101101111111` | `111100000000110100000100010100010010000001000110` |
| validation | Checked | search | `111111111111111111111111111111111111111111111111` | `011010100120100001000001000001000000000000010010` | `111100000000111100111101011101110110101111100110` |
| validation | Checked | tinybert | `111111111111111111111111111111111111111111111111` | `111211111112115111311111111101111301101101111111` | `111100000000110100000100010100010010000001000110` |
