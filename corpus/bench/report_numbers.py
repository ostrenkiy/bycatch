#!/usr/bin/env python3
"""Most numbers of the report draft, from the runs and the labels under corpus/local.

    python3 corpus/bench/report_numbers.py

Prints the sample, the per-store rates as the draft rounds them (from the unrounded
values), and the duplicate figures of each labeled set for both rankers. Nothing is
written. The sets, as they lie under corpus/local on the machine that made them:

    Backlog.md, first batch   90 repositories   bench-run:13-42 + heldout2-run   labels bench, bench-emb, bench-h2
    Backlog.md, second batch 329 repositories   batch2-bmd-run                  labels bench-b2
    Beads, first sample       50 repositories   beads-run                       labels bench-beads
    Beads, second sample     300 repositories   batch2-beads-run                labels bench-b2-beads

and the same lists run with the embeddings ranker in emb-bench-run, emb-heldout2-run,
emb-b2-bmd-run and emb-b2-beads-run.
"""
import collections, glob, json, os, sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from measure import wilson  # noqa: E402

L = os.path.join("corpus", "local")


def pct(k, n):
    lo, hi = wilson(k, n)
    return "%d of %d (%.0f%%, %.0f%% to %.0f%%)" % (k, n, 100 * k / n if n else 0, 100 * lo, 100 * hi)


def run(name, lo=1, hi=10 ** 9):
    """reported pairs, pairs reported only by the same-title rule, reported pairs of equal titles."""
    rep, exempt, titled = set(), set(), set()
    for path in glob.glob(os.path.join(L, name, "repos", "*.json")):
        r = json.load(open(path, encoding="utf-8"))
        if not r.get("report") or not lo <= r["n"] <= hi:
            continue
        deg = collections.Counter()
        for c in r["report"]["candidates"]:
            if c["strong"]:
                deg[c["a"]] += 1
                deg[c["b"]] += 1
        for c in r["report"]["candidates"]:
            if c["strong"] and not c.get("series"):
                k = (name, r["n"]) + tuple(sorted((c["a"], c["b"])))
                rep.add(k)
                if deg[c["a"]] > 1 or deg[c["b"]] > 1:
                    exempt.add(k)
                if "same title" in (c.get("reasons") or []):
                    titled.add(k)
    return rep, exempt, titled


def labels(benches, as_run, lo=1, hi=10 ** 9):
    out = {}
    for b in benches:
        for l in open(os.path.join(L, b, "benchmark.jsonl"), encoding="utf-8"):
            r = json.loads(l)
            if r.get("label") and lo <= r["repo_n"] <= hi:
                out[(as_run, r["repo_n"]) + tuple(sorted((r["a"], r["b"])))] = r["label"]
    return out


def line(name, rep, lab, recall=True):
    c = collections.Counter(lab.get(k, "no label") for k in rep)
    same = {k for k, v in lab.items() if v == "same"}
    s = "  %-11s reported %3d: same %s, overlap %d, different %s" % (name, len(rep), pct(c["same"], len(rep)), c["overlap"], pct(c["different"], len(rep)))
    if c["no label"]:
        s += ", NO LABEL %d" % c["no label"]
    if recall:
        s += "; found %s" % pct(len(same & rep), len(same))
    print(s)
    return c, len(same & rep), len(same)


def sample():
    print("== the sample (report-run)")
    by = collections.defaultdict(lambda: collections.Counter())
    asof = []
    for path in glob.glob(os.path.join(L, "report-run", "repos", "*.json")):
        r = json.load(open(path, encoding="utf-8"))
        s = by[r["store"]]
        s["listed"] += 1
        rep = r.get("report")
        if not rep:
            s["not read"] += 1
            continue
        s["read"] += 1
        s["no open items"] += rep["open"] == 0
        s["fewer than 10 open"] += rep["open"] < 10
        if rep["items"] >= 20 and rep["open"] >= 10:
            s["rated"] += 1
            s["items in rated"] += rep["items"]
            s["open in rated"] += rep["open"]
            asof.append(rep["as_of"])
        s["open in all"] += rep["open"]
    tot = collections.Counter()
    for store, s in sorted(by.items()):
        print("  %-10s %s" % (store, dict(s)))
        tot.update(s)
    print("  %-10s %s" % ("all", dict(tot)))
    asof.sort()
    print("  last commits of rated backlogs: %s to %s, median %s" % (asof[0], asof[-1], asof[len(asof) // 2]))


def rates():
    a = json.load(open(os.path.join(L, "report-run", "aggregate.json"), encoding="utf-8"))
    names = [("likely-duplicates", "Likely duplicates"), ("no-criteria", "No criteria"), ("vague", "Vague"), ("untouched", "Untouched"),
             ("stalled", "Stalled"), ("broken-link", "Broken links"), ("priority-pile-up", "Priority pile-up")]
    p = lambda x: "%d%%" % round(100 * x)
    for store, d in sorted(a["by_store"].items()):
        print("== %s: %d rated, %d open items; dates in %d; score median %s, quartiles %s to %s" % (
            store, d["counted"], d["total_open"], d["rates"]["untouched"]["n"], d["score"]["median"], d["score"]["q1"], d["score"]["q3"]))
        for k, n in names:
            r = d["rates"][k]
            print("  | %s | %s | %s to %s | %s | %d of %d |" % (n, p(r["median"]), p(r["q1"]), p(r["q3"]), p(r["max"]), r["non_zero"], r["n"]))
    print("== pooled, rated backlogs: %s; reported pairs %d" % (a["totals"], a["reported_pairs"]))


def duplicates():
    print("== Backlog.md, first batch (90)")
    lab1 = {**labels(["bench", "bench-emb"], "A", 13, 42), **labels(["bench-h2"], "B")}
    def both(a, b):
        ra, ea, ta = run(a, 13, 42)
        rb, eb, tb = run(b)
        f = lambda s, t: {(t,) + k[1:] for k in s}
        return f(ra, "A") | f(rb, "B"), f(ea, "A") | f(eb, "B"), f(ta, "A") | f(tb, "B")
    lex1, ex1, t1 = both("bench-run", "heldout2-run")
    emb1, _, _ = both("emb-bench-run", "emb-heldout2-run")
    l1 = line("lexical", lex1, lab1)
    e1 = line("embeddings", emb1, lab1)
    same1 = {k for k, v in lab1.items() if v == "same"}
    print("  labeled %d; known duplicates in %d repositories; found by both %d, lexical only %d, embeddings only %d" % (
        len(lab1), len({k[:2] for k in same1}), len(same1 & lex1 & emb1), len(same1 & lex1 - emb1), len(same1 & emb1 - lex1)))

    print("== Backlog.md, second batch (329 listed)")
    lab2 = labels(["bench-b2"], "batch2-bmd-run")
    lex2, ex2, t2 = run("batch2-bmd-run")
    emb2 = {("batch2-bmd-run",) + k[1:] for k in run("emb-b2-bmd-run")[0]}
    l2 = line("lexical", lex2, lab2)
    e2 = line("embeddings", emb2, lab2)
    same2 = {k for k, v in lab2.items() if v == "same"}
    by = collections.Counter(k[1] for k in same2)
    print("  labeled %d; known duplicates in %d repositories, the most in one %d; found by both %d, lexical only %d, embeddings only %d, neither %d; reported by both %d" % (
        len(lab2), len(by), max(by.values()), len(same2 & lex2 & emb2), len(same2 & lex2 - emb2), len(same2 & emb2 - lex2), len(same2 - lex2 - emb2), len(lex2 & emb2)))
    print("  backlogs with a reported pair %d, with a real duplicate among them %d" % (len({k[1] for k in lex2}), len({k[1] for k in lex2 & same2})))
    print("  reported only by the same-title rule: %s; reported pairs of equal titles: %s" % (
        dict(collections.Counter(lab2.get(k) for k in ex2)), dict(collections.Counter(lab2.get(k) for k in t2))))

    print("== Backlog.md, both batches")
    for name, a, b in (("lexical", l1, l2), ("embeddings", e1, e2)):
        c = a[0] + b[0]
        n = sum(c.values())
        print("  %-11s reported %3d: same %s, overlap %s, different %s; found %s" % (
            name, n, pct(c["same"], n), pct(c["overlap"], n), pct(c["different"], n), pct(a[1] + b[1], a[2] + b[2])))
    print("  known duplicates %d in %d repositories" % (len(same1) + len(same2), len({k[:2] for k in same1}) + len(by)))

    print("== Beads, first sample (50), lexical")
    labb1 = labels(["bench-beads"], "beads-run")
    b1, bx1, bt1 = run("beads-run")
    c1, _, _ = line("lexical", b1, labb1, recall=False)
    print("== Beads, second sample (300)")
    labb2 = labels(["bench-b2-beads"], "batch2-beads-run")
    b2, bx2, bt2 = run("batch2-beads-run")
    be2 = {("batch2-beads-run",) + k[1:] for k in run("emb-b2-beads-run")[0]}
    c2, _, _ = line("lexical", b2, labb2, recall=False)
    line("embeddings", be2, labb2, recall=False)
    per = collections.defaultdict(collections.Counter)
    for k in b2:
        per[k[1]][labb2.get(k)] += 1
    big = sorted(per.items(), key=lambda kv: -sum(kv[1].values()))
    print("  backlogs with a reported pair %d, with a real duplicate among them %d, with none but different work %d" % (
        len(per), sum(1 for c in per.values() if c["same"]), sum(1 for c in per.values() if not c["same"] and not c["overlap"])))
    print("  the largest: %s" % [dict(c) for _, c in big[:4]])
    rest = [k for k in b2 if sum(per[k[1]].values()) < 20]
    print("  without the backlogs of 20 pairs or more: same %s" % pct(sum(labb2.get(k) == "same" for k in rest), len(rest)))
    print("  reported only by the same-title rule: %s; reported pairs of equal titles: %s; reported by both rankers %d" % (
        dict(collections.Counter(labb2.get(k) for k in bx2)), dict(collections.Counter(labb2.get(k) for k in bt2)), len(b2 & be2)))
    print("== Beads, both samples, lexical")
    c = c1 + c2
    n = sum(c.values())
    print("  reported %d: same %s, overlap %s, different %s" % (n, pct(c["same"], n), pct(c["overlap"], n), pct(c["different"], n)))
    t = collections.Counter(labb1.get(k) for k in bt1) + collections.Counter(labb2.get(k) for k in bt2)
    print("  of them equal titles: %s" % dict(t))

    print("== labeled pairs: %s" % {b: sum(1 for _ in open(os.path.join(L, b, "benchmark.jsonl"))) for b in ("bench", "bench-emb", "bench-h2", "bench-beads", "bench-b2", "bench-b2-beads")})


if __name__ == "__main__":
    sample()
    rates()
    duplicates()
