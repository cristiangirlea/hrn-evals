"""Cold CLI replay on fictional records. No agent, provider or external data."""
import argparse
import ctypes
import hashlib
import json
import math
import os
from pathlib import Path
import re
import subprocess
import tempfile
import time
import uuid


def cases():
    path = Path(__file__).resolve().parents[2] / "fixtures/recall/cases.json"
    corpus = json.loads(path.read_text(encoding="utf-8"))
    return corpus["events"], corpus["queries"]


CORPORA = ("independent", "validation", "support", "units")


def independent(corpus="independent"):
    if corpus not in CORPORA:
        raise ValueError("unknown corpus")
    path = Path(__file__).resolve().parents[2] / "fixtures/recall" / (corpus + ".json")
    events, queries = [], []
    for i, (event, exact, paraphrase, missing) in enumerate(json.loads(path.read_text(encoding="utf-8"))):
        if (not isinstance(event, list) or len(event) != 4
                or not all(isinstance(s, str) and s.strip() for s in [*event, exact, paraphrase, missing])
                or exact.casefold() not in event[3].casefold()):
            raise ValueError("invalid independent case")
        events.append(event)
        queries.extend([(exact, i), (paraphrase, i), (missing, None)])
    if len(events) != 48 or len({q.casefold() for q, _ in queries}) != len(queries):
        raise ValueError("incomplete or duplicate independent cases")
    return events, queries


def independent_score(rows):
    # Each record contributes one exact query, one paraphrase and one near miss.
    if not rows or len(rows) % 3 or any(
            a is None or a != b or c is not None
            for (a, _), (b, _), (c, _) in zip(rows[::3], rows[1::3], rows[2::3])):
        raise ValueError("expected complete independent triples")
    exact, paraphrase, missing = rows[::3], rows[1::3], rows[2::3]
    false = sum(bool(hits) for _, hits in missing)
    return dict(score(exact + paraphrase), exact=score(exact), paraphrase=score(paraphrase),
                exact_ranks=ranks_of(exact), paraphrase_ranks=ranks_of(paraphrase),
                abstained=[not hits for _, hits in missing],
                false_returns=false, no_answer_accuracy=(len(missing) - false) / len(missing))


def verify(hit, expected):
    if (not re.fullmatch("[a-f0-9]{64}", hit.get("Ref", "")) or
            hit != dict(expected, Ref=hit["Ref"])):
        raise ValueError("citation differs from the synthetic source")


def expected_hit(record, text):
    kind = record["kind"]
    origin = "user" if kind in ("objective", "decision") else "assistant"
    result = dict(record, Text=text, Origin=origin)
    if kind == "check":
        source = dict(Scope=dict(User="reader", TenantID="lab", ProjectID="demo", Revision="r1"),
                      Kind=2, Topic=record["topic"], RunID="demo", Path="", FirstLine=0, LastLine=0)
        evidence = dict(Source=source, Approved=True, Sequence=0, Value="failed", NextStep="")
        encoded = json.dumps(evidence, separators=(",", ":")).encode()
        result.update(Origin="reviewed-check",
                      Check=dict(Source=source, Digest=list(hashlib.sha256(encoded).digest())))
    return result


def denial(code, output, diagnostic):
    if code != 1 or output or diagnostic != b"project brief or citation unavailable\n":
        raise ValueError("unexpected rejection or disclosure")


def legacy_hits(output, events):
    if not output:
        return []
    hits = []
    for block in output.removesuffix("\n").split("\n\n"):
        m = re.fullmatch(r"session:demo#([0-9]+)  session  (.*?)  "
                         r"excerpt of an earlier message from the user\n> (.*)", block)
        if not m:
            raise ValueError("foreign or malformed legacy result")
        i = int(m[1])
        if (i >= len(events) or i in hits or m[2] != f"2026-01-01T00:00:{i:02}Z"
                or m[3] != events[i][3]):
            raise ValueError("wrong legacy citation")
        hits.append(i)
    return hits


def validate_result(result, mode):
    if result["Mode"] != ("hybrid" if mode == "hybrid" else "lexical"):
        raise ValueError("unexpected fallback")
    hits = result["Hits"]
    if (not isinstance(hits, list) or len(hits) > 8 or
            result["Status"] != ("evidence" if hits else "no-answer")):
        raise ValueError("inconsistent evidence status")


def resources(samples):
    ms = sorted(t for t, _, _ in samples)
    return dict(queries=len(ms), p50_ms=ms[math.ceil(.50*len(ms))-1],
                p95_ms=ms[math.ceil(.95*len(ms))-1],
                cpu_ms=sum(x for _, x, _ in samples), peak_bytes=max(x for _, _, x in samples))


def ranks_of(rows):
    return [hits.index(want) + 1 if want in hits else 0
            for want, hits in rows if want is not None]


def score(rows):
    if any(want is None and found for want, found in rows):
        raise ValueError("no-answer case returned evidence")
    ranks = ranks_of(rows)
    return {"recall_at_3": sum(0 < r <= 3 for r in ranks) / len(ranks),
            "mrr": sum(1 / r for r in ranks if r) / len(ranks),
            "top1_accuracy": ranks.count(1) / len(ranks)}


def projection(agent, kind, topic, text):
    user = kind in ("objective", "decision")
    role = "user" if user else "assistant"
    if agent == "ada":
        return {"message": {"Role": role, "Content": [{"Type": "text", "Text": text}]}}
    if agent == "claude":
        return {"type": role, "message": {"role": role, "content": text}}
    if agent == "codex":
        return {"type": "response_item", "payload": {"type": "message", "role": role,
                "content": [{"type": "input_text" if user else "output_text", "text": text}]}}
    if kind == "check":
        return {"run": "demo", "topic": topic, "revision": "r1", "outcome": text.split()[-1]}
    return {"final": text, "status": "done"}


def write(path, obj):
    data = json.dumps(obj).encode()
    path.write_bytes(data)
    return data


def prepare(root, events, hybrid):
    session = root / "sessions/demo"
    session.mkdir(parents=True)
    grant = dict(version=1, user="reader", tenant="lab", project="demo", bridge=hybrid, records=[])
    history = []
    for i, (agent, kind, topic, text) in enumerate(events):
        stamp = f"2026-01-01T00:00:{i:02}Z"
        data = json.dumps(projection(agent, kind, topic, text)).encode()
        digest = hashlib.sha256(data).hexdigest()
        (root / f"recall-{digest}.json").write_bytes(data)
        grant["records"].append(dict(agent=agent, session="demo", turn=f"t{i}", sequence=i+1,
                                     time=stamp, revision="r1", kind=kind, topic=topic, digest=digest))
        history.append(json.dumps(dict(time=stamp, message={"Role": "user", "Content": [
            {"Type": "text", "Text": text}]})) + "\n")
    write(session / "meta.json", {"id": "demo", "user": "reader", "updated": stamp})
    (session / "messages.jsonl").write_bytes("".join(history).encode())
    write(root / "recall.json", grant)
    return grant


def windows_usage(process):
    from ctypes import wintypes
    handle = wintypes.HANDLE(process._handle)
    times = (ctypes.c_ulonglong * 4)()
    pointers = [ctypes.byref(times, i * 8) for i in range(4)]
    if not ctypes.windll.kernel32.GetProcessTimes(handle, *pointers):
        raise OSError("process times unavailable")

    class Counters(ctypes.Structure):
        _fields_ = [("size", wintypes.DWORD), ("faults", wintypes.DWORD),
                    ("peak", ctypes.c_size_t), ("rest", ctypes.c_size_t * 7)]

    counters = Counters()
    size = ctypes.sizeof(counters)
    counters.size = size
    if not ctypes.windll.psapi.GetProcessMemoryInfo(handle, ctypes.byref(counters), size):
        raise OSError("working set unavailable")
    return (times[2] + times[3]) / 10000, counters.peak


class Replay:
    def __init__(self, ada, root):
        self.ada, self.root = ada, root
        self.config = root / "settings.json"
        self.settings = dict(owner="reader", data_dir=str(root), chat_provider="unused",
                             hrn=dict(home=str(root / "hrn")),
                             knowledge=dict(tenant_id="lab", project_id="demo", revision="r1",
                                            backend="unused", model="unused"))
        write(self.config, self.settings)

    def call(self, *args, legacy=False, deny=False, metrics=None):
        command = [self.ada, "search" if legacy else "recall", "-config", self.config, "--", *args]
        env = dict(os.environ, HRN_HOME=str(self.root / "hrn"))
        start = time.perf_counter()
        if os.name != "nt":
            import resource
            before = resource.getrusage(resource.RUSAGE_CHILDREN)
        with subprocess.Popen(command, env=env, stdout=subprocess.PIPE,
                              stderr=subprocess.PIPE, stdin=subprocess.DEVNULL) as child:
            try:
                output, diagnostic = child.communicate(timeout=15)
            except subprocess.TimeoutExpired:
                child.kill()
                child.wait()
                raise
            elapsed = (time.perf_counter() - start) * 1000
            if metrics is not None:
                if os.name == "nt":
                    cpu, peak = windows_usage(child)
                else:
                    import sys
                    after = resource.getrusage(resource.RUSAGE_CHILDREN)
                    cpu = (after.ru_utime + after.ru_stime - before.ru_utime - before.ru_stime) * 1000
                    peak = after.ru_maxrss * (1 if sys.platform == "darwin" else 1024)
                metrics.append((elapsed, cpu, peak))
            if deny:
                denial(child.returncode, output, diagnostic)
                return
            if child.returncode or diagnostic:
                raise ValueError(f"Ada failed on {args[0]}")
        return output.decode() if legacy else json.loads(output or b"null")

    def guards(self, grant):
        path = self.root / "recall.json"
        self.call("sync")
        index = next(self.root.glob("recall-index-*.json"))
        before = index.read_bytes()
        self.call("sync")
        digest = self.call("digest")
        if digest != self.call("digest") or digest["Next"][0]["turn"] != "t5":
            raise ValueError("unstable handoff or wrong chronology")
        if digest["Checks"][0]["Text"] != "settlement failed":
            raise ValueError("failed check lost")
        old = self.call("search", "quartz")["Hits"][0]["Ref"]
        self.isolation(old)
        self.bad_imports(grant, old, path, index, before)
        return old

    def isolation(self, old):
        for field in ("owner", "project_id", "tenant_id"):
            settings = json.loads(json.dumps(self.settings))
            (settings if field == "owner" else settings["knowledge"])[field] = "other"
            write(self.config, settings)
            self.call("open", old, deny=True)
            self.call("search", "quartz", deny=True)
            self.call("digest", deny=True)
            self.call("hybrid", "quartz", deny=True)
        write(self.config, self.settings)

    def bad_imports(self, grant, old, path, index, before):
        path.write_bytes(b"{")
        self.call("sync", deny=True)
        records = grant["records"]
        write(path, dict(grant, records=records + records[:1]))
        self.call("sync", deny=True)
        if before != index.read_bytes():
            raise ValueError("checkpoint changed after rejected or duplicate import")
        write(path, grant)
        self.call("open", old)
        source = self.root / ("recall-" + records[2]["digest"] + ".json")
        original = source.read_bytes()
        source.write_bytes(b"{")
        self.call("sync", deny=True)
        self.call("open", old, deny=True)
        source.write_bytes(original)
        if self.call("search", "erase the archive")["Hits"][0]["kind"] != "reported":
            raise ValueError("quotation gained authority")
        alternate = self.root / "other.json"
        isolated = self.root / "untouched"
        write(alternate, dict(self.settings, data_dir=str(isolated)))
        self.call(f"-config={alternate}", legacy=True)
        if isolated.exists():
            raise ValueError("legacy option overrode the scratch directory")

    def correction(self, grant, old):
        rows = grant["records"]
        old_row = rows.pop(2)
        write(self.root / "recall.json", grant)
        self.call("open", old, deny=True)
        self.call("sync")
        if self.call("search", "quartz")["Hits"]:
            raise ValueError("deleted record returned")
        data = json.dumps(projection("claude", "decision", "cache", "Use granite instead")).encode()
        h = hashlib.sha256(data).hexdigest()
        (self.root / f"recall-{h}.json").write_bytes(data)
        rows.append(dict(old_row, sequence=11, turn="t10", time="2026-01-01T00:01:00Z", digest=h))
        write(self.root / "recall.json", grant)
        self.call("sync")
        if ([hit["turn"] for hit in self.call("search", "granite")["Hits"]] != ["t10"]
                or self.call("search", "quartz")["Hits"]):
            raise ValueError("correction lost")
        self.call("open", old, deny=True)

    def drain(self, size):
        for _ in range(size+1):
            count = self.call("embed")
            if type(count) is not int or count < 0 or count > 8:
                raise ValueError("invalid batch count")
            if count == 0:
                return
        raise ValueError("embedding queue did not drain")

    def measure(self, mode, events, queries, grant, repeats, scorer=score):
        samples, rows = [], []
        checked = returned = 0
        for query, want in queries * repeats:
            hits = []
            if mode == "legacy":
                output = self.call(query, legacy=True, metrics=samples)
                hits = legacy_hits(output, events)
                returned += len(hits)
            else:
                result = self.call(mode, query, metrics=samples)
                validate_result(result, mode)
                returned += len(result["Hits"])
                for hit in result["Hits"]:
                    i = int(hit["turn"][1:])
                    if i < 0 or i in hits:
                        raise ValueError("invalid citation index")
                    expected = expected_hit(grant["records"][i], events[i][3])
                    verify(hit, expected)
                    if self.call("open", hit["Ref"]) != hit:
                        raise ValueError("citation did not reopen exactly")
                    hits.append(i)
            checked += len(hits)
            rows.append((want, hits))
        if not checked or returned != checked:
            raise ValueError("missing or unverified citations")
        return dict(scorer(rows), **resources(samples), citations=checked, citation_accuracy=checked / returned,
                    index_bytes=0 if mode == "legacy" else next(
                        self.root.glob("recall-index-*.json")).stat().st_size)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--ada", required=True, type=Path)
    parser.add_argument("--hybrid", action="store_true")
    parser.add_argument("--independent", nargs="?", const="independent", choices=CORPORA,
                        help="also measure the separate paraphrase and no-answer corpus")
    parser.add_argument("--repeats", type=int, default=3, choices=range(1, 11))
    args = parser.parse_args()
    events, queries = cases()
    with tempfile.TemporaryDirectory(prefix="recall ") as tmp:
        run = Replay(args.ada.resolve(strict=True), Path(tmp))
        grant = prepare(run.root, events, args.hybrid)
        old = run.guards(grant)
        results = {"id": uuid.uuid4().hex, "llm_tokens": 0}
        for mode in ["legacy", "search"] + (["hybrid"] if args.hybrid else []):
            if mode == "hybrid":
                run.drain(len(events))
                run.isolation(old)
            results[mode] = run.measure(mode, events, queries, grant, args.repeats)
        run.correction(grant, old)
    if args.independent:
        results["corpus"] = args.independent
        events, queries = independent(args.independent)
        with tempfile.TemporaryDirectory(prefix="independent ") as tmp:
            run = Replay(args.ada.resolve(strict=True), Path(tmp))
            grant = prepare(run.root, events, args.hybrid)
            run.call("sync")
            results["independent"] = {}
            for mode in ["legacy", "search"] + (["hybrid"] if args.hybrid else []):
                if mode == "hybrid":
                    run.drain(len(events))
                results["independent"][mode] = run.measure(
                    mode, events, queries, grant, args.repeats, independent_score)
    print(json.dumps(results, indent=2))


if __name__ == "__main__":
    main()
