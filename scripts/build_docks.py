"""Write a golden suite from reviewed datagen task records. Never execute a dataset command."""
import hashlib
import json
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
TASKS = ("cancel", "move", "availability", "usage")
TEST = "go test -count=1 -timeout 30s ./fixtures/docks/ || { echo 'booking service checks failed'; exit 1; }"
SCOPE = (
    "changes=$(git status --porcelain --ignored --untracked-files=all -- . ':(exclude)fixtures/docks/service.go') "
    "&& [ -z \"$changes\" ] && [ -f fixtures/docks/service.go ] && [ ! -L fixtures/docks/service.go ] "
    "|| { echo 'change only fixtures/docks/service.go'; exit 1; }"
)


def unique(pairs):
    result = dict(pairs)
    if len(result) != len(pairs):
        raise ValueError("duplicate member")
    return result


def build(dataset):
    manifest = json.loads((dataset / "manifest.json").read_bytes(), object_pairs_hook=unique)
    counts = {"records": len(TASKS), "accepted": len(TASKS), "rejected": 0}
    if (manifest["recipe"]["kind"] != "task" or manifest["recipe"]["name"] != "docks"
            or manifest["counts"] != counts):
        raise ValueError("expected a complete docks task dataset")
    raw = (dataset / "data.jsonl").read_bytes()
    if hashlib.sha256(raw).hexdigest() != manifest["files"]["data.jsonl"]["sha256"]:
        raise ValueError("task data differs from the manifest")
    # Keep suite policy and the first gate in sync with the existing Go coding suite.
    golden = json.loads((ROOT / "suites/golden/gobench.json").read_bytes())
    suite = {k: golden[k] for k in ("dir", "hide", "mode", "parallel", "max_turns", "timeout", "matrix", "repeats")}
    first = golden["tasks"][0]["gate"][0]
    suite["tasks"] = []
    lines = raw.splitlines()
    if len(lines) != len(TASKS):
        raise ValueError("unexpected task count")
    for name, line in zip(TASKS, lines):
        row = json.loads(line.decode("utf-8"), object_pairs_hook=unique)
        if (set(row) != {"id", "prompt", "gate"} or row["id"] != "docks-" + name or row["gate"] != [TEST]
                or not isinstance(row["prompt"], str) or "\0" in row["prompt"]
                or not row["prompt"].endswith("Do not run git.")):
            raise ValueError("unexpected task shape, ID, instructions or command")
        # Refuse a pre-existing destination even if a separate scope check was skipped.
        install = ("set -C; dst=fixtures/docks/contract_test.go; "
                   "[ ! -L fixtures ] && [ ! -L fixtures/docks ] && [ ! -L fixtures/docks/checks ] "
                   "&& [ ! -e \"$dst\" ] && [ ! -L \"$dst\" ] "
                   f"&& cat fixtures/docks/checks/{name}_test.go.txt > \"$dst\" "
                   "|| { echo 'could not install booking checks'; exit 1; }")
        suite["tasks"].append({"id": row["id"], "prompt": row["prompt"], "gate": [first, SCOPE, install, TEST]})
    return suite


if __name__ == "__main__":
    if len(sys.argv) != 3:
        raise SystemExit("use build_docks.py DATASET NEW_SUITE.json")
    suite = build(Path(sys.argv[1]))
    with Path(sys.argv[2]).open("x", encoding="utf-8", newline="\n") as out:
        json.dump(suite, out, ensure_ascii=False, indent=2)
        out.write("\n")
