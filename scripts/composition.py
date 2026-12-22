"""Replay synthetic Git changes or score a frozen schedule of recorded outcomes."""
import argparse
import collections
import itertools
import json
import os
from pathlib import Path
import random
import re
import subprocess
import sys
import tempfile

FIXTURE = Path(__file__).resolve().parents[1] / "fixtures/composition/checks/pairs.json"
ARMS = "ABC"
OUTCOMES = {"passed", "failed", "conflict", "timeout", "denied", "canceled", "unsafe"}
FIELDS = {"revision", "case", "repetition", "arm", "outcome"}


def unique(items):
    result = {}
    for key, value in items:
        if key in result:
            raise ValueError("duplicate key")
        result[key] = value
    return result


def parse(text):
    return json.loads(text, object_pairs_hook=unique)


def delivery(root):
    # The receiver must decode the format actually written by the producer.
    emit = (root / "producer").read_text(encoding="ascii")
    accept = (root / "consumer").read_text(encoding="ascii")
    event = {"id": 7, "name": "ready"}
    wire = {"A": json.dumps(event), "B": json.dumps([7, "ready"])}[emit]
    if emit not in accept:
        return "failed"
    decoded = json.loads(wire)
    if emit == "B":
        decoded = dict(zip(("id", "name"), decoded))
    return "passed" if decoded == event else "failed"


def pair(root, base, left, right):
    env = {k: v for k, v in os.environ.items() if not k.upper().startswith("GIT_")}
    env.update(GIT_CONFIG_NOSYSTEM="1", GIT_CONFIG_GLOBAL=os.devnull,
               GIT_AUTHOR_NAME="Fixture", GIT_AUTHOR_EMAIL="fixture@example.invalid",
               GIT_COMMITTER_NAME="Fixture", GIT_COMMITTER_EMAIL="fixture@example.invalid")

    def git(*args):
        return subprocess.run(["git", *args], cwd=root, env=env, capture_output=True,
                              timeout=30, check=True).stdout.strip()

    def commit(values, label):
        for name, value in values.items():
            if name not in ("producer", "consumer", "title", "caption"):
                raise ValueError("unknown fixture field")
            (root / name).write_text(value, encoding="ascii")
        git("add", ".")
        git("commit", "-qm", label)

    git("init", "-q", "--template=", "-b", "base")
    commit(base, "base")
    if delivery(root) != "passed":
        raise ValueError("broken base")
    results = []
    for side, patch in (("left", left), ("right", right)):
        git("checkout", "-qb", side, "base")
        commit(patch, side)
        results.append(delivery(root))
    git("checkout", "-q", "left")
    try:
        git("merge", "--no-ff", "--no-edit", "right")
    except subprocess.CalledProcessError:
        if not git("ls-files", "-u"):
            raise
        return results + ["conflict"]
    return results + [delivery(root)]


def replay():
    fixture = parse(FIXTURE.read_text(encoding="utf-8"))
    results = {}
    for case, (left, right, expected) in fixture["pairs"].items():
        with tempfile.TemporaryDirectory(prefix="composition replay ") as tmp:
            actual = pair(Path(tmp), fixture["base"], left, right)
        if actual != ["passed", "passed", expected]:
            raise ValueError(f"{case}: unexpected outcomes {actual}")
        results[case] = actual
    return results


def identifier(value):
    return isinstance(value, str) and re.fullmatch(r"[a-zA-Z0-9._-]{1,128}", value)


def schedule(plan):
    if not isinstance(plan, dict) or set(plan) != {"revision", "cases", "repetitions"}:
        raise ValueError("invalid manifest")
    cases, repeats = plan["cases"], plan["repetitions"]
    if (not identifier(plan["revision"]) or not isinstance(cases, list)
            or not 1 <= len(cases) <= 256 or not all(map(identifier, cases))
            or len(set(cases)) != len(cases) or type(repeats) is not int
            or not 1 <= repeats <= 100):
        raise ValueError("invalid case list, revision or repetitions")
    return sorted(cases), range(1, repeats + 1)


def interval(differences, repetitions):
    # Sample whole cases with all their paired repetitions.
    rng = random.Random(0)
    n = len(differences)
    samples = sorted(sum(rng.choices(differences, k=n)) / (n * repetitions)
                     for _ in range(10_000))
    return [samples[249], samples[9749]]


def score(plan, rows):
    cases, repeats = schedule(plan)
    cells = dict.fromkeys(itertools.product(cases, repeats, ARMS))
    for line, text in enumerate(rows, 1):
        row = parse(text)
        if (not isinstance(row, dict) or set(row) != FIELDS
                or row["revision"] != plan["revision"]
                or not identifier(row["case"]) or not identifier(row["arm"])
                or type(row["repetition"]) is not int
                or not isinstance(row["outcome"], str) or row["outcome"] not in OUTCOMES):
            raise ValueError(f"invalid trial on line {line}")
        key = row["case"], row["repetition"], row["arm"]
        if key not in cells or cells[key] is not None:
            raise ValueError(f"unscheduled or duplicate trial on line {line}")
        cells[key] = row["outcome"]

    counts = {arm: collections.Counter(cells[c, r, arm] or "unknown"
                                       for c in cases for r in repeats) for arm in ARMS}
    passed = {arm: counts[arm]["passed"] for arm in ARMS}
    unknown = {arm: counts[arm]["unknown"] for arm in ARMS}
    bounds = None
    if "unsafe" in cells.values():
        decision = "stop"
    elif any(unknown.values()) or len(cases) < 6 or len(repeats) < 3:
        decision = "inconclusive"
    else:
        def hits(case, arm):
            return sum(cells[case, r, arm] == "passed" for r in repeats)
        bounds = interval([hits(c, "C") - hits(c, "B") for c in cases], len(repeats))
        decision = "signal" if bounds[0] > 0 and passed["C"] >= passed["A"] else "hold"
    return dict(revision=plan["revision"], scheduled=len(cases) * len(repeats),
                counts=counts, passed=passed, unknown=unknown,
                interval=bounds, decision=decision)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    commands.add_parser("replay")
    commands.add_parser("score").add_argument("manifest", type=Path)
    args = parser.parse_args()
    try:
        if args.command == "replay":
            result = replay()
        else:
            result = score(parse(args.manifest.read_text(encoding="utf-8")), sys.stdin)
    except (OSError, ValueError, RecursionError, subprocess.SubprocessError) as error:
        parser.error(str(error))
    print(json.dumps(result, sort_keys=True))


if __name__ == "__main__":
    main()
