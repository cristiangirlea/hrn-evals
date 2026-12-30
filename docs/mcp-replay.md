# Replaying MCP tool scenarios

An MCP server tells a coding agent things, and the agent acts on them. When the server changes,
its unit tests may still pass while an agent is told something else. `mcpreplay` replays a fixed
list of tool calls against the real server, in a copy of a small synthetic repository, and compares
every answer with a baseline a person approved. It runs no model, so it costs nothing to repeat.

It is one Go program that uses only the standard library, and it works with any MCP server on stdio.

## Quick start

With Go 1.26 or later, from a checkout of this repository, in bash (Git Bash on Windows):

```bash
tools=$(mktemp -d)
go build -o "$tools/" ./cmd/mcpreplay ./examples/mcp-replay/server
"$tools/mcpreplay" run examples/mcp-replay/glossary -- "$tools/server"
```

The [example](../examples/mcp-replay) holds a one-tool server and a scenario in which an unknown term
is refused and a known one answers. The report ends with exit status 0. Now change `define` in
`examples/mcp-replay/server/main.go`, for example the words `known terms`, build again and run again:
the report names the step, the expected answer and the actual one, and exits 1.

To use it on your own server, install it and make a suite beside your code:

```bash
go install github.com/cristiangirlea/hrn-evals/cmd/mcpreplay@latest
```

## A suite

```text
my-suite/
  repo/                          the synthetic repository the server works on
  scenarios/<name>.json          what to ask and what must hold, written by hand
  baselines/<name>/0001.json     the approved answers, written only by mcpreplay approve
```

Names use lower-case letters, digits and hyphens. Put only made-up content under `repo/`. Links are
refused there, and every byte counts towards the fingerprint, so give the suite LF line endings in
`.gitattributes`.

A scenario:

```json
{
  "schema": "mcpreplay.scenario/1",
  "objective": "Learn what the numbered unloading space is called, starting from a word the glossary does not have.",
  "steps": [
    {
      "name": "ask-unknown",
      "tool": "define",
      "arguments": {"term": "dock"},
      "expect": {"outcome": "tool_error", "mentions": ["known terms"]}
    },
    {
      "name": "ask-known",
      "tool": "define",
      "arguments": {"term": "bay"},
      "from": {"term": "ask-unknown"},
      "expect": {"outcome": "ok"}
    }
  ]
}
```

| Field of a step | Meaning |
|---|---|
| `name` | A label for reports, unique in the scenario. |
| `tool`, `arguments` | The call. `{repo}` in a text argument becomes the path of the working copy. |
| `expect.outcome` | `ok`, `tool_error` (the tool answered with `isError`) or `rpc_error` (the server refused the call itself). |
| `expect.mentions` | Optional. Texts the answer must contain. Field names do not count. |
| `from` | Optional. For a text argument, the earlier step whose answer must contain its value. This shows that an agent could have learned the value there. |
| `ignore` | Optional. JSON pointers into the normalized answer, such as `/structured/created`, whose value is replaced by `<ignored>`. One that points at nothing fails. |

The server and `--setup` commands are found in `PATH`, or as a path from the directory you are in. Start
the path with `{repo}/` for a program inside the copy.

A scenario is data. It cannot name a command, a script or a file to run. Unknown fields and repeated
keys are errors, so a misspelt field is never skipped.

## Commands

```text
mcpreplay validate SUITE
mcpreplay run [flags] SUITE [SCENARIO...] -- SERVER [ARG...]
mcpreplay approve [flags] --fingerprint DIGEST --reason TEXT SUITE SCENARIO -- SERVER [ARG...]
mcpreplay diff SUITE SCENARIO [OLDER NEWER]
```

- **`validate`** reads the files alone. It finds an invalid file, an edited baseline, a changed `repo/`
  and a scenario whose calls no longer match its baseline.
- **`run`** replays and reports. It never writes to the suite.
- **`approve`** replays again and adds the next baseline, if the fingerprint is the one given.
- **`diff`** compares two approved baselines, by default the last two.

| Flag of `run` and `approve` | Meaning |
|---|---|
| `--setup "COMMAND ARG..."` | Run this in the copy before the first replay, such as an indexer. May be repeated. It is split at spaces, with no shell and no quoting. `{repo}` is replaced after the split, so a path with spaces is safe. |
| `--env NAME` or `--env NAME=VALUE` | Pass a variable on to the server and the setup. |
| `--repeat N` | Replay each scenario N times and require one fingerprint. The default is 3. |
| `--timeout DURATION` | For the start and for each call. The default is `30s`. |
| `--fingerprint`, `--reason` | `approve` only: what you reviewed, and why it is right. |
| `--answers` | `run` only: print every answer in full. Scenarios without a baseline always do. |
| `--json` | `run` only: the report as JSON (`mcpreplay.report/1`), with every mismatch and the time of every replay. |

| Exit status | Meaning |
|---|---|
| 0 | Every scenario passed. |
| 1 | A scenario failed, has no baseline yet, or an approval was refused. |
| 2 | The files are invalid, or the server or the setup could not run. |

## What a replay does

1. It copies `repo/` to a temporary directory and runs the setup there once.
2. Before each replay it puts the copy back as the setup left it, at the same path, and starts a new
   server process.
3. It sends the calls in order, one at a time, and stops the server.
4. It checks the scenario's expectations, compares with the current baseline and compares the replays
   with each other.

Answers are normalized before they are compared:

| In the answer | Becomes |
|---|---|
| The path of the copy, with `\`, `/` or JSON-escaped `\\`, and the path below it | `{repo}` and forward slashes |
| CRLF | LF |
| Text of a content item or its resource | A list of lines |
| `1.0`, `1e0` | `1`, with no digit rounded |
| Key order; `_meta` of a content item or its resource | Not significant; left out |
| What `ignore` names | `<ignored>` |

Of a tool's answer, `content` and `structuredContent` are kept; of a refused call, the error's `code`,
`message` and `data`. Every value in them counts except what the table names. An answer that still holds
the temporary directory in another form fails and names the place.

Keys are normalized too. When two keys of one object would become the same, no value is dropped: a key
that was already spelled that way keeps the name, or else the first in sorted order takes it, and the
others stay as the server wrote them. A path that stays that way fails as a `temporary path`.

A message that JSON readers would change without a word is refused, and the replay ends with an error: a
key that appears twice, bytes that are not UTF-8, or half of a surrogate pair such as `\ud83d`. So is an
answer whose `isError` is not a boolean, or whose content item or resource has a `text` that is not a string.

The **fingerprint** is the SHA-256 of the files under `repo/` and, for each call, the tool, the
arguments, the outcome and the normalized answer. Step names, reasons and the server's version are
labels and do not change it. A new server version that answers the same therefore needs no approval.

## Reading a failure

The report shows the objective, each step with the expected and actual answer, the fingerprint and
the first mismatch. Its kinds:

| Kind | Meaning |
|---|---|
| `result`, `outcome` | The answer differs from the approved one, or from `expect.outcome`. |
| `mention`, `origin` | `expect.mentions` or `from` does not hold. |
| `missing call`, `extra call`, `changed order`, `changed arguments`, `different call` | The scenario's calls are no longer the approved ones. Later answers are not compared. |
| `repository` | A file under `repo/` changed. |
| `unstable ...` | Two replays in one run differ. |
| `ignore`, `temporary path` | The scenario's `ignore` list needs a correction. |
| `model call` | The server asked its client to run a model (`sampling/createMessage`). The request is refused. |

## Approving a baseline

A baseline is never updated on its own. Run the scenario, read the answers and the mismatches, then
pass the fingerprint you read together with the reason:

```bash
"$tools/mcpreplay" approve --fingerprint sha256:... --reason "The refusal now lists every term." \
  examples/mcp-replay/glossary unknown-term -- "$tools/server"
```

`approve` refuses when the replay gives another fingerprint, an expectation fails, the replays differ
or the behaviour is already approved. It also refuses an answer that holds your home directory or
something shaped like a common credential. That check is a last look, not a secret scanner.

Each approval adds a numbered file that names the fingerprint before it. Earlier files stay as they are:
a missing one, or one whose calls or answers were edited, is an error. Commit the new file so that the
change is reviewed with its reason; `mcpreplay diff` shows what changed. Only git shows that the newest
file was deleted, or that a reason or a step name was edited.

## The adamap scenarios

[`fixtures/mcp-replay/map`](../fixtures/mcp-replay/map) replays three scenarios on
[adamap](https://github.com/cristiangirlea/adanext-map), the real server and the real indexer on a
two-package Go module:

| Scenario | What it shows |
|---|---|
| `find-symbol` | A definition is found, then its caller. |
| `ambiguous-symbol` | `Cancel` fits two symbols and is refused with both listed. The exact symbol from that answer gives its uses. |
| `missing-symbol` | A misspelt name is refused with a pointer to `find_symbol`, a shorter search finds the name, and its callers answer the question. |

```bash
go install github.com/cristiangirlea/adanext-map/cmd/adamap@1b95df288208caaf466a47cebb8e4f1cfad73168
go install github.com/scip-code/scip-go/cmd/scip-go@v0.2.7
scripts/map-scenarios.sh run
```

CI does the same with the same versions. To move to a newer adamap, change the version here and in
`.github/workflows/ci.yml`, run the script, and approve what changed.

Measured on 2026-12-25 with `--repeat 20`, so 60 replays and 140 tool calls per system:

| System | Passed | Setup, with indexing | Median replay | Median of its calls | Model calls |
|---|---|---:|---:|---:|---:|
| Windows 11, Go 1.26 | 60 of 60 | 1.0 s | 30 to 38 ms | 2.7 to 3.7 ms | 0 |
| Linux container on that computer, no network, Go 1.26 | 60 of 60 | 0.7 s | 81 to 91 ms | 2.3 to 4.1 ms | 0 |

Both gave the approved fingerprints. A replay's time is mostly starting the server process.
Changing one line of adamap so that references are one line off fails all three scenarios.

## With a coding agent

The command, its exit status and its first mismatch are the whole interface, so it works the same for
Claude Code, Codex, another agent or a person. Put it with your other checks in `AGENTS.md` or
`CLAUDE.md`, and say who approves:

```text
After changing the MCP server run: mcpreplay run tests/mcp -- ./my-server
If it fails, fix the server. Never run mcpreplay approve; show the report and ask.
```

In an `hrn` eval or batch the `run` command is a gate as it is: it exits non-zero and prints why.
hrn watch shows it there with the task's other gates, so there is no separate page for replays.

## Versions

The `schema` field of each file names its kind and version. All are at version 1.

- Any new, removed or renamed field, and any change to normalization or the fingerprint, is a new
  version, because unknown fields are errors.
- A newer `mcpreplay` keeps reading the older versions and checks each baseline by its own version's
  rules. An older `mcpreplay` refuses a newer file and says to use a newer one.
- Baselines are not converted. To move one to a new version, replay the scenario and approve it again;
  the older file stays as history.
- A scenario is moved by editing it and its `schema`. The release notes list the edits.

## Limits

- **This is not an evaluation of an agent.** A replay shows that the server gives the approved answers to
  the approved calls. It does not show that a model would choose those calls, understand the answers or
  finish the task. Use `hrn eval` for that, on live runs.
- Tool names, descriptions and input schemas also steer a model, and a replay does not compare them.
- The model call count is what the server asks of its client. A server that calls a model by itself is
  not visible here; run it without a network to rule that out, as in the measurement above.
- `mcpreplay` starts the commands you name with your rights and is not a sandbox. It withholds
  environment variables such as API keys, but files in your home directory stay readable. Replay
  servers you trust, or use a container.
- Stdio only, one call at a time, on MCP versions 2024-11-05 to 2025-11-25. Progress and log messages are
  not compared, and requests from the server other than `ping` are refused.
- Below the working copy, a path is normalized up to the first space.
- The path of the copy has the same length on every run on one computer, not on every computer. An answer
  that depends on that length, such as a byte count of a text with the full path in it, needs `ignore`
  or a server that answers with relative paths.
- Images and other binary content are stored whole in the baseline.
